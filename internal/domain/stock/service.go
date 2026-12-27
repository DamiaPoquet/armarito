package stock

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"

	"github.com/DamiaPoquet/armarito/internal/db"
	"github.com/DamiaPoquet/armarito/internal/domain"
	"github.com/DamiaPoquet/armarito/internal/domain/auth"
	"github.com/DamiaPoquet/armarito/internal/domain/catalog"
	"github.com/DamiaPoquet/armarito/internal/domain/events"
	"github.com/DamiaPoquet/armarito/internal/domain/unitgraph"
	"github.com/DamiaPoquet/armarito/internal/money"
	"github.com/DamiaPoquet/armarito/internal/plaindate"
)

const eps = 1e-6

// BelowMinStockHook is optionally wired by the app to auto-add depleted products to a shopping list.
type BelowMinStockHook func(ctx context.Context, tx *sql.Tx, productID int64, missingAmount float64) error

// Service manages pantry stock additions, usage, opening, moves, counts, and undo.
type Service struct {
	store    *db.Store
	catalog  *catalog.Service
	graph    *unitgraph.Graph
	auth     *auth.Service
	events   *events.Hub
	todayFn  func() plaindate.PlainDate
	onLowStk BelowMinStockHook

	cacheMu     sync.RWMutex
	cacheVer    int64
	cacheToday  plaindate.PlainDate
	cacheDueDay int
	cacheItems  []domain.StockOverviewItem
}

func NewService(store *db.Store, cat *catalog.Service, graph *unitgraph.Graph, authSvc *auth.Service, hub *events.Hub) *Service {
	return &Service{
		store:   store,
		catalog: cat,
		graph:   graph,
		auth:    authSvc,
		events:  hub,
		todayFn: plaindate.Today,
	}
}

// SetClock overrides the current date function (used for deterministic tests).
func (s *Service) SetClock(fn func() plaindate.PlainDate) {
	if fn != nil {
		s.todayFn = fn
	}
}

// SetBelowMinStockHook registers a callback invoked inside Consume transactions when
// auto-add-below-min-stock is enabled.
func (s *Service) SetBelowMinStockHook(fn BelowMinStockHook) {
	s.onLowStk = fn
}

func (s *Service) today() plaindate.PlainDate {
	return s.todayFn()
}

func (s *Service) publish(topic string, payload any) {
	if s.events != nil {
		s.events.Publish(topic, payload)
	}
}

func newUID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return prefix + "_" + hex.EncodeToString(b)
}

// MutationResult summarizes an atomic stock mutation for API, MCP, and Undo UI toasts.
type MutationResult struct {
	TransactionID string                    `json:"transaction_id"`
	LotUIDs       []string                  `json:"lot_uids"`
	Entries       []domain.StockLedgerEntry `json:"entries"`
}

// PurchaseInput adds stock to a product.
type PurchaseInput struct {
	ProductID          int64                  `json:"product_id"`
	Amount             float64                `json:"amount"`
	QUID               *int64                 `json:"qu_id,omitempty"`
	BestBeforeDate     *plaindate.PlainDate   `json:"best_before_date,omitempty"`
	NeverExpires       bool                   `json:"never_expires,omitempty"`
	PurchasedDate      *plaindate.PlainDate   `json:"purchased_date,omitempty"`
	LocationID         *int64                 `json:"location_id,omitempty"`
	ShoppingLocationID *int64                 `json:"shopping_location_id,omitempty"`
	Price              *float64               `json:"price,omitempty"`        // Unit price unless TotalPrice is true
	PriceMicros        *money.Micros          `json:"price_micros,omitempty"` // Overrides Price if set
	TotalPrice         bool                   `json:"total_price,omitempty"`
	ExactAmount        bool                   `json:"exact_amount,omitempty"` // Bypass tare gross-weight subtraction
	PerUnitLots        bool                   `json:"per_unit_lots,omitempty"`
	Note               string                 `json:"note,omitempty"`
	Barcode            string                 `json:"barcode,omitempty"`
	TransactionType    domain.TransactionType `json:"-"`
	TransactionID      string                 `json:"-"`
	UserID             *int64                 `json:"-"`
}

// Purchase adds stock in a new atomic transaction.
func (s *Service) Purchase(ctx context.Context, in PurchaseInput) (MutationResult, error) {
	var res MutationResult
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		var err error
		res, err = s.AddInTx(ctx, tx, in)
		return err
	})
	if err == nil {
		s.publish("stock.changed", map[string]any{"product_id": in.ProductID, "transaction_id": res.TransactionID, "op": "purchase"})
	}
	return res, err
}

