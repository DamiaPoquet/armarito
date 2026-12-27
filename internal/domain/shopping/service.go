package shopping

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"strings"

	"github.com/DamiaPoquet/armarito/internal/db"
	"github.com/DamiaPoquet/armarito/internal/domain"
	"github.com/DamiaPoquet/armarito/internal/domain/auth"
	"github.com/DamiaPoquet/armarito/internal/domain/catalog"
	"github.com/DamiaPoquet/armarito/internal/domain/events"
	"github.com/DamiaPoquet/armarito/internal/domain/stock"
	"github.com/DamiaPoquet/armarito/internal/domain/unitgraph"
)

const eps = 1e-6

// Service manages multiple shopping lists, smart auto-fill, and purchase-to-stock conversion.
type Service struct {
	store   *db.Store
	catalog *catalog.Service
	stock   *stock.Service
	graph   *unitgraph.Graph
	auth    *auth.Service
	events  *events.Hub
}

func NewService(store *db.Store, cat *catalog.Service, stk *stock.Service, graph *unitgraph.Graph, authSvc *auth.Service, hub *events.Hub) *Service {
	return &Service{
		store:   store,
		catalog: cat,
		stock:   stk,
		graph:   graph,
		auth:    authSvc,
		events:  hub,
	}
}

func (s *Service) publish(topic string, payload any) {
	if s.events != nil {
		s.events.Publish(topic, payload)
	}
}

type ListInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

func (s *Service) ListShoppingLists(ctx context.Context) ([]domain.ShoppingList, error) {
	rows, err := s.store.Reader().QueryContext(ctx, `
		SELECT sl.id, sl.name, sl.description, sl.created_at, sl.updated_at,
		       COUNT(sli.id) AS item_count,
		       COALESCE(SUM(CASE WHEN sli.done = 1 THEN 1 ELSE 0 END), 0) AS done_count
		FROM shopping_lists sl
		LEFT JOIN shopping_list_items sli ON sli.shopping_list_id = sl.id
		GROUP BY sl.id
		ORDER BY sl.id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.ShoppingList{}
	for rows.Next() {
		var l domain.ShoppingList
		if err := rows.Scan(&l.ID, &l.Name, &l.Description, &l.CreatedAt, &l.UpdatedAt, &l.ItemCount, &l.DoneCount); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (s *Service) GetShoppingList(ctx context.Context, id int64) (domain.ShoppingList, error) {
	var l domain.ShoppingList
	err := s.store.Reader().QueryRowContext(ctx, `
		SELECT sl.id, sl.name, sl.description, sl.created_at, sl.updated_at,
		       COUNT(sli.id), COALESCE(SUM(CASE WHEN sli.done = 1 THEN 1 ELSE 0 END), 0)
		FROM shopping_lists sl
		LEFT JOIN shopping_list_items sli ON sli.shopping_list_id = sl.id
		WHERE sl.id = ?
		GROUP BY sl.id
	`, id).Scan(&l.ID, &l.Name, &l.Description, &l.CreatedAt, &l.UpdatedAt, &l.ItemCount, &l.DoneCount)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ShoppingList{}, domain.NotFound("shopping_list", id)
	}
	return l, err
}

func (s *Service) CreateShoppingList(ctx context.Context, in ListInput) (domain.ShoppingList, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return domain.ShoppingList{}, domain.InvalidInput("shopping list name is required")
	}
	var id int64
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO shopping_lists (name, description) VALUES (?, ?)`, name, strings.TrimSpace(in.Description))
		if err != nil {
			return domain.MapSQLiteError(err, "create shopping list")
		}
		id, err = res.LastInsertId()
		return err
	})
	if err != nil {
		return domain.ShoppingList{}, err
	}
	l, err := s.GetShoppingList(ctx, id)
	if err == nil {
		s.publish("shopping.list.created", l)
	}
	return l, err
}

