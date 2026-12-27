package stock_test

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/DamiaPoquet/armarito/internal/db"
	"github.com/DamiaPoquet/armarito/internal/domain"
	"github.com/DamiaPoquet/armarito/internal/domain/auth"
	"github.com/DamiaPoquet/armarito/internal/domain/catalog"
	"github.com/DamiaPoquet/armarito/internal/domain/events"
	"github.com/DamiaPoquet/armarito/internal/domain/stock"
	"github.com/DamiaPoquet/armarito/internal/domain/unitgraph"
	"github.com/DamiaPoquet/armarito/internal/plaindate"
)

type stockFixture struct {
	store   *db.Store
	cat     *catalog.Service
	graph   *unitgraph.Graph
	auth    *auth.Service
	svc     *stock.Service
	pantry  domain.Location
	fridge  domain.Location
	freezer domain.Location
	gram    domain.QuantityUnit
	kg      domain.QuantityUnit
	piece   domain.QuantityUnit
	today   plaindate.PlainDate
}

func newFixture(t *testing.T) *stockFixture {
	t.Helper()
	ctx := context.Background()
	store, err := db.OpenTest(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	hub := events.NewHub()
	graph := unitgraph.New()
	cat := catalog.NewService(store, graph, hub)
	authSvc := auth.NewService(store, hub, time.Hour)
	svc := stock.NewService(store, cat, graph, authSvc, hub)

	today := plaindate.MustNew(2026, time.June, 10)
	svc.SetClock(func() plaindate.PlainDate { return today })

	pantry, _ := cat.CreateLocation(ctx, catalog.LocationInput{Name: "Pantry"})
	fridge, _ := cat.CreateLocation(ctx, catalog.LocationInput{Name: "Fridge"})
	freezer, _ := cat.CreateLocation(ctx, catalog.LocationInput{Name: "Freezer", IsFreezer: true})
	gram, _ := cat.CreateQuantityUnit(ctx, catalog.QuantityUnitInput{Name: "Gram", NamePlural: "Grams"})
	kg, _ := cat.CreateQuantityUnit(ctx, catalog.QuantityUnitInput{Name: "Kilogram", NamePlural: "Kilograms"})
	piece, _ := cat.CreateQuantityUnit(ctx, catalog.QuantityUnitInput{Name: "Piece", NamePlural: "Pieces"})
	_, _ = cat.CreateUnitConversion(ctx, catalog.UnitConversionInput{FromQUID: kg.ID, ToQUID: gram.ID, Factor: 1000})

	return &stockFixture{
		store: store, cat: cat, graph: graph, auth: authSvc, svc: svc,
		pantry: pantry, fridge: fridge, freezer: freezer,
		gram: gram, kg: kg, piece: piece, today: today,
	}
}

func TestPurchaseFIFOConsumeAndUndoGuard(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)

	milk, err := f.cat.CreateProduct(ctx, catalog.ProductInput{
		Name:                  "Whole Milk",
		LocationID:            f.fridge.ID,
		QUIDStock:             f.gram.ID,
		QUIDPurchase:          f.kg.ID,
		QUIDConsume:           f.gram.ID,
		DueType:               domain.DueTypeExpiration,
		DefaultBestBeforeDays: 7,
		MinStockAmount:        1000,
	})
	if err != nil {
		t.Fatalf("create product: %v", err)
	}

	// Purchase 1 kg (1000 g) expiring sooner, and 1 kg expiring later.
	dueSoon := f.today.AddDays(2)
	dueLater := f.today.AddDays(10)
	p1 := 2.50
	r1, err := f.svc.Purchase(ctx, stock.PurchaseInput{
		ProductID:      milk.ID,
		Amount:         1, // 1 kg -> 1000 g
		BestBeforeDate: &dueSoon,
		Price:          &p1,
	})
	if err != nil {
		t.Fatalf("purchase 1: %v", err)
	}
	p2 := 3.00
	_, err = f.svc.Purchase(ctx, stock.PurchaseInput{
		ProductID:      milk.ID,
		Amount:         1, // 1 kg -> 1000 g
		BestBeforeDate: &dueLater,
		Price:          &p2,
	})
	if err != nil {
		t.Fatalf("purchase 2: %v", err)
	}

	// Consume 1200 g -> must drain all 1000 g of earlier lot + 200 g of later lot.
	cRes, err := f.svc.Consume(ctx, stock.ConsumeInput{
		ProductID: milk.ID,
		Amount:    1200,
		Spoiled:   false,
	})
	if err != nil {
		t.Fatalf("consume: %v", err)
	}
	if len(cRes.Entries) != 2 {
		t.Fatalf("expected 2 FIFO ledger rows, got %d", len(cRes.Entries))
	}
	if cRes.Entries[0].LotUID != r1.LotUIDs[0] || math.Abs(cRes.Entries[0].Amount+1000) > 1e-6 {
		t.Fatalf("expected first lot drained first, got %+v", cRes.Entries[0])
	}

	// Attempting to undo purchase 1 must fail because consume touched that lot subsequently!
	if _, err := f.svc.UndoTransaction(ctx, r1.TransactionID); err == nil {
		t.Fatal("expected UndoTransaction on purchase 1 to fail due to subsequent consume booking")
	}

	// Undoing the consume must restore both lots cleanly back to 2000 g!
	if _, err := f.svc.UndoTransaction(ctx, cRes.TransactionID); err != nil {
		t.Fatalf("undo consume: %v", err)
	}
	det, err := f.svc.GetProductDetails(ctx, milk.ID)
	if err != nil {
		t.Fatalf("details: %v", err)
	}
	if math.Abs(det.StockAmount-2000) > 1e-6 {
		t.Fatalf("expected 2000 g after undo, got %v", det.StockAmount)
	}
	// Now undoing purchase 1 succeeds!
	if _, err := f.svc.UndoTransaction(ctx, r1.TransactionID); err != nil {
		t.Fatalf("undo purchase 1 after consume undone: %v", err)
	}
	det, _ = f.svc.GetProductDetails(ctx, milk.ID)
	if math.Abs(det.StockAmount-1000) > 1e-6 {
		t.Fatalf("expected 1000 g, got %v", det.StockAmount)
	}
}