// AddInTx executes a purchase / self_production / positive inventory adjustment inside an existing tx.
func (s *Service) AddInTx(ctx context.Context, tx *sql.Tx, in PurchaseInput) (MutationResult, error) {
	if in.Amount <= 0 || math.IsNaN(in.Amount) || math.IsInf(in.Amount, 0) {
		return MutationResult{}, domain.InvalidInput("amount must be > 0")
	}
	prod, err := loadProductTx(ctx, tx, in.ProductID)
	if err != nil {
		return MutationResult{}, err
	}
	if !prod.Active {
		return MutationResult{}, domain.Unprocessable("inactive_product", "Inactive Product", "cannot add stock to an inactive product")
	}
	if prod.NoOwnStock {
		return MutationResult{}, domain.Unprocessable("no_own_stock", "Parent Grouping Product", "product is marked no_own_stock; add stock to a child product instead")
	}

	// Unit conversion into stock QU.
	quID := prod.QUIDPurchase
	if in.QUID != nil && *in.QUID > 0 {
		quID = *in.QUID
	}
	amountStock, err := s.graph.Convert(prod.ID, quID, prod.QUIDStock, in.Amount)
	if err != nil {
		return MutationResult{}, err
	}

	// Tare weight handling: incoming amount is gross container + total stock unless ExactAmount is set.
	if prod.EnableTareWeight && !in.ExactAmount {
		curStock, err := sumOwnStockTx(ctx, tx, prod.ID)
		if err != nil {
			return MutationResult{}, err
		}
		minGross := prod.TareWeight + curStock
		if amountStock <= minGross+eps {
			return MutationResult{}, domain.InvalidInput(fmt.Sprintf("gross weight (%.4g) must exceed tare weight + current stock (%.4g)", amountStock, minGross))
		}
		amountStock = amountStock - minGross
	}

	locID := prod.LocationID
	if in.LocationID != nil && *in.LocationID > 0 {
		locID = *in.LocationID
	}
	loc, err := loadLocationTx(ctx, tx, locID)
	if err != nil {
		return MutationResult{}, err
	}

	shopLocID := prod.ShoppingLocationID
	if in.ShoppingLocationID != nil {
		shopLocID = in.ShoppingLocationID
	}

	purchasedDate := s.today()
	if in.PurchasedDate != nil && !in.PurchasedDate.IsZero() {
		purchasedDate = *in.PurchasedDate
	}

	// Resolve default best-before date when omitted.
	var bestBefore *plaindate.PlainDate
	if !in.NeverExpires {
		if in.BestBeforeDate != nil && !in.BestBeforeDate.IsZero() {
			cp := *in.BestBeforeDate
			bestBefore = &cp
		} else if loc.IsFreezer && prod.DefaultBestBeforeDaysAfterFreezing != 0 {
			if prod.DefaultBestBeforeDaysAfterFreezing > 0 {
				d := purchasedDate.AddDays(prod.DefaultBestBeforeDaysAfterFreezing)
				bestBefore = &d
			}
			// -1 => nil (never expires)
		} else if prod.DefaultBestBeforeDays == -1 {
			bestBefore = nil
		} else if prod.DefaultBestBeforeDays > 0 {
			d := purchasedDate.AddDays(prod.DefaultBestBeforeDays)
			bestBefore = &d
		} else {
			d := purchasedDate
			bestBefore = &d
		}
	}

	// Normalize price to unit price per 1 stock QU (Micros).
	var unitPriceMicros *money.Micros
	var rawMicros *money.Micros
	if in.PriceMicros != nil {
		cp := *in.PriceMicros
		rawMicros = &cp
	} else if in.Price != nil && *in.Price >= 0 {
		m := money.FromFloat(*in.Price)
		rawMicros = &m
	}
	if rawMicros != nil {
		var perStock money.Micros
		if in.TotalPrice {
			perStock = rawMicros.Divide(amountStock)
		} else {
			// Input price is per 1 quID; convert to per 1 stock QU.
			factor, ok := s.graph.Factor(prod.ID, quID, prod.QUIDStock)
			if !ok || factor <= 0 {
				factor = 1
			}
			perStock = rawMicros.Divide(factor)
		}
		unitPriceMicros = &perStock
	}

	txType := in.TransactionType
	if txType == "" {
		txType = domain.TxPurchase
	}
	txID := in.TransactionID
	if txID == "" {
		txID = newUID("tx")
	}

	lotCount := 1
	lotAmount := amountStock
	if in.PerUnitLots && math.Abs(amountStock-math.Round(amountStock)) < eps && amountStock >= 1 && amountStock <= 500 {
		lotCount = int(math.Round(amountStock))
		lotAmount = 1
	}

	res := MutationResult{TransactionID: txID}
	for i := 0; i < lotCount; i++ {
		lotUID := newUID("lot")
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO stock_lots (
				lot_uid, product_id, location_id, shopping_location_id,
				amount, best_before_date, purchased_date, price_micros, opened, opened_date, note
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, NULL, ?)
		`, lotUID, prod.ID, locID, shopLocID, lotAmount, nullableDate(bestBefore), purchasedDate.String(), nullableMicros(unitPriceMicros), strings.TrimSpace(in.Note)); err != nil {
			return MutationResult{}, domain.MapSQLiteError(err, "insert stock lot")
		}

		entry, err := insertLedgerTx(ctx, tx, ledgerInsert{
			TransactionID:      txID,
			LotUID:             lotUID,
			ProductID:          prod.ID,
			LocationID:         &locID,
			ShoppingLocationID: shopLocID,
			UserID:             in.UserID,
			TransactionType:    txType,
			Amount:             lotAmount,
			BestBeforeDate:     bestBefore,
			PurchasedDate:      &purchasedDate,
			PriceMicros:        unitPriceMicros,
			Note:               strings.TrimSpace(in.Note),
		})
		if err != nil {
			return MutationResult{}, err
		}
		res.LotUIDs = append(res.LotUIDs, lotUID)
		res.Entries = append(res.Entries, entry)
	}

	// Update barcode last_price if supplied.
	if strings.TrimSpace(in.Barcode) != "" && rawMicros != nil {
		_, _ = tx.ExecContext(ctx, `UPDATE product_barcodes SET last_price_micros = ? WHERE barcode = ?`, int64(*rawMicros), strings.TrimSpace(in.Barcode))
	}

	return res, nil
}

// ConsumeInput removes used items from a product, starting with opened and earliest-dated batches.
type ConsumeInput struct {
	ProductID                   int64                  `json:"product_id"`
	Amount                      float64                `json:"amount"`
	QUID                        *int64                 `json:"qu_id,omitempty"`
	Spoiled                     bool                   `json:"spoiled,omitempty"`
	LocationID                  *int64                 `json:"location_id,omitempty"`
	SpecificLotUID              string                 `json:"specific_lot_uid,omitempty"`
	RecipeID                    *int64                 `json:"recipe_id,omitempty"`
	AllowSubproductSubstitution bool                   `json:"allow_subproduct_substitution,omitempty"`
	ExactAmount                 bool                   `json:"exact_amount,omitempty"`
	Note                        string                 `json:"note,omitempty"`
	TransactionType             domain.TransactionType `json:"-"`
	TransactionID               string                 `json:"-"`
	UserID                      *int64                 `json:"-"`
}

func (s *Service) Consume(ctx context.Context, in ConsumeInput) (MutationResult, error) {
	var res MutationResult
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		var err error
		res, err = s.ConsumeInTx(ctx, tx, in)
		return err
	})
	if err == nil {
		s.publish("stock.changed", map[string]any{"product_id": in.ProductID, "transaction_id": res.TransactionID, "op": "consume"})
	}
	return res, err
}

func (s *Service) ConsumeInTx(ctx context.Context, tx *sql.Tx, in ConsumeInput) (MutationResult, error) {
	if in.Amount <= 0 || math.IsNaN(in.Amount) || math.IsInf(in.Amount, 0) {
		return MutationResult{}, domain.InvalidInput("amount must be > 0")
	}
	prod, err := loadProductTx(ctx, tx, in.ProductID)
	if err != nil {
		return MutationResult{}, err
	}

	quID := prod.QUIDConsume
	if in.QUID != nil && *in.QUID > 0 {
		quID = *in.QUID
	}
	needStock, err := s.graph.Convert(prod.ID, quID, prod.QUIDStock, in.Amount)
	if err != nil {
		return MutationResult{}, err
	}

	// Tare weight handling: incoming value is remaining gross container + product weight.
	if prod.EnableTareWeight && !in.ExactAmount {
		curStock, err := sumOwnStockTx(ctx, tx, prod.ID)
		if err != nil {
			return MutationResult{}, err
		}
		if needStock < prod.TareWeight-eps {
			return MutationResult{}, domain.InvalidInput(fmt.Sprintf("gross weight (%.4g) cannot be lower than tare weight (%.4g)", needStock, prod.TareWeight))
		}
		consumed := (curStock + prod.TareWeight) - needStock
		if consumed <= eps {
			return MutationResult{}, domain.InvalidInput("gross weight indicates zero or negative consumption")
		}
		needStock = consumed
	}

	txType := in.TransactionType
	if txType == "" {
		txType = domain.TxConsume
	}
	txID := in.TransactionID
	if txID == "" {
		txID = newUID("tx")
	}

	today := s.today()
	remaining := needStock
	res := MutationResult{TransactionID: txID}

	// Helper to consume from a specific product's FIFO lots.
	consumeProductLots := func(target domain.Product, factorToParent float64) error {
		lots, err := loadFIFOLotsTx(ctx, tx, target.ID, in.LocationID, in.SpecificLotUID, false)
		if err != nil {
			return err
		}
		for _, lot := range lots {
			if remaining <= eps {
				break
			}
			// Convert parent-unit remaining need into target's stock unit.
			needInTarget := remaining / factorToParent
			take := math.Min(lot.Amount, needInTarget)
			if take <= eps {
				continue
			}
			left := lot.Amount - take
			if left <= eps {
				if _, err := tx.ExecContext(ctx, `DELETE FROM stock_lots WHERE id = ?`, lot.ID); err != nil {
					return err
				}
			} else {
				if _, err := tx.ExecContext(ctx, `UPDATE stock_lots SET amount = ? WHERE id = ?`, left, lot.ID); err != nil {
					return err
				}
			}
			note := strings.TrimSpace(in.Note)
			if note == "" {
				note = lot.Note
			}
			entry, err := insertLedgerTx(ctx, tx, ledgerInsert{
				TransactionID:      txID,
				LotUID:             lot.LotUID,
				ProductID:          target.ID,
				LocationID:         &lot.LocationID,
				ShoppingLocationID: lot.ShoppingLocationID,
				RecipeID:           in.RecipeID,
				UserID:             in.UserID,
				TransactionType:    txType,
				Amount:             -take,
				BestBeforeDate:     lot.BestBeforeDate,
				PurchasedDate:      &lot.PurchasedDate,
				UsedDate:           &today,
				OpenedDate:         lot.OpenedDate,
				PriceMicros:        lot.PriceMicros,
				Spoiled:            in.Spoiled,
				Note:               note,
			})
			if err != nil {
				return err
			}
			res.LotUIDs = append(res.LotUIDs, lot.LotUID)
			res.Entries = append(res.Entries, entry)
			remaining -= take * factorToParent
		}
		return nil
	}

	// 1. Consume own lots first.
	if err := consumeProductLots(prod, 1.0); err != nil {
		return MutationResult{}, err
	}

	// 2. Subproduct substitution when allowed and still short.
	if remaining > eps && in.AllowSubproductSubstitution && in.SpecificLotUID == "" {
		children, err := loadChildProductsTx(ctx, tx, prod.ID)
		if err != nil {
			return MutationResult{}, err
		}
		for _, child := range children {
			if remaining <= eps {
				break
			}
			factor, ok := s.graph.Factor(child.ID, child.QUIDStock, prod.QUIDStock)
			if !ok {
				if child.QUIDStock == prod.QUIDStock {
					factor = 1.0
				} else {
					continue
				}
			}
			if err := consumeProductLots(child, factor); err != nil {
				return MutationResult{}, err
			}
		}
	}

	if remaining > eps {
		avail := needStock - remaining
		return MutationResult{}, domain.InsufficientStock(prod.ID, prod.Name, needStock, avail)
	}

	// Optional auto-add below min stock hook.
	if s.onLowStk != nil && s.auth != nil && s.auth.GetSettingBool(ctx, "shopping_list_auto_add_below_min_stock", false) {
		if prod.MinStockAmount > 0 {
			afterStock, err := sumOwnStockTx(ctx, tx, prod.ID)
			if err == nil && afterStock+eps < prod.MinStockAmount {
				_ = s.onLowStk(ctx, tx, prod.ID, prod.MinStockAmount-afterStock)
			}
		}
	}

	return res, nil
}

// OpenInput marks unopened stock as opened, applying after-open expiry clamping and move-on-open.
type OpenInput struct {
	ProductID      int64   `json:"product_id"`
	Amount         float64 `json:"amount"`
	QUID           *int64  `json:"qu_id,omitempty"`
	LocationID     *int64  `json:"location_id,omitempty"`
	SpecificLotUID string  `json:"specific_lot_uid,omitempty"`
	UserID         *int64  `json:"-"`
}

func (s *Service) Open(ctx context.Context, in OpenInput) (MutationResult, error) {
	var res MutationResult
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		prod, err := loadProductTx(ctx, tx, in.ProductID)
		if err != nil {
			return err
		}
		if prod.DisableOpen {
			return domain.Unprocessable("open_disabled", "Opening Disabled", "product has disable_open enabled")
		}
		amt := in.Amount
		if amt <= 0 {
			amt = prod.QuickOpenAmount
		}
		quID := prod.QUIDStock
		if in.QUID != nil && *in.QUID > 0 {
			quID = *in.QUID
		}
		needStock, err := s.graph.Convert(prod.ID, quID, prod.QUIDStock, amt)
		if err != nil {
			return err
		}

		lots, err := loadFIFOLotsTx(ctx, tx, prod.ID, in.LocationID, in.SpecificLotUID, true)
		if err != nil {
			return err
		}
		var avail float64
		for _, l := range lots {
			avail += l.Amount
		}
		if avail+eps < needStock {
			return domain.InsufficientStock(prod.ID, prod.Name+" (unopened)", needStock, avail)
		}

		txID := newUID("tx")
		today := s.today()
		remaining := needStock
		res = MutationResult{TransactionID: txID}

		for _, lot := range lots {
			if remaining <= eps {
				break
			}
			take := math.Min(lot.Amount, remaining)
			corID := newUID("cor")

			// Compute clamped after-open best-before date.
			newDue := lot.BestBeforeDate
			if prod.DefaultBestBeforeDaysAfterOpen > 0 {
				afterOpen := today.AddDays(prod.DefaultBestBeforeDaysAfterOpen)
				if newDue == nil || afterOpen.Before(*newDue) {
					cp := afterOpen
					newDue = &cp
				}
			}

			// Compute move-on-open destination location.
			newLocID := lot.LocationID
			if prod.MoveOnOpen && prod.DefaultConsumeLocationID != nil && *prod.DefaultConsumeLocationID > 0 {
				newLocID = *prod.DefaultConsumeLocationID
			}

			// Record pre-open snapshot as edit_old if due date or location changed so undo restores them cleanly.
			changedDue := (lot.BestBeforeDate == nil) != (newDue == nil) || (lot.BestBeforeDate != nil && newDue != nil && lot.BestBeforeDate.Compare(*newDue) != 0)
			changedLoc := newLocID != lot.LocationID

			targetLotUID := lot.LotUID
			if lot.Amount-take <= eps {
				// Open entire lot in place.
				if _, err := tx.ExecContext(ctx, `
					UPDATE stock_lots
					SET opened = 1, opened_date = ?, best_before_date = ?, location_id = ?
					WHERE id = ?
				`, today.String(), nullableDate(newDue), newLocID, lot.ID); err != nil {
					return err
				}
			} else {
				// Partial open: decrement unopened lot and create opened sibling lot.
				if _, err := tx.ExecContext(ctx, `UPDATE stock_lots SET amount = ? WHERE id = ?`, lot.Amount-take, lot.ID); err != nil {
					return err
				}
				targetLotUID = newUID("lot")
				if _, err := tx.ExecContext(ctx, `
					INSERT INTO stock_lots (
						lot_uid, product_id, location_id, shopping_location_id,
						amount, best_before_date, purchased_date, price_micros, opened, opened_date, note
					) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?)
				`, targetLotUID, lot.ProductID, newLocID, lot.ShoppingLocationID, take, nullableDate(newDue), lot.PurchasedDate.String(), nullableMicros(lot.PriceMicros), today.String(), lot.Note); err != nil {
					return err
				}
			}

			if changedDue || changedLoc {
				oldEntry, err := insertLedgerTx(ctx, tx, ledgerInsert{
					TransactionID:      txID,
					CorrelationID:      &corID,
					LotUID:             targetLotUID,
					ProductID:          lot.ProductID,
					LocationID:         &lot.LocationID,
					ShoppingLocationID: lot.ShoppingLocationID,
					UserID:             in.UserID,
					TransactionType:    domain.TxEditOld,
					Amount:             take,
					BestBeforeDate:     lot.BestBeforeDate,
					PurchasedDate:      &lot.PurchasedDate,
					OpenedDate:         nil,
					PriceMicros:        lot.PriceMicros,
					Note:               lot.Note,
				})
				if err != nil {
					return err
				}
				res.Entries = append(res.Entries, oldEntry)
			}

			openEntry, err := insertLedgerTx(ctx, tx, ledgerInsert{
				TransactionID:      txID,
				CorrelationID:      &corID,
				LotUID:             targetLotUID,
				ProductID:          lot.ProductID,
				LocationID:         &newLocID,
				ShoppingLocationID: lot.ShoppingLocationID,
				UserID:             in.UserID,
				TransactionType:    domain.TxOpen,
				Amount:             take,
				BestBeforeDate:     newDue,
				PurchasedDate:      &lot.PurchasedDate,
				OpenedDate:         &today,
				PriceMicros:        lot.PriceMicros,
				Note:               lot.Note,
			})
			if err != nil {
				return err
			}
			res.LotUIDs = append(res.LotUIDs, targetLotUID)
			res.Entries = append(res.Entries, openEntry)
			remaining -= take
		}
		return nil
	})
	if err == nil {
		s.publish("stock.changed", map[string]any{"product_id": in.ProductID, "transaction_id": res.TransactionID, "op": "open"})
	}
	return res, err
}

// TransferInput moves stock between locations, applying freezer/thawing due date transitions.
type TransferInput struct {
	ProductID      int64   `json:"product_id"`
	Amount         float64 `json:"amount"`
	QUID           *int64  `json:"qu_id,omitempty"`
	LocationFromID int64   `json:"location_from_id"`
	LocationToID   int64   `json:"location_to_id"`
	SpecificLotUID string  `json:"specific_lot_uid,omitempty"`
	ForceFreeze    bool    `json:"force_freeze,omitempty"`
	UserID         *int64  `json:"-"`
}

func (s *Service) Transfer(ctx context.Context, in TransferInput) (MutationResult, error) {
	if in.Amount <= 0 {
		return MutationResult{}, domain.InvalidInput("amount must be > 0")
	}
	if in.LocationFromID <= 0 || in.LocationToID <= 0 {
		return MutationResult{}, domain.InvalidInput("location_from_id and location_to_id are required")
	}
	if in.LocationFromID == in.LocationToID {
		return MutationResult{}, domain.InvalidInput("source and destination locations must differ")
	}

	var res MutationResult
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		prod, err := loadProductTx(ctx, tx, in.ProductID)
		if err != nil {
			return err
		}
		fromLoc, err := loadLocationTx(ctx, tx, in.LocationFromID)
		if err != nil {
			return err
		}
		toLoc, err := loadLocationTx(ctx, tx, in.LocationToID)
		if err != nil {
			return err
		}
		if toLoc.IsFreezer && prod.ShouldNotBeFrozen && !in.ForceFreeze {
			return domain.FreezeForbidden(prod.ID, prod.Name)
		}

		quID := prod.QUIDStock
		if in.QUID != nil && *in.QUID > 0 {
			quID = *in.QUID
		}
		needStock, err := s.graph.Convert(prod.ID, quID, prod.QUIDStock, in.Amount)
		if err != nil {
			return err
		}

		lots, err := loadFIFOLotsTx(ctx, tx, prod.ID, &in.LocationFromID, in.SpecificLotUID, false)
		if err != nil {
			return err
		}
		var avail float64
		for _, l := range lots {
			avail += l.Amount
		}
		if avail+eps < needStock {
			return domain.InsufficientStock(prod.ID, prod.Name+" at "+fromLoc.Name, needStock, avail)
		}

		txID := newUID("tx")
		today := s.today()
		remaining := needStock
		res = MutationResult{TransactionID: txID}

		for _, lot := range lots {
			if remaining <= eps {
				break
			}
			take := math.Min(lot.Amount, remaining)
			corID := newUID("cor")

			// Compute destination best-before date across freezer boundary.
			newDue := lot.BestBeforeDate
			if !fromLoc.IsFreezer && toLoc.IsFreezer && prod.DefaultBestBeforeDaysAfterFreezing != 0 {
				if prod.DefaultBestBeforeDaysAfterFreezing == -1 {
					newDue = nil
				} else {
					d := today.AddDays(prod.DefaultBestBeforeDaysAfterFreezing)
					newDue = &d
				}
			} else if fromLoc.IsFreezer && !toLoc.IsFreezer && prod.DefaultBestBeforeDaysAfterThawing > 0 {
				d := today.AddDays(prod.DefaultBestBeforeDaysAfterThawing)
				newDue = &d
			}

			// Decrement or delete source lot.
			if lot.Amount-take <= eps {
				if _, err := tx.ExecContext(ctx, `DELETE FROM stock_lots WHERE id = ?`, lot.ID); err != nil {
					return err
				}
			} else {
				if _, err := tx.ExecContext(ctx, `UPDATE stock_lots SET amount = ? WHERE id = ?`, lot.Amount-take, lot.ID); err != nil {
					return err
				}
			}

			// Insert lot at destination with preserved lot_uid.
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO stock_lots (
					lot_uid, product_id, location_id, shopping_location_id,
					amount, best_before_date, purchased_date, price_micros, opened, opened_date, note
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			`, lot.LotUID, lot.ProductID, toLoc.ID, lot.ShoppingLocationID, take, nullableDate(newDue), lot.PurchasedDate.String(), nullableMicros(lot.PriceMicros), boolToInt(lot.Opened), nullableDate(lot.OpenedDate), lot.Note); err != nil {
				return err
			}

			fromEntry, err := insertLedgerTx(ctx, tx, ledgerInsert{
				TransactionID:      txID,
				CorrelationID:      &corID,
				LotUID:             lot.LotUID,
				ProductID:          lot.ProductID,
				LocationID:         &fromLoc.ID,
				ShoppingLocationID: lot.ShoppingLocationID,
				UserID:             in.UserID,
				TransactionType:    domain.TxTransferFrom,
				Amount:             -take,
				BestBeforeDate:     lot.BestBeforeDate,
				PurchasedDate:      &lot.PurchasedDate,
				OpenedDate:         lot.OpenedDate,
				PriceMicros:        lot.PriceMicros,
				Note:               lot.Note,
			})
			if err != nil {
				return err
			}
			toEntry, err := insertLedgerTx(ctx, tx, ledgerInsert{
				TransactionID:      txID,
				CorrelationID:      &corID,
				LotUID:             lot.LotUID,
				ProductID:          lot.ProductID,
				LocationID:         &toLoc.ID,
				ShoppingLocationID: lot.ShoppingLocationID,
				UserID:             in.UserID,
				TransactionType:    domain.TxTransferTo,
				Amount:             take,
				BestBeforeDate:     newDue,
				PurchasedDate:      &lot.PurchasedDate,
				OpenedDate:         lot.OpenedDate,
				PriceMicros:        lot.PriceMicros,
				Note:               lot.Note,
			})
			if err != nil {
				return err
			}
			res.LotUIDs = append(res.LotUIDs, lot.LotUID)
			res.Entries = append(res.Entries, fromEntry, toEntry)
			remaining -= take
		}
		return nil
	})
	if err == nil {
		s.publish("stock.changed", map[string]any{"product_id": in.ProductID, "transaction_id": res.TransactionID, "op": "transfer"})
	}
	return res, err
}