func (s *Service) UpdateShoppingList(ctx context.Context, id int64, in ListInput) (domain.ShoppingList, error) {
	cur, err := s.GetShoppingList(ctx, id)
	if err != nil {
		return domain.ShoppingList{}, err
	}
	name := cur.Name
	if strings.TrimSpace(in.Name) != "" {
		name = strings.TrimSpace(in.Name)
	}
	err = s.store.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`UPDATE shopping_lists SET name = ?, description = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`,
			name, strings.TrimSpace(in.Description), id)
		return domain.MapSQLiteError(err, "update shopping list")
	})
	if err != nil {
		return domain.ShoppingList{}, err
	}
	return s.GetShoppingList(ctx, id)
}

func (s *Service) DeleteShoppingList(ctx context.Context, id int64) error {
	if id == 1 {
		return domain.Unprocessable("cannot_delete_default_list", "Default Shopping List Protected", "shopping list 1 cannot be deleted")
	}
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM shopping_lists WHERE id = ?`, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return domain.NotFound("shopping_list", id)
		}
		return nil
	})
	if err == nil {
		s.publish("shopping.list.deleted", map[string]any{"id": id})
	}
	return err
}

// ============================================================================
// SHOPPING LIST ITEMS
// ============================================================================

type ItemInput struct {
	ProductID *int64  `json:"product_id"`
	Amount    float64 `json:"amount"`
	QUID      *int64  `json:"qu_id"`
	Note      string  `json:"note"`
	Done      bool    `json:"done"`
}

type UpdateItemInput struct {
	Amount *float64 `json:"amount,omitempty"`
	QUID   *int64   `json:"qu_id,omitempty"`
	Note   *string  `json:"note,omitempty"`
	Done   *bool    `json:"done,omitempty"`
}

func (s *Service) ListItems(ctx context.Context, listID int64) ([]domain.ShoppingListItem, error) {
	if _, err := s.GetShoppingList(ctx, listID); err != nil {
		return nil, err
	}
	rows, err := s.store.Reader().QueryContext(ctx, `
		SELECT sli.id, sli.shopping_list_id, sli.product_id,
		       COALESCE(p.name, ''), COALESCE(pg.name, ''),
		       sli.amount, sli.qu_id, COALESCE(qu.name, COALESCE(pqu.name, '')),
		       sli.note, sli.done, sli.created_at, sli.updated_at
		FROM shopping_list_items sli
		LEFT JOIN products p ON p.id = sli.product_id
		LEFT JOIN product_groups pg ON pg.id = p.product_group_id
		LEFT JOIN quantity_units qu ON qu.id = sli.qu_id
		LEFT JOIN quantity_units pqu ON pqu.id = p.qu_id_purchase
		WHERE sli.shopping_list_id = ?
		ORDER BY sli.done ASC, COALESCE(pg.sort_order, 9999) ASC, COALESCE(pg.name, 'zzz') ASC, COALESCE(p.name, sli.note) COLLATE NOCASE ASC, sli.id ASC
	`, listID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []domain.ShoppingListItem{}
	for rows.Next() {
		var it domain.ShoppingListItem
		var pid, quID sql.NullInt64
		var done int
		if err := rows.Scan(&it.ID, &it.ShoppingListID, &pid, &it.ProductName, &it.GroupName,
			&it.Amount, &quID, &it.UnitName, &it.Note, &done, &it.CreatedAt, &it.UpdatedAt); err != nil {
			return nil, err
		}
		if pid.Valid {
			v := pid.Int64
			it.ProductID = &v
		}
		if quID.Valid {
			v := quID.Int64
			it.QUID = &v
		}
		it.Done = done == 1
		out = append(out, it)
	}
	return out, rows.Err()
}

func (s *Service) GetItem(ctx context.Context, itemID int64) (domain.ShoppingListItem, error) {
	var it domain.ShoppingListItem
	var pid, quID sql.NullInt64
	var done int
	err := s.store.Reader().QueryRowContext(ctx, `
		SELECT sli.id, sli.shopping_list_id, sli.product_id,
		       COALESCE(p.name, ''), COALESCE(pg.name, ''),
		       sli.amount, sli.qu_id, COALESCE(qu.name, COALESCE(pqu.name, '')),
		       sli.note, sli.done, sli.created_at, sli.updated_at
		FROM shopping_list_items sli
		LEFT JOIN products p ON p.id = sli.product_id
		LEFT JOIN product_groups pg ON pg.id = p.product_group_id
		LEFT JOIN quantity_units qu ON qu.id = sli.qu_id
		LEFT JOIN quantity_units pqu ON pqu.id = p.qu_id_purchase
		WHERE sli.id = ?
	`, itemID).Scan(&it.ID, &it.ShoppingListID, &pid, &it.ProductName, &it.GroupName,
		&it.Amount, &quID, &it.UnitName, &it.Note, &done, &it.CreatedAt, &it.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ShoppingListItem{}, domain.NotFound("shopping_list_item", itemID)
	}
	if pid.Valid {
		v := pid.Int64
		it.ProductID = &v
	}
	if quID.Valid {
		v := quID.Int64
		it.QUID = &v
	}
	it.Done = done == 1
	return it, err
}

// AddItem adds an item to listID. If an unchecked item for the same product and unit exists,
// it increments the existing row's amount cleanly instead of duplicating entries.
func (s *Service) AddItem(ctx context.Context, listID int64, in ItemInput) (domain.ShoppingListItem, error) {
	if listID <= 0 {
		listID = 1
	}
	if in.ProductID == nil && strings.TrimSpace(in.Note) == "" {
		return domain.ShoppingListItem{}, domain.InvalidInput("either product_id or note is required")
	}
	amt := in.Amount
	if amt <= 0 {
		amt = 1
	}
	quID := in.QUID
	if in.ProductID != nil && quID == nil {
		if prod, err := s.catalog.GetProduct(ctx, *in.ProductID); err == nil {
			q := prod.QUIDPurchase
			quID = &q
		}
	}

	var itemID int64
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		var err error
		itemID, err = s.addItemTx(ctx, tx, listID, in.ProductID, amt, quID, strings.TrimSpace(in.Note), in.Done)
		return err
	})
	if err != nil {
		return domain.ShoppingListItem{}, err
	}
	item, err := s.GetItem(ctx, itemID)
	if err == nil {
		s.publish("shopping.changed", map[string]any{"list_id": listID, "item_id": item.ID})
	}
	return item, err
}

func (s *Service) addItemTx(ctx context.Context, tx *sql.Tx, listID int64, productID *int64, amt float64, quID *int64, note string, done bool) (int64, error) {
	if productID != nil && !done {
		var existingID int64
		var existingAmt float64
		var existingNote string
		var err error
		if quID != nil {
			err = tx.QueryRowContext(ctx, `
				SELECT id, amount, note FROM shopping_list_items
				WHERE shopping_list_id = ? AND product_id = ? AND qu_id = ? AND done = 0
				ORDER BY id ASC LIMIT 1
			`, listID, *productID, *quID).Scan(&existingID, &existingAmt, &existingNote)
		} else {
			err = tx.QueryRowContext(ctx, `
				SELECT id, amount, note FROM shopping_list_items
				WHERE shopping_list_id = ? AND product_id = ? AND qu_id IS NULL AND done = 0
				ORDER BY id ASC LIMIT 1
			`, listID, *productID).Scan(&existingID, &existingAmt, &existingNote)
		}
		if err == nil {
			mergedNote := existingNote
			if note != "" && !strings.Contains(existingNote, note) {
				if mergedNote != "" {
					mergedNote += "; "
				}
				mergedNote += note
			}
			_, err = tx.ExecContext(ctx, `
				UPDATE shopping_list_items
				SET amount = ?, note = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
				WHERE id = ?
			`, existingAmt+amt, mergedNote, existingID)
			return existingID, err
		}
	}

	doneInt := 0
	if done {
		doneInt = 1
	}
	res, err := tx.ExecContext(ctx, `
		INSERT INTO shopping_list_items (shopping_list_id, product_id, amount, qu_id, note, done)
		VALUES (?, ?, ?, ?, ?, ?)
	`, listID, productID, amt, quID, note, doneInt)
	if err != nil {
		return 0, domain.MapSQLiteError(err, "add shopping list item")
	}
	return res.LastInsertId()
}

// AddProductStockShortfallTx is a hook-compatible helper used when stock drops below min_stock.
func (s *Service) AddProductStockShortfallTx(ctx context.Context, tx *sql.Tx, productID int64, missingStockAmt float64) error {
	listID := int64(1)
	if s.auth != nil {
		listID = int64(s.auth.GetSettingInt(ctx, "shopping_list_auto_add_list_id", 1))
	}
	var quStock, quPurchase int64
	if err := tx.QueryRowContext(ctx, `SELECT qu_id_stock, qu_id_purchase FROM products WHERE id = ?`, productID).Scan(&quStock, &quPurchase); err != nil {
		return err
	}
	amt := missingStockAmt
	qu := quStock
	if f, ok := s.graph.Factor(productID, quStock, quPurchase); ok && f > 0 {
		amt = missingStockAmt * f
		qu = quPurchase
	}
	if s.auth != nil && s.auth.GetSettingBool(ctx, "shopping_list_round_up", false) {
		amt = math.Ceil(amt)
	}
	if amt <= eps {
		return nil
	}
	_, err := s.addItemTx(ctx, tx, listID, &productID, math.Round(amt*10000)/10000, &qu, "", false)
	return err
}

func (s *Service) UpdateItem(ctx context.Context, listID, itemID int64, in UpdateItemInput) (domain.ShoppingListItem, error) {
	cur, err := s.GetItem(ctx, itemID)
	if err != nil {
		return domain.ShoppingListItem{}, err
	}
	if listID > 0 && cur.ShoppingListID != listID {
		return domain.ShoppingListItem{}, domain.NotFound("shopping_list_item", itemID)
	}
	amt := cur.Amount
	if in.Amount != nil {
		if *in.Amount <= 0 {
			return domain.ShoppingListItem{}, domain.InvalidInput("amount must be > 0")
		}
		amt = *in.Amount
	}
	quID := cur.QUID
	if in.QUID != nil {
		quID = in.QUID
	}
	note := cur.Note
	if in.Note != nil {
		note = strings.TrimSpace(*in.Note)
	}
	done := cur.Done
	if in.Done != nil {
		done = *in.Done
	}
	doneInt := 0
	if done {
		doneInt = 1
	}
	err = s.store.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
			UPDATE shopping_list_items
			SET amount = ?, qu_id = ?, note = ?, done = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
			WHERE id = ?
		`, amt, quID, note, doneInt, itemID)
		return domain.MapSQLiteError(err, "update shopping list item")
	})
	if err != nil {
		return domain.ShoppingListItem{}, err
	}
	it, err := s.GetItem(ctx, itemID)
	if err == nil {
		s.publish("shopping.changed", map[string]any{"list_id": cur.ShoppingListID, "item_id": it.ID})
	}
	return it, err
}