func TestOpenMoveClampAndTransferFreezeThaw(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)

	sauce, err := f.cat.CreateProduct(ctx, catalog.ProductInput{
		Name:                               "Tomato Sauce",
		LocationID:                         f.pantry.ID,
		DefaultConsumeLocationID:           &f.fridge.ID,
		MoveOnOpen:                         true,
		QUIDStock:                          f.piece.ID,
		DefaultBestBeforeDays:              180,
		DefaultBestBeforeDaysAfterOpen:     4,
		DefaultBestBeforeDaysAfterFreezing: 90,
		DefaultBestBeforeDaysAfterThawing:  2,
	})
	if err != nil {
		t.Fatalf("create sauce: %v", err)
	}

	_, err = f.svc.Purchase(ctx, stock.PurchaseInput{ProductID: sauce.ID, Amount: 2})
	if err != nil {
		t.Fatalf("purchase: %v", err)
	}

	// Open 1 jar: should move to Fridge and clamp due date to today + 4 days.
	openRes, err := f.svc.Open(ctx, stock.OpenInput{ProductID: sauce.ID, Amount: 1})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	lots, _ := f.svc.ListProductLots(ctx, sauce.ID)
	if len(lots) != 2 {
		t.Fatalf("expected 2 lots after partial open, got %d", len(lots))
	}
	// FIFO puts opened lot first
	openedLot := lots[0]
	if !openedLot.Opened || openedLot.LocationID != f.fridge.ID {
		t.Fatalf("expected opened lot moved to fridge, got %+v", openedLot)
	}
	expectedClamp := f.today.AddDays(4)
	if openedLot.BestBeforeDate == nil || openedLot.BestBeforeDate.Compare(expectedClamp) != 0 {
		t.Fatalf("expected clamped due date %s, got %v", expectedClamp, openedLot.BestBeforeDate)
	}

	// Undo open restores unopened state & original pantry location & original due date.
	if _, err := f.svc.UndoTransaction(ctx, openRes.TransactionID); err != nil {
		t.Fatalf("undo open: %v", err)
	}

	// Transfer 1 jar from Pantry -> Freezer -> due date becomes today + 90 days.
	tfFreeze, err := f.svc.Transfer(ctx, stock.TransferInput{
		ProductID:      sauce.ID,
		Amount:         1,
		LocationFromID: f.pantry.ID,
		LocationToID:   f.freezer.ID,
	})
	if err != nil {
		t.Fatalf("freeze transfer: %v", err)
	}
	lots, _ = f.svc.ListProductLots(ctx, sauce.ID)
	var frozenLot *domain.StockLot
	for i := range lots {
		if lots[i].LocationID == f.freezer.ID {
			frozenLot = &lots[i]
		}
	}
	if frozenLot == nil || frozenLot.BestBeforeDate == nil || frozenLot.BestBeforeDate.Compare(f.today.AddDays(90)) != 0 {
		t.Fatalf("expected frozen due date +90d, got %+v", frozenLot)
	}

	// Transfer Freezer -> Fridge -> thawed due date becomes today + 2 days.
	if _, err := f.svc.Transfer(ctx, stock.TransferInput{
		ProductID:      sauce.ID,
		Amount:         1,
		LocationFromID: f.freezer.ID,
		LocationToID:   f.fridge.ID,
	}); err != nil {
		t.Fatalf("thaw transfer: %v", err)
	}
	lots, _ = f.svc.ListProductLots(ctx, sauce.ID)
	var thawedLot *domain.StockLot
	for i := range lots {
		if lots[i].LocationID == f.fridge.ID {
			thawedLot = &lots[i]
		}
	}
	if thawedLot == nil || thawedLot.BestBeforeDate == nil || thawedLot.BestBeforeDate.Compare(f.today.AddDays(2)) != 0 {
		t.Fatalf("expected thawed due date +2d, got %+v", thawedLot)
	}
	_ = tfFreeze
}