// InventoryInput reconciles actual counted stock to a target amount.
type InventoryInput struct {
	ProductID          int64                `json:"product_id"`
	NewAmount          float64              `json:"new_amount"`
	QUID               *int64               `json:"qu_id,omitempty"`
	BestBeforeDate     *plaindate.PlainDate `json:"best_before_date,omitempty"`
	LocationID         *int64               `json:"location_id,omitempty"`
	ShoppingLocationID *int64               `json:"shopping_location_id,omitempty"`
	Price              *float64             `json:"price,omitempty"`
	ExactAmount        bool                 `json:"exact_amount,omitempty"`
	Note               string               `json:"note,omitempty"`
	UserID             *int64               `json:"-"`
}

func (s *Service) Inventory(ctx context.Context, in InventoryInput) (MutationResult, error) {
	if in.NewAmount < 0 || math.IsNaN(in.NewAmount) || math.IsInf(in.NewAmount, 0) {
		return MutationResult{}, domain.InvalidInput("new_amount must be >= 0")
	}
	var res MutationResult
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		prod, err := loadProductTx(ctx, tx, in.ProductID)
		if err != nil {
			return err
		}
		quID := prod.QUIDStock
		if in.QUID != nil && *in.QUID > 0 {
			quID = *in.QUID
		}
		targetStock, err := s.graph.Convert(prod.ID, quID, prod.QUIDStock, in.NewAmount)
		if err != nil {
			return err
		}
		if prod.EnableTareWeight && !in.ExactAmount {
			if targetStock < prod.TareWeight-eps {
				return domain.InvalidInput("gross inventory weight cannot be below tare weight")
			}
			targetStock -= prod.TareWeight
		}
		curStock, err := sumOwnStockTx(ctx, tx, prod.ID)
		if err != nil {
			return err
		}
		delta := targetStock - curStock
		if math.Abs(delta) <= eps {
			res = MutationResult{TransactionID: ""}
			return nil
		}
		if delta > 0 {
			res, err = s.AddInTx(ctx, tx, PurchaseInput{
				ProductID:          prod.ID,
				Amount:             delta,
				QUID:               &prod.QUIDStock,
				BestBeforeDate:     in.BestBeforeDate,
				LocationID:         in.LocationID,
				ShoppingLocationID: in.ShoppingLocationID,
				Price:              in.Price,
				ExactAmount:        true,
				Note:               in.Note,
				TransactionType:    domain.TxInventoryCorrection,
				UserID:             in.UserID,
			})
			return err
		}
		res, err = s.ConsumeInTx(ctx, tx, ConsumeInput{
			ProductID:       prod.ID,
			Amount:          -delta,
			QUID:            &prod.QUIDStock,
			ExactAmount:     true,
			Note:            in.Note,
			TransactionType: domain.TxInventoryCorrection,
			UserID:          in.UserID,
		})
		return err
	})
	if err == nil && res.TransactionID != "" {
		s.publish("stock.changed", map[string]any{"product_id": in.ProductID, "transaction_id": res.TransactionID, "op": "inventory"})
	}
	return res, err
}

