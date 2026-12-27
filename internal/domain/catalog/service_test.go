package catalog_test

import (
	"context"
	"testing"

	"github.com/DamiaPoquet/armarito/internal/db"
	"github.com/DamiaPoquet/armarito/internal/domain/catalog"
	"github.com/DamiaPoquet/armarito/internal/domain/events"
	"github.com/DamiaPoquet/armarito/internal/domain/unitgraph"
)

func TestCatalogCRUDCycleDetectionAndFTS5(t *testing.T) {
	ctx := context.Background()
	store, err := db.OpenTest(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer store.Close()

	graph := unitgraph.New()
	svc := catalog.NewService(store, graph, events.NewHub())

	pantry, err := svc.CreateLocation(ctx, catalog.LocationInput{Name: "Pantry"})
	if err != nil {
		t.Fatalf("create location: %v", err)
	}
	gram, err := svc.CreateQuantityUnit(ctx, catalog.QuantityUnitInput{Name: "Gram", NamePlural: "Grams"})
	if err != nil {
		t.Fatalf("create gram: %v", err)
	}
	kg, err := svc.CreateQuantityUnit(ctx, catalog.QuantityUnitInput{Name: "Kilogram", NamePlural: "Kilograms"})
	if err != nil {
		t.Fatalf("create kg: %v", err)
	}
	if _, err := svc.CreateUnitConversion(ctx, catalog.UnitConversionInput{
		FromQUID: kg.ID, ToQUID: gram.ID, Factor: 1000,
	}); err != nil {
		t.Fatalf("create conversion: %v", err)
	}
	if f, ok := graph.Factor(0, kg.ID, gram.ID); !ok || f != 1000 {
		t.Fatalf("expected graph auto-reload factor 1000, got %v %v", f, ok)
	}

	parent, err := svc.CreateProduct(ctx, catalog.ProductInput{
		Name:        "Flour",
		Description: "All-purpose baking flour",
		LocationID:  pantry.ID,
		QUIDStock:   gram.ID,
	})
	if err != nil {
		t.Fatalf("create parent product: %v", err)
	}
	child, err := svc.CreateProduct(ctx, catalog.ProductInput{
		Name:            "Organic Bread Flour",
		Description:     "High-protein sourdough flour",
		ParentProductID: &parent.ID,
		LocationID:      pantry.ID,
		QUIDStock:       gram.ID,
	})
	if err != nil {
		t.Fatalf("create child product: %v", err)
	}

	// Attempting to make parent a child of child must fail cycle detection.
	if _, err := svc.UpdateProduct(ctx, parent.ID, catalog.ProductInput{
		Name:            parent.Name,
		ParentProductID: &child.ID,
	}); err == nil {
		t.Fatal("expected parent cycle detection error")
	}

	// Barcode + FTS5 search
	if _, err := svc.CreateBarcode(ctx, child.ID, catalog.BarcodeInput{Barcode: "8412345678901"}); err != nil {
		t.Fatalf("create barcode: %v", err)
	}
	hits, err := svc.Search(ctx, "sourd", 10)
	if err != nil {
		t.Fatalf("fts search: %v", err)
	}
	if len(hits.Products) != 1 || hits.Products[0].ID != child.ID {
		t.Fatalf("expected Organic Bread Flour hit, got %+v", hits.Products)
	}
	bhits, err := svc.Search(ctx, "841234", 10)
	if err != nil || len(bhits.Barcodes) != 1 {
		t.Fatalf("expected barcode prefix hit, got %+v err=%v", bhits.Barcodes, err)
	}
}

func TestCreateProductWithAtomicBarcode(t *testing.T) {
	ctx := context.Background()
	store, err := db.OpenTest(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer store.Close()

	svc := catalog.NewService(store, unitgraph.New(), events.NewHub())
	fridge, err := svc.CreateLocation(ctx, catalog.LocationInput{Name: "Fridge"})
	if err != nil {
		t.Fatalf("create location: %v", err)
	}
	carton, err := svc.CreateQuantityUnit(ctx, catalog.QuantityUnitInput{Name: "Carton", NamePlural: "Cartons"})
	if err != nil {
		t.Fatalf("create unit: %v", err)
	}

	prod, err := svc.CreateProduct(ctx, catalog.ProductInput{
		Name:       "Oat Milk",
		LocationID: fridge.ID,
		QUIDStock:  carton.ID,
		Calories:   45,
		Barcode:    "0012345678905",
	})
	if err != nil {
		t.Fatalf("create product with barcode: %v", err)
	}
	pb, err := svc.FindByBarcode(ctx, "0012345678905")
	if err != nil {
		t.Fatalf("FindByBarcode failed: %v", err)
	}
	if pb.ProductID != prod.ID || pb.Barcode != "0012345678905" {
		t.Fatalf("unexpected barcode row: %+v", pb)
	}

	// Duplicate barcode must fail and roll back creating the second product.
	if _, err := svc.CreateProduct(ctx, catalog.ProductInput{
		Name:       "Duplicate Barcode Milk",
		LocationID: fridge.ID,
		QUIDStock:  carton.ID,
		Barcode:    "0012345678905",
	}); err == nil {
		t.Fatal("expected error for duplicate barcode on CreateProduct")
	}
	prods, err := svc.ListProducts(ctx, true)
	if err != nil {
		t.Fatalf("list products: %v", err)
	}
	if len(prods) != 1 {
		t.Fatalf("expected rollback leaving 1 product, got %d", len(prods))
	}
}