func TestTareWeightAndSubproductSubstitutionAndVolatile(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)

	// Tare weight product (jar weighs 200 g)
	oats, _ := f.cat.CreateProduct(ctx, catalog.ProductInput{
		Name:             "Rolled Oats",
		LocationID:       f.pantry.ID,
		QUIDStock:        f.gram.ID,
		EnableTareWeight: true,
		TareWeight:       200,
	})
	// Purchase gross weight 700 g -> net added = 700 - 200 = 500 g.
	if _, err := f.svc.Purchase(ctx, stock.PurchaseInput{ProductID: oats.ID, Amount: 700}); err != nil {
		t.Fatalf("tare purchase: %v", err)
	}
	// Consume gross remaining weight 550 g -> net consumed = (500 + 200) - 550 = 150 g -> 350 g remaining.
	if _, err := f.svc.Consume(ctx, stock.ConsumeInput{ProductID: oats.ID, Amount: 550}); err != nil {
		t.Fatalf("tare consume: %v", err)
	}
	det, _ := f.svc.GetProductDetails(ctx, oats.ID)
	if math.Abs(det.StockAmount-350) > 1e-6 {
		t.Fatalf("expected 350 g after tare consume, got %v", det.StockAmount)
	}
	// Inventory gross weight 600 g -> target net 400 g -> +50 g correction.
	if _, err := f.svc.Inventory(ctx, stock.InventoryInput{ProductID: oats.ID, NewAmount: 600}); err != nil {
		t.Fatalf("tare inventory: %v", err)
	}
	det, _ = f.svc.GetProductDetails(ctx, oats.ID)
	if math.Abs(det.StockAmount-400) > 1e-6 {
		t.Fatalf("expected 400 g after tare inventory, got %v", det.StockAmount)
	}

	// Parent + Child subproduct substitution
	flourParent, _ := f.cat.CreateProduct(ctx, catalog.ProductInput{
		Name:           "Flour",
		LocationID:     f.pantry.ID,
		QUIDStock:      f.gram.ID,
		NoOwnStock:     true,
		MinStockAmount: 1000,
	})
	flourChild, _ := f.cat.CreateProduct(ctx, catalog.ProductInput{
		Name:            "Organic Wheat Flour",
		ParentProductID: &flourParent.ID,
		LocationID:      f.pantry.ID,
		QUIDStock:       f.gram.ID,
	})
	expiredDate := f.today.AddDays(-2)
	_, _ = f.svc.Purchase(ctx, stock.PurchaseInput{ProductID: flourChild.ID, Amount: 600, BestBeforeDate: &expiredDate})

	// Consuming 250 g of parent with AllowSubproductSubstitution consumes from child!
	if _, err := f.svc.Consume(ctx, stock.ConsumeInput{
		ProductID:                   flourParent.ID,
		Amount:                      250,
		AllowSubproductSubstitution: true,
	}); err != nil {
		t.Fatalf("subproduct consume: %v", err)
	}
	childDet, _ := f.svc.GetProductDetails(ctx, flourChild.ID)
	if math.Abs(childDet.StockAmount-350) > 1e-6 {
		t.Fatalf("expected child remaining 350 g, got %v", childDet.StockAmount)
	}

	// Volatile stock check: parent is below min stock (350 < 1000), child is overdue (-2d best_before).
	vol, err := f.svc.GetVolatile(ctx, 5)
	if err != nil {
		t.Fatalf("volatile: %v", err)
	}
	if len(vol.Overdue) == 0 || len(vol.Missing) == 0 {
		t.Fatalf("expected overdue and missing entries, got %+v", vol)
	}
}