func (s *Service) DeleteItem(ctx context.Context, listID, itemID int64) error {
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM shopping_list_items WHERE id = ? AND shopping_list_id = ?`, itemID, listID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return domain.NotFound("shopping_list_item", itemID)
		}
		return nil
	})
	if err == nil {
		s.publish("shopping.changed", map[string]any{"list_id": listID, "deleted_item_id": itemID})
	}
	return err
}

func (s *Service) Clear(ctx context.Context, listID int64, doneOnly bool) (int64, error) {
	var removed int64
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		var res sql.Result
		var err error
		if doneOnly {
			res, err = tx.ExecContext(ctx, `DELETE FROM shopping_list_items WHERE shopping_list_id = ? AND done = 1`, listID)
		} else {
			res, err = tx.ExecContext(ctx, `DELETE FROM shopping_list_items WHERE shopping_list_id = ?`, listID)
		}
		if err != nil {
			return err
		}
		removed, _ = res.RowsAffected()
		return nil
	})
	if err == nil {
		s.publish("shopping.changed", map[string]any{"list_id": listID, "cleared": removed})
	}
	return removed, err
}

// AddMissingProducts adds all products currently below min_stock_amount (minus already listed qty).
func (s *Service) AddMissingProducts(ctx context.Context, listID int64) (int, error) {
	if listID <= 0 {
		listID = 1
	}
	if _, err := s.GetShoppingList(ctx, listID); err != nil {
		return 0, err
	}
	vol, err := s.stock.GetVolatile(ctx, 0)
	if err != nil {
		return 0, err
	}
	roundUp := s.auth != nil && s.auth.GetSettingBool(ctx, "shopping_list_round_up", false)
	added := 0
	for _, m := range vol.Missing {
		net := m.AmountMissing - m.OnShoppingList
		if net <= eps {
			continue
		}
		prod, err := s.catalog.GetProduct(ctx, m.ProductID)
		if err != nil {
			continue
		}
		quID := prod.QUIDStock
		amt := net
		if f, ok := s.graph.Factor(prod.ID, prod.QUIDStock, prod.QUIDPurchase); ok && f > 0 {
			amt = net * f
			quID = prod.QUIDPurchase
		}
		if roundUp {
			amt = math.Ceil(amt)
		}
		pid := prod.ID
		if _, err := s.AddItem(ctx, listID, ItemInput{
			ProductID: &pid,
			Amount:    math.Round(amt*10000) / 10000,
			QUID:      &quID,
		}); err == nil {
			added++
		}
	}
	return added, nil
}

// AddVolatileProducts adds overdue and/or expired (and optionally due-soon) products to listID.
func (s *Service) AddVolatileProducts(ctx context.Context, listID int64, includeDue, includeOverdue, includeExpired bool) (int, error) {
	if listID <= 0 {
		listID = 1
	}
	vol, err := s.stock.GetVolatile(ctx, 0)
	if err != nil {
		return 0, err
	}
	seen := map[int64]bool{}
	var candidates []domain.StockOverviewItem
	if includeExpired {
		candidates = append(candidates, vol.Expired...)
	}
	if includeOverdue {
		candidates = append(candidates, vol.Overdue...)
	}
	if includeDue {
		candidates = append(candidates, vol.DueProducts...)
	}
	added := 0
	for _, c := range candidates {
		if seen[c.ProductID] || c.OnShoppingList {
			continue
		}
		seen[c.ProductID] = true
		pid := c.ProductID
		qu := c.Product.QUIDPurchase
		if _, err := s.AddItem(ctx, listID, ItemInput{
			ProductID: &pid,
			Amount:    1,
			QUID:      &qu,
		}); err == nil {
			added++
		}
	}
	return added, nil
}

// PurchaseCheckedResult reports how many checked shopping items were moved to stock.
type PurchaseCheckedResult struct {
	TransactionID string `json:"transaction_id"`
	StockedCount  int    `json:"stocked_count"`
	SkippedNotes  int    `json:"skipped_notes"`
}

// PurchaseCheckedToStock atomically moves all checked (done=1) product items on listID into Stock.
func (s *Service) PurchaseCheckedToStock(ctx context.Context, listID int64, userID *int64) (PurchaseCheckedResult, error) {
	items, err := s.ListItems(ctx, listID)
	if err != nil {
		return PurchaseCheckedResult{}, err
	}
	var checked []domain.ShoppingListItem
	for _, it := range items {
		if it.Done {
			checked = append(checked, it)
		}
	}
	if len(checked) == 0 {
		return PurchaseCheckedResult{}, nil
	}

	var result PurchaseCheckedResult
	err = s.store.WithTx(ctx, func(tx *sql.Tx) error {
		txID := ""
		for _, it := range checked {
			if it.ProductID == nil {
				result.SkippedNotes++
				continue
			}
			mRes, err := s.stock.AddInTx(ctx, tx, stock.PurchaseInput{
				ProductID:     *it.ProductID,
				Amount:        it.Amount,
				QUID:          it.QUID,
				ExactAmount:   true,
				Note:          it.Note,
				TransactionID: txID,
				UserID:        userID,
			})
			if err != nil {
				return err
			}
			if txID == "" {
				txID = mRes.TransactionID
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM shopping_list_items WHERE id = ?`, it.ID); err != nil {
				return err
			}
			result.StockedCount++
		}
		result.TransactionID = txID
		return nil
	})
	if err == nil && result.StockedCount > 0 {
		s.publish("stock.changed", map[string]any{"op": "purchase_checked", "list_id": listID, "transaction_id": result.TransactionID})
		s.publish("shopping.changed", map[string]any{"list_id": listID, "stocked": result.StockedCount})
	}
	return result, err
}
