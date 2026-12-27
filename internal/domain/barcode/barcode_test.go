package barcode_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DamiaPoquet/armarito/internal/db"
	"github.com/DamiaPoquet/armarito/internal/domain/barcode"
	"github.com/DamiaPoquet/armarito/internal/domain/catalog"
	"github.com/DamiaPoquet/armarito/internal/domain/events"
	"github.com/DamiaPoquet/armarito/internal/domain/unitgraph"
)

func TestGrocycodeOpenFoodFactsAndSVG(t *testing.T) {
	// 1. Grocycode parse & format
	gc, ok := barcode.ParseGrocycode("grcy:p:42:lot_abc123")
	if !ok || gc.Type != "p" || gc.ID != 42 || gc.LotUID != "lot_abc123" {
		t.Fatalf("unexpected grocycode: %+v ok=%v", gc, ok)
	}
	if gc.String() != "grcy:p:42:lot_abc123" {
		t.Fatalf("unexpected format: %s", gc.String())
	}

	// 2. Pure-Go Code128B SVG rendering
	svg, err := barcode.RenderCode128SVG("grcy:p:42", "Whole Milk")
	if err != nil {
		t.Fatalf("render svg: %v", err)
	}
	if !strings.HasPrefix(svg, "<svg ") || !strings.Contains(svg, "Whole Milk") || !strings.Contains(svg, "<rect ") {
		t.Fatalf("unexpected svg output: %s", svg[:min(len(svg), 200)])
	}

	// 3. Cached OpenFoodFacts lookup via httptest
	calls := 0
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":1,"product":{"product_name":"Organic Oat Milk","brands":"Oatly","quantity":"1 L","nutriments":{"energy-kcal_100g":46}}}`))
	}))
	defer ts.Close()

	ctx := context.Background()
	store, err := db.OpenTest(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer store.Close()

	cat := catalog.NewService(store, unitgraph.New(), events.NewHub())
	svc := barcode.NewService(store, cat, ts.URL)

	res1, err := svc.LookupExternal(ctx, "7394376616501")
	if err != nil || !res1.Found || res1.Cached || res1.Name != "Organic Oat Milk" || res1.Calories100g != 46 {
		t.Fatalf("first lookup unexpected: %+v err=%v", res1, err)
	}
	res2, err := svc.LookupExternal(ctx, "7394376616501")
	if err != nil || !res2.Found || !res2.Cached || calls != 1 {
		t.Fatalf("expected cached hit with 1 total HTTP call, got calls=%d res=%+v err=%v", calls, res2, err)
	}

	// 4. Local UPC-A (12-digit) <-> leading-zero EAN-13 (13-digit) resolution equivalence
	loc, _ := cat.CreateLocation(ctx, catalog.LocationInput{Name: "Pantry"})
	qu, _ := cat.CreateQuantityUnit(ctx, catalog.QuantityUnitInput{Name: "Piece", NamePlural: "Pieces"})
	prod, _ := cat.CreateProduct(ctx, catalog.ProductInput{Name: "Canned Beans", LocationID: loc.ID, QUIDStock: qu.ID})
	if _, err := cat.CreateBarcode(ctx, prod.ID, catalog.BarcodeInput{Barcode: "012345678905"}); err != nil {
		t.Fatalf("create barcode: %v", err)
	}
	resolved, err := svc.Resolve(ctx, "0012345678905")
	if err != nil || resolved.Kind != "product_barcode" || resolved.Product == nil || resolved.Product.ID != prod.ID {
		t.Fatalf("expected 13-digit leading-zero EAN-13 to match stored 12-digit UPC-A, got %+v err=%v", resolved, err)
	}
}

func TestOpenFoodFactsSpanishNameAndKJFallback(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(r.URL.Path, "8480000108357"):
			// Spanish product with product_name_es and energy-kj_100g only.
			_, _ = w.Write([]byte(`{"status":1,"product":{"product_name":"","product_name_es":"Leche entera Hacendado","brands":"Hacendado","quantity":"1 L","nutriments":{"energy-kj_100g":264}}}`))
		case strings.Contains(r.URL.Path, "8414807501234"):
			// Product with generic_name_es fallback only.
			_, _ = w.Write([]byte(`{"status":1,"product":{"generic_name_es":"Horchata de chufa","brands":"Consum"}}`))
		default:
			_, _ = w.Write([]byte(`{"status":0}`))
		}
	}))
	defer ts.Close()

	ctx := context.Background()
	store, err := db.OpenTest(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer store.Close()

	cat := catalog.NewService(store, unitgraph.New(), events.NewHub())
	svc := barcode.NewService(store, cat, ts.URL)

	es, err := svc.LookupExternal(ctx, "8480000108357")
	if err != nil || !es.Found {
		t.Fatalf("expected Spanish lookup hit, got %+v err=%v", es, err)
	}
	if es.Name != "Leche entera Hacendado" {
		t.Fatalf("expected product_name_es fallback, got %q", es.Name)
	}
	if es.Calories100g != 63.1 {
		t.Fatalf("expected kJ->kcal conversion 63.1, got %v", es.Calories100g)
	}

	gen, err := svc.LookupExternal(ctx, "8414807501234")
	if err != nil || !gen.Found || gen.Name != "Horchata de chufa" {
		t.Fatalf("expected generic_name_es fallback, got %+v err=%v", gen, err)
	}
}