// EditLotInput edits fields of a specific stock lot with full audit/undo trail.
type EditLotInput struct {
	Amount             *float64             `json:"amount,omitempty"`
	BestBeforeDate     *plaindate.PlainDate `json:"best_before_date,omitempty"`
	ClearBestBefore    bool                 `json:"clear_best_before,omitempty"`
	LocationID         *int64               `json:"location_id,omitempty"`
	ShoppingLocationID *int64               `json:"shopping_location_id,omitempty"`
	Price              *float64             `json:"price,omitempty"`
	Opened             *bool                `json:"opened,omitempty"`
	Note               *string              `json:"note,omitempty"`
	UserID             *int64               `json:"-"`
}

func (s *Service) EditLot(ctx context.Context, lotID int64, in EditLotInput) (domain.StockLot, MutationResult, error) {
	var updated domain.StockLot
	var res MutationResult
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		lot, err := loadLotByIDTx(ctx, tx, lotID)
		if err != nil {
			return err
		}
		newAmount := lot.Amount
		if in.Amount != nil {
			if *in.Amount <= 0 {
				return domain.InvalidInput("lot amount must be > 0")
			}
			newAmount = *in.Amount
		}
		newDue := lot.BestBeforeDate
		if in.ClearBestBefore {
			newDue = nil
		} else if in.BestBeforeDate != nil {
			cp := *in.BestBeforeDate
			newDue = &cp
		}
		newLoc := lot.LocationID
		if in.LocationID != nil && *in.LocationID > 0 {
			if _, err := loadLocationTx(ctx, tx, *in.LocationID); err != nil {
				return err
			}
			newLoc = *in.LocationID
		}
		newShopLoc := lot.ShoppingLocationID
		if in.ShoppingLocationID != nil {
			newShopLoc = in.ShoppingLocationID
		}
		newPrice := lot.PriceMicros
		if in.Price != nil {
			m := money.FromFloat(*in.Price)
			newPrice = &m
		}
		newOpened := lot.Opened
		newOpenedDate := lot.OpenedDate
		if in.Opened != nil {
			newOpened = *in.Opened
			if newOpened && newOpenedDate == nil {
				d := s.today()
				newOpenedDate = &d
			} else if !newOpened {
				newOpenedDate = nil
			}
		}
		newNote := lot.Note
		if in.Note != nil {
			newNote = strings.TrimSpace(*in.Note)
		}

		if _, err := tx.ExecContext(ctx, `
			UPDATE stock_lots
			SET amount = ?, best_before_date = ?, location_id = ?, shopping_location_id = ?,
			    price_micros = ?, opened = ?, opened_date = ?, note = ?
			WHERE id = ?
		`, newAmount, nullableDate(newDue), newLoc, newShopLoc, nullableMicros(newPrice), boolToInt(newOpened), nullableDate(newOpenedDate), newNote, lotID); err != nil {
			return err
		}

		txID := newUID("tx")
		corID := newUID("cor")
		oldEntry, err := insertLedgerTx(ctx, tx, ledgerInsert{
			TransactionID:      txID,
			CorrelationID:      &corID,
			LotUID:             lot.LotUID,
			ProductID:          lot.ProductID,
			LocationID:         &lot.LocationID,
			ShoppingLocationID: lot.ShoppingLocationID,
			UserID:             in.UserID,
			TransactionType:    domain.TxEditOld,
			Amount:             lot.Amount,
			BestBeforeDate:     lot.BestBeforeDate,
			PurchasedDate:      &lot.PurchasedDate,
			OpenedDate:         lot.OpenedDate,
			PriceMicros:        lot.PriceMicros,
			Note:               lot.Note,
		})
		if err != nil {
			return err
		}
		newEntry, err := insertLedgerTx(ctx, tx, ledgerInsert{
			TransactionID:      txID,
			CorrelationID:      &corID,
			LotUID:             lot.LotUID,
			ProductID:          lot.ProductID,
			LocationID:         &newLoc,
			ShoppingLocationID: newShopLoc,
			UserID:             in.UserID,
			TransactionType:    domain.TxEditNew,
			Amount:             newAmount,
			BestBeforeDate:     newDue,
			PurchasedDate:      &lot.PurchasedDate,
			OpenedDate:         newOpenedDate,
			PriceMicros:        newPrice,
			Note:               newNote,
		})
		if err != nil {
			return err
		}
		res = MutationResult{
			TransactionID: txID,
			LotUIDs:       []string{lot.LotUID},
			Entries:       []domain.StockLedgerEntry{oldEntry, newEntry},
		}
		updated, err = loadLotByIDTx(ctx, tx, lotID)
		return err
	})
	if err == nil {
		s.publish("stock.changed", map[string]any{"product_id": updated.ProductID, "transaction_id": res.TransactionID, "op": "edit_lot"})
	}
	return updated, res, err
}

