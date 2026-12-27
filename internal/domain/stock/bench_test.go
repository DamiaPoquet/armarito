package stock_test

import (
	"context"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/DamiaPoquet/armarito/internal/db"
	"github.com/DamiaPoquet/armarito/internal/domain/auth"
	"github.com/DamiaPoquet/armarito/internal/domain/catalog"
	"github.com/DamiaPoquet/armarito/internal/domain/events"
	"github.com/DamiaPoquet/armarito/internal/domain/stock"
	"github.com/DamiaPoquet/armarito/internal/domain/unitgraph"
	"github.com/DamiaPoquet/armarito/internal/plaindate"
)

func TestEditLotUndoCompactAndMergeProducts(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)

	p1, _ := f.cat.CreateProduct(ctx, catalog.ProductInput{Name: "Brown Rice", LocationID: f.pantry.ID, QUIDStock: f.gram.ID, DefaultBestBeforeDays: 180})
	p2, _ := f.cat.CreateProduct(ctx, catalog.ProductInput{Name: "Wholegrain Brown Rice", LocationID: f.pantry.ID, QUIDStock: f.kg.ID, DefaultBestBeforeDays: 180})

	// Create 2 identical lots on p1 and verify CompactLots merges them into 1.
	due := f.today.AddDays(90)
	_, _ = f.svc.Purchase(ctx, stock.PurchaseInput{ProductID: p1.ID, Amount: 250, BestBeforeDate: &due})
	_, _ = f.svc.Purchase(ctx, stock.PurchaseInput{ProductID: p1.ID, Amount: 250, BestBeforeDate: &due})
	merged, err := f.svc.CompactLots(ctx, &p1.ID)
	if err != nil || merged != 1 {
		t.Fatalf("expected 1 merged lot, got %d err=%v", merged, err)
	}
	lots, _ := f.svc.ListProductLots(ctx, p1.ID)
	if len(lots) != 1 || math.Abs(lots[0].Amount-500) > 1e-6 {
		t.Fatalf("expected 1 lot of 500g, got %+v", lots)
	}

	// EditLot + UndoTransaction restores original amount & note.
	newAmt := 420.0
	newNote := "Weighed after transfer"
	edited, editRes, err := f.svc.EditLot(ctx, lots[0].ID, stock.EditLotInput{Amount: &newAmt, Note: &newNote})
	if err != nil || math.Abs(edited.Amount-420) > 1e-6 || edited.Note != newNote {
		t.Fatalf("edit lot failed: %+v err=%v", edited, err)
	}
	if _, err := f.svc.UndoTransaction(ctx, editRes.TransactionID); err != nil {
		t.Fatalf("undo edit lot: %v", err)
	}
	restored, _ := f.svc.GetLot(ctx, lots[0].ID)
	if math.Abs(restored.Amount-500) > 1e-6 || restored.Note != "" {
		t.Fatalf("expected restored lot 500g empty note, got %+v", restored)
	}

	// Merge p2 (1 kg) into p1 (500 g) -> p1 should hold 1500 g!
	_, _ = f.svc.Purchase(ctx, stock.PurchaseInput{ProductID: p2.ID, Amount: 1})
	if err := f.svc.MergeProducts(ctx, p1.ID, p2.ID); err != nil {
		t.Fatalf("merge products: %v", err)
	}
	det, _ := f.svc.GetProductDetails(ctx, p1.ID)
	if math.Abs(det.StockAmount-1500) > 1e-6 {
		t.Fatalf("expected 1500 g after merge, got %v", det.StockAmount)
	}
	if _, err := f.cat.GetProduct(ctx, p2.ID); err == nil {
		t.Fatal("expected merged source product to be deleted")
	}
}

func BenchmarkStockOverview500Products2000Lots(b *testing.B) {
	ctx := context.Background()
	store, err := db.OpenTest(ctx, b.TempDir())
	if err != nil {
		b.Fatalf("open db: %v", err)
	}
	defer store.Close()

	hub := events.NewHub()
	graph := unitgraph.New()
	cat := catalog.NewService(store, graph, hub)
	authSvc := auth.NewService(store, hub, time.Hour)
	svc := stock.NewService(store, cat, graph, authSvc, hub)

	pantry, _ := cat.CreateLocation(ctx, catalog.LocationInput{Name: "Pantry"})
	piece, _ := cat.CreateQuantityUnit(ctx, catalog.QuantityUnitInput{Name: "Piece", NamePlural: "Pieces"})
	today := plaindate.Today()

	for i := 0; i < 500; i++ {
		p, err := cat.CreateProduct(ctx, catalog.ProductInput{
			Name:                  fmt.Sprintf("Product %04d", i),
			LocationID:            pantry.ID,
			QUIDStock:             piece.ID,
			DefaultBestBeforeDays: 30,
			MinStockAmount:        2,
		})
		if err != nil {
			b.Fatal(err)
		}
		for j := 0; j < 4; j++ {
			due := today.AddDays((i + j) % 60)
			if _, err := svc.Purchase(ctx, stock.PurchaseInput{ProductID: p.ID, Amount: 2, BestBeforeDate: &due}); err != nil {
				b.Fatal(err)
			}
		}
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ov, err := svc.GetOverview(ctx, stock.OverviewFilter{})
		if err != nil || len(ov) != 500 {
			b.Fatalf("overview len=%d err=%v", len(ov), err)
		}
	}
}

func BenchmarkStockPurchaseConsumeRoundTrip(b *testing.B) {
	ctx := context.Background()
	store, err := db.OpenTest(ctx, b.TempDir())
	if err != nil {
		b.Fatalf("open db: %v", err)
	}
	defer store.Close()

	hub := events.NewHub()
	graph := unitgraph.New()
	cat := catalog.NewService(store, graph, hub)
	authSvc := auth.NewService(store, hub, time.Hour)
	svc := stock.NewService(store, cat, graph, authSvc, hub)

	pantry, _ := cat.CreateLocation(ctx, catalog.LocationInput{Name: "Pantry"})
	piece, _ := cat.CreateQuantityUnit(ctx, catalog.QuantityUnitInput{Name: "Piece", NamePlural: "Pieces"})
	p, _ := cat.CreateProduct(ctx, catalog.ProductInput{Name: "Benchmark Beans", LocationID: pantry.ID, QUIDStock: piece.ID, DefaultBestBeforeDays: 90})

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := svc.Purchase(ctx, stock.PurchaseInput{ProductID: p.ID, Amount: 1}); err != nil {
			b.Fatal(err)
		}
		if _, err := svc.Consume(ctx, stock.ConsumeInput{ProductID: p.ID, Amount: 1}); err != nil {
			b.Fatal(err)
		}
	}
}
