package stock_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/DamiaPoquet/armarito/internal/domain"
	"github.com/DamiaPoquet/armarito/internal/domain/catalog"
	"github.com/DamiaPoquet/armarito/internal/domain/stock"
)

func TestOverviewActualLocationsMovedSplitAndFiltered(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	product, err := f.cat.CreateProduct(ctx, catalog.ProductInput{
		Name: "Tomatoes", LocationID: f.pantry.ID, QUIDStock: f.piece.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Purchase(ctx, stock.PurchaseInput{ProductID: product.ID, Amount: 4}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Transfer(ctx, stock.TransferInput{
		ProductID: product.ID, Amount: 1, LocationFromID: f.pantry.ID, LocationToID: f.fridge.ID,
	}); err != nil {
		t.Fatal(err)
	}

	items, err := f.svc.GetOverview(ctx, stock.OverviewFilter{IncludeOutOfStock: true})
	if err != nil {
		t.Fatal(err)
	}
	item := findOverviewItem(t, items, product.ID)
	if want := []string{"Fridge", "Pantry"}; !reflect.DeepEqual(item.ActualLocations, want) {
		t.Fatalf("actual locations = %v, want %v", item.ActualLocations, want)
	}
	if item.LocationName != "Pantry" {
		t.Fatalf("default location name changed: got %q, want Pantry", item.LocationName)
	}

	fridgeID := f.fridge.ID
	items, err = f.svc.GetOverview(ctx, stock.OverviewFilter{LocationID: &fridgeID, IncludeOutOfStock: true})
	if err != nil {
		t.Fatal(err)
	}
	item = findOverviewItem(t, items, product.ID)
	if want := []string{"Fridge"}; !reflect.DeepEqual(item.ActualLocations, want) {
		t.Fatalf("filtered actual locations = %v, want %v", item.ActualLocations, want)
	}
}

func TestOverviewActualLocationsIncludesChildStockAndOmitsNoStock(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	parent, err := f.cat.CreateProduct(ctx, catalog.ProductInput{
		Name: "Flour", LocationID: f.pantry.ID, QUIDStock: f.gram.ID, NoOwnStock: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	child, err := f.cat.CreateProduct(ctx, catalog.ProductInput{
		Name: "Whole Wheat Flour", ParentProductID: &parent.ID, LocationID: f.pantry.ID, QUIDStock: f.gram.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Purchase(ctx, stock.PurchaseInput{
		ProductID: child.ID, Amount: 500, LocationID: &f.fridge.ID,
	}); err != nil {
		t.Fatal(err)
	}
	noStock, err := f.cat.CreateProduct(ctx, catalog.ProductInput{
		Name: "No stock", LocationID: f.freezer.ID, QUIDStock: f.piece.ID,
	})
	if err != nil {
		t.Fatal(err)
	}

	items, err := f.svc.GetOverview(ctx, stock.OverviewFilter{IncludeOutOfStock: true})
	if err != nil {
		t.Fatal(err)
	}
	parentItem := findOverviewItem(t, items, parent.ID)
	if want := []string{"Fridge"}; !reflect.DeepEqual(parentItem.ActualLocations, want) {
		t.Fatalf("parent actual locations = %v, want child location %v", parentItem.ActualLocations, want)
	}
	if got := findOverviewItem(t, items, noStock.ID).ActualLocations; len(got) != 0 {
		t.Fatalf("no-stock product actual locations = %v, want none", got)
	}
}

func findOverviewItem(t *testing.T, items []domain.StockOverviewItem, id int64) domain.StockOverviewItem {
	t.Helper()
	for _, item := range items {
		if item.ProductID == id {
			return item
		}
	}
	t.Fatalf("overview item %d not found", id)
	return domain.StockOverviewItem{}
}