// CompactLots merges identical stock lots (same product, location, dates, price, opened, store, note).
func (s *Service) CompactLots(ctx context.Context, productID *int64) (int, error) {
	merged := 0
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		q := `SELECT id, lot_uid, product_id, location_id, shopping_location_id, amount, best_before_date, purchased_date, price_micros, opened, opened_date, note, created_at FROM stock_lots`
		var args []any
		if productID != nil && *productID > 0 {
			q += ` WHERE product_id = ?`
			args = append(args, *productID)
		}
		q += ` ORDER BY id ASC`
		rows, err := tx.QueryContext(ctx, q, args...)
		if err != nil {
			return err
		}
		var lots []domain.StockLot
		for rows.Next() {
			l, err := scanLot(rows, false)
			if err != nil {
				_ = rows.Close()
				return err
			}
			lots = append(lots, l)
		}
		_ = rows.Close()

		type groupKey struct {
			productID   int64
			locationID  int64
			shopLocID   int64
			hasShopLoc  bool
			due         string
			purchased   string
			priceMicros int64
			hasPrice    bool
			opened      bool
			openedDate  string
			note        string
		}
		groups := map[groupKey][]domain.StockLot{}
		for _, l := range lots {
			k := groupKey{
				productID:  l.ProductID,
				locationID: l.LocationID,
				purchased:  l.PurchasedDate.String(),
				opened:     l.Opened,
				note:       l.Note,
			}
			if l.ShoppingLocationID != nil {
				k.hasShopLoc = true
				k.shopLocID = *l.ShoppingLocationID
			}
			if l.BestBeforeDate != nil {
				k.due = l.BestBeforeDate.String()
			}
			if l.PriceMicros != nil {
				k.hasPrice = true
				k.priceMicros = int64(*l.PriceMicros)
			}
			if l.OpenedDate != nil {
				k.openedDate = l.OpenedDate.String()
			}
			groups[k] = append(groups[k], l)
		}

		for _, g := range groups {
			if len(g) < 2 {
				continue
			}
			total := 0.0
			for _, l := range g {
				total += l.Amount
			}
			if _, err := tx.ExecContext(ctx, `UPDATE stock_lots SET amount = ? WHERE id = ?`, total, g[0].ID); err != nil {
				return err
			}
			for _, dup := range g[1:] {
				if _, err := tx.ExecContext(ctx, `DELETE FROM stock_lots WHERE id = ?`, dup.ID); err != nil {
					return err
				}
				merged++
			}
		}
		return nil
	})
	if err == nil && merged > 0 {
		s.publish("stock.changed", map[string]any{"op": "compact", "merged": merged})
	}
	return merged, err
}

// MergeProducts merges removeID into keepID, converting stock amounts when stock units differ.
func (s *Service) MergeProducts(ctx context.Context, keepID, removeID int64) error {
	if keepID == removeID {
		return domain.InvalidInput("keep_id and remove_id must differ")
	}
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		keep, err := loadProductTx(ctx, tx, keepID)
		if err != nil {
			return err
		}
		rem, err := loadProductTx(ctx, tx, removeID)
		if err != nil {
			return err
		}
		factor := 1.0
		if rem.QUIDStock != keep.QUIDStock {
			if f, ok := s.graph.Factor(rem.ID, rem.QUIDStock, keep.QUIDStock); ok {
				factor = f
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE stock_lots SET product_id = ?, amount = amount * ? WHERE product_id = ?`, keepID, factor, removeID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE stock_ledger SET product_id = ?, amount = amount * ? WHERE product_id = ?`, keepID, factor, removeID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE product_barcodes SET product_id = ? WHERE product_id = ?`, keepID, removeID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE shopping_list_items SET product_id = ? WHERE product_id = ?`, keepID, removeID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE recipe_ingredients SET product_id = ? WHERE product_id = ?`, keepID, removeID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE recipes SET produces_product_id = ? WHERE produces_product_id = ?`, keepID, removeID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE meal_plan_entries SET product_id = ? WHERE product_id = ?`, keepID, removeID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE products SET parent_product_id = ? WHERE parent_product_id = ? AND id != ?`, keepID, removeID, keepID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM products WHERE id = ?`, removeID); err != nil {
			return domain.MapSQLiteError(err, "delete merged product")
		}
		return nil
	})
	if err == nil {
		if s.graph != nil {
			_ = s.graph.Reload(ctx, s.store.Reader())
		}
		s.publish("catalog.product.merged", map[string]any{"keep_id": keepID, "remove_id": removeID})
	}
	return err
}

// ============================================================================
// INTERNAL TX HELPERS
// ============================================================================

type ledgerInsert struct {
	TransactionID      string
	CorrelationID      *string
	LotUID             string
	ProductID          int64
	LocationID         *int64
	ShoppingLocationID *int64
	RecipeID           *int64
	UserID             *int64
	TransactionType    domain.TransactionType
	Amount             float64
	BestBeforeDate     *plaindate.PlainDate
	PurchasedDate      *plaindate.PlainDate
	UsedDate           *plaindate.PlainDate
	OpenedDate         *plaindate.PlainDate
	PriceMicros        *money.Micros
	Spoiled            bool
	Note               string
}

func insertLedgerTx(ctx context.Context, tx *sql.Tx, in ledgerInsert) (domain.StockLedgerEntry, error) {
	res, err := tx.ExecContext(ctx, `
		INSERT INTO stock_ledger (
			transaction_id, correlation_id, lot_uid, product_id, location_id, shopping_location_id,
			recipe_id, user_id, transaction_type, amount, best_before_date, purchased_date,
			used_date, opened_date, price_micros, spoiled, note
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		in.TransactionID, in.CorrelationID, in.LotUID, in.ProductID, in.LocationID, in.ShoppingLocationID,
		in.RecipeID, in.UserID, string(in.TransactionType), in.Amount,
		nullableDate(in.BestBeforeDate), nullableDate(in.PurchasedDate),
		nullableDate(in.UsedDate), nullableDate(in.OpenedDate),
		nullableMicros(in.PriceMicros), boolToInt(in.Spoiled), in.Note,
	)
	if err != nil {
		return domain.StockLedgerEntry{}, domain.MapSQLiteError(err, "insert stock ledger")
	}
	id, err := res.LastInsertId()
	if err != nil {
		return domain.StockLedgerEntry{}, err
	}
	return loadLedgerByIDTx(ctx, tx, id)
}

func loadLedgerByIDTx(ctx context.Context, q db.Queryer, id int64) (domain.StockLedgerEntry, error) {
	row := q.QueryRowContext(ctx, `
		SELECT id, transaction_id, correlation_id, lot_uid, product_id, location_id, shopping_location_id,
		       recipe_id, user_id, transaction_type, amount, best_before_date, purchased_date,
		       used_date, opened_date, price_micros, spoiled, note, undone, undone_at, created_at
		FROM stock_ledger WHERE id = ?
	`, id)
	return scanLedgerRow(row, false)
}

func scanLedgerRow(sc interface{ Scan(dest ...any) error }, withProductName bool) (domain.StockLedgerEntry, error) {
	var e domain.StockLedgerEntry
	var corID, due, purch, used, opened, undoneAt sql.NullString
	var locID, shopID, recID, userID, priceMicros sql.NullInt64
	var spoiled, undone int
	var err error
	if withProductName {
		err = sc.Scan(
			&e.ID, &e.TransactionID, &corID, &e.LotUID, &e.ProductID, &e.ProductName,
			&locID, &shopID, &recID, &userID, &e.TransactionType, &e.Amount,
			&due, &purch, &used, &opened, &priceMicros, &spoiled, &e.Note, &undone, &undoneAt, &e.CreatedAt,
		)
	} else {
		err = sc.Scan(
			&e.ID, &e.TransactionID, &corID, &e.LotUID, &e.ProductID,
			&locID, &shopID, &recID, &userID, &e.TransactionType, &e.Amount,
			&due, &purch, &used, &opened, &priceMicros, &spoiled, &e.Note, &undone, &undoneAt, &e.CreatedAt,
		)
	}
	if err != nil {
		return domain.StockLedgerEntry{}, err
	}
	if corID.Valid {
		v := corID.String
		e.CorrelationID = &v
	}
	if locID.Valid {
		v := locID.Int64
		e.LocationID = &v
	}
	if shopID.Valid {
		v := shopID.Int64
		e.ShoppingLocationID = &v
	}
	if recID.Valid {
		v := recID.Int64
		e.RecipeID = &v
	}
	if userID.Valid {
		v := userID.Int64
		e.UserID = &v
	}
	if due.Valid && due.String != "" {
		if d, err := plaindate.Parse(due.String); err == nil {
			e.BestBeforeDate = &d
		}
	}
	if purch.Valid && purch.String != "" {
		if d, err := plaindate.Parse(purch.String); err == nil {
			e.PurchasedDate = &d
		}
	}
	if used.Valid && used.String != "" {
		if d, err := plaindate.Parse(used.String); err == nil {
			e.UsedDate = &d
		}
	}
	if opened.Valid && opened.String != "" {
		if d, err := plaindate.Parse(opened.String); err == nil {
			e.OpenedDate = &d
		}
	}
	if priceMicros.Valid {
		m := money.Micros(priceMicros.Int64)
		e.PriceMicros = &m
		f := m.Float64()
		e.UnitPrice = &f
	}
	e.Spoiled = spoiled == 1
	e.Undone = undone == 1
	if undoneAt.Valid {
		v := undoneAt.String
		e.UndoneAt = &v
	}
	return e, nil
}

func loadFIFOLotsTx(ctx context.Context, q db.Queryer, productID int64, locID *int64, lotUID string, unopenedOnly bool) ([]domain.StockLot, error) {
	sb := strings.Builder{}
	sb.WriteString(`
		SELECT id, lot_uid, product_id, location_id, shopping_location_id, amount,
		       best_before_date, purchased_date, price_micros, opened, opened_date, note, created_at
		FROM stock_lots
		WHERE product_id = ?
	`)
	args := []any{productID}
	if locID != nil && *locID > 0 {
		sb.WriteString(` AND location_id = ?`)
		args = append(args, *locID)
	}
	if strings.TrimSpace(lotUID) != "" {
		sb.WriteString(` AND lot_uid = ?`)
		args = append(args, strings.TrimSpace(lotUID))
	}
	if unopenedOnly {
		sb.WriteString(` AND opened = 0`)
	}
	sb.WriteString(` ORDER BY opened DESC, COALESCE(best_before_date, '9999-12-31') ASC, purchased_date ASC, id ASC`)

	rows, err := q.QueryContext(ctx, sb.String(), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var lots []domain.StockLot
	for rows.Next() {
		l, err := scanLot(rows, false)
		if err != nil {
			return nil, err
		}
		lots = append(lots, l)
	}
	return lots, rows.Err()
}

func loadLotByIDTx(ctx context.Context, q db.Queryer, lotID int64) (domain.StockLot, error) {
	row := q.QueryRowContext(ctx, `
		SELECT sl.id, sl.lot_uid, sl.product_id, sl.location_id, l.name, sl.shopping_location_id, sl.amount,
		       sl.best_before_date, sl.purchased_date, sl.price_micros, sl.opened, sl.opened_date, sl.note, sl.created_at
		FROM stock_lots sl
		JOIN locations l ON l.id = sl.location_id
		WHERE sl.id = ?
	`, lotID)
	l, err := scanLot(row, true)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.StockLot{}, domain.NotFound("stock_lot", lotID)
	}
	return l, err
}

func scanLot(sc interface{ Scan(dest ...any) error }, withLocationName bool) (domain.StockLot, error) {
	var l domain.StockLot
	var shopID, priceMicros sql.NullInt64
	var due, openedDate sql.NullString
	var purch string
	var opened int
	var err error
	if withLocationName {
		err = sc.Scan(&l.ID, &l.LotUID, &l.ProductID, &l.LocationID, &l.LocationName, &shopID, &l.Amount, &due, &purch, &priceMicros, &opened, &openedDate, &l.Note, &l.CreatedAt)
	} else {
		err = sc.Scan(&l.ID, &l.LotUID, &l.ProductID, &l.LocationID, &shopID, &l.Amount, &due, &purch, &priceMicros, &opened, &openedDate, &l.Note, &l.CreatedAt)
	}
	if err != nil {
		return domain.StockLot{}, err
	}
	if shopID.Valid {
		v := shopID.Int64
		l.ShoppingLocationID = &v
	}
	if due.Valid && due.String != "" {
		if d, err := plaindate.Parse(due.String); err == nil {
			l.BestBeforeDate = &d
		}
	}
	if d, err := plaindate.Parse(purch); err == nil {
		l.PurchasedDate = d
	}
	if priceMicros.Valid {
		m := money.Micros(priceMicros.Int64)
		l.PriceMicros = &m
		f := m.Float64()
		l.UnitPrice = &f
	}
	l.Opened = opened == 1
	if openedDate.Valid && openedDate.String != "" {
		if d, err := plaindate.Parse(openedDate.String); err == nil {
			l.OpenedDate = &d
		}
	}
	return l, nil
}

func sumOwnStockTx(ctx context.Context, q db.Queryer, productID int64) (float64, error) {
	var total float64
	err := q.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount), 0) FROM stock_lots WHERE product_id = ?`, productID).Scan(&total)
	return total, err
}

func loadLocationTx(ctx context.Context, q db.Queryer, id int64) (domain.Location, error) {
	var l domain.Location
	var isFreezer, active int
	err := q.QueryRowContext(ctx, `SELECT id, name, description, is_freezer, active, created_at, updated_at FROM locations WHERE id = ?`, id).
		Scan(&l.ID, &l.Name, &l.Description, &isFreezer, &active, &l.CreatedAt, &l.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Location{}, domain.NotFound("location", id)
	}
	l.IsFreezer = isFreezer == 1
	l.Active = active == 1
	return l, err
}

const prodTxCols = `
	id, name, description, active, parent_product_id, product_group_id,
	location_id, default_consume_location_id, move_on_open, shopping_location_id,
	qu_id_stock, qu_id_purchase, qu_id_consume, qu_id_price,
	min_stock_amount, cumulate_min_stock_of_children, due_type,
	default_best_before_days, default_best_before_days_after_open,
	default_best_before_days_after_freezing, default_best_before_days_after_thawing,
	should_not_be_frozen, treat_opened_as_out_of_stock, disable_open, no_own_stock,
	hide_on_stock_overview, not_check_stock_fulfillment_for_recipes,
	enable_tare_weight, tare_weight, calories, quick_consume_amount, quick_open_amount,
	picture_file_name, created_at, updated_at
`

func loadProductTx(ctx context.Context, q db.Queryer, id int64) (domain.Product, error) {
	row := q.QueryRowContext(ctx, `SELECT `+prodTxCols+` FROM products WHERE id = ?`, id)
	p, err := scanProductRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Product{}, domain.NotFound("product", id)
	}
	return p, err
}

func loadChildProductsTx(ctx context.Context, q db.Queryer, parentID int64) ([]domain.Product, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+prodTxCols+` FROM products WHERE parent_product_id = ? AND active = 1 ORDER BY id ASC`, parentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Product
	for rows.Next() {
		p, err := scanProductRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func scanProductRow(sc interface{ Scan(dest ...any) error }) (domain.Product, error) {
	var p domain.Product
	var active, moveOnOpen, cumulate, shouldNotFreeze, treatOpened, disableOpen, noOwn, hideOverview, notCheckRecipe, enableTare int
	var parentID, groupID, consumeLocID, shopLocID sql.NullInt64
	var pic sql.NullString
	err := sc.Scan(
		&p.ID, &p.Name, &p.Description, &active, &parentID, &groupID,
		&p.LocationID, &consumeLocID, &moveOnOpen, &shopLocID,
		&p.QUIDStock, &p.QUIDPurchase, &p.QUIDConsume, &p.QUIDPrice,
		&p.MinStockAmount, &cumulate, &p.DueType,
		&p.DefaultBestBeforeDays, &p.DefaultBestBeforeDaysAfterOpen,
		&p.DefaultBestBeforeDaysAfterFreezing, &p.DefaultBestBeforeDaysAfterThawing,
		&shouldNotFreeze, &treatOpened, &disableOpen, &noOwn,
		&hideOverview, &notCheckRecipe,
		&enableTare, &p.TareWeight, &p.Calories, &p.QuickConsumeAmount, &p.QuickOpenAmount,
		&pic, &p.CreatedAt, &p.UpdatedAt,
	)
	if err != nil {
		return domain.Product{}, err
	}
	p.Active = active == 1
	p.MoveOnOpen = moveOnOpen == 1
	p.CumulateMinStockOfChildren = cumulate == 1
	p.ShouldNotBeFrozen = shouldNotFreeze == 1
	p.TreatOpenedAsOutOfStock = treatOpened == 1
	p.DisableOpen = disableOpen == 1
	p.NoOwnStock = noOwn == 1
	p.HideOnStockOverview = hideOverview == 1
	p.NotCheckStockFulfillmentForRecipes = notCheckRecipe == 1
	p.EnableTareWeight = enableTare == 1
	if parentID.Valid {
		v := parentID.Int64
		p.ParentProductID = &v
	}
	if groupID.Valid {
		v := groupID.Int64
		p.ProductGroupID = &v
	}
	if consumeLocID.Valid {
		v := consumeLocID.Int64
		p.DefaultConsumeLocationID = &v
	}
	if shopLocID.Valid {
		v := shopLocID.Int64
		p.ShoppingLocationID = &v
	}
	if pic.Valid && pic.String != "" {
		v := pic.String
		p.PictureFileName = &v
	}
	return p, nil
}

func nullableDate(d *plaindate.PlainDate) any {
	if d == nil || d.IsZero() {
		return nil
	}
	return d.String()
}

func nullableMicros(m *money.Micros) any {
	if m == nil {
		return nil
	}
	return int64(*m)
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
