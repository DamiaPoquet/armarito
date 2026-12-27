package stock_test

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/DamiaPoquet/armarito/internal/domain/catalog"
	"github.com/DamiaPoquet/armarito/internal/domain/stock"
	"github.com/DamiaPoquet/armarito/internal/plaindate"
)

func TestGetAnalyticsSpendingWasteComparisonsAndExcludesUndone(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)

	today := plaindate.MustNew(2026, time.December, 27)
	setDay := func(offset int) {
		d := today.AddDays(offset)
		f.svc.SetClock(func() plaindate.PlainDate { return d })
	}

	grpProduce, err := f.cat.CreateProductGroup(ctx, catalog.ProductGroupInput{Name: "Produce"})
	if err != nil {
		t.Fatal(err)
	}
	grpDairy, err := f.cat.CreateProductGroup(ctx, catalog.ProductGroupInput{Name: "Dairy"})
	if err != nil {
		t.Fatal(err)
	}
	storeA, err := f.cat.CreateShoppingLocation(ctx, catalog.ShoppingLocationInput{Name: "Corner Market"})
	if err != nil {
		t.Fatal(err)
	}
	storeB, err := f.cat.CreateShoppingLocation(ctx, catalog.ShoppingLocationInput{Name: "Organic Co-op"})
	if err != nil {
		t.Fatal(err)
	}

	berries, err := f.cat.CreateProduct(ctx, catalog.ProductInput{
		Name: "Strawberries", LocationID: f.fridge.ID, ProductGroupID: &grpProduce.ID,
		ShoppingLocationID: &storeA.ID, QUIDStock: f.gram.ID, Calories: 0.32, DefaultBestBeforeDays: 4,
	})
	if err != nil {
		t.Fatal(err)
	}
	milk, err := f.cat.CreateProduct(ctx, catalog.ProductInput{
		Name: "Oat Milk", LocationID: f.fridge.ID, ProductGroupID: &grpDairy.ID,
		ShoppingLocationID: &storeB.ID, QUIDStock: f.piece.ID, Calories: 450, DefaultBestBeforeDays: 10,
	})
	if err != nil {
		t.Fatal(err)
	}

	ptrF := func(v float64) *float64 { return &v }

	// Prior 30-day window (day -45): spend = 10.00, waste = 2.00
	setDay(-45)
	if _, err := f.svc.Purchase(ctx, stock.PurchaseInput{
		ProductID: milk.ID, Amount: 5, Price: ptrF(2.00),
	}); err != nil {
		t.Fatal(err)
	}
	setDay(-40)
	if _, err := f.svc.Consume(ctx, stock.ConsumeInput{ProductID: milk.ID, Amount: 4}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Consume(ctx, stock.ConsumeInput{ProductID: milk.ID, Amount: 1, Spoiled: true}); err != nil {
		t.Fatal(err)
	}

	// Current 30-day window:
	// Day -10: buy 500 g berries @ 5.00 total (0.01/g), eat 300 g (3.00), spoil 200 g (2.00)
	setDay(-10)
	if _, err := f.svc.Purchase(ctx, stock.PurchaseInput{
		ProductID: berries.ID, Amount: 500, Price: ptrF(5.00), TotalPrice: true,
	}); err != nil {
		t.Fatal(err)
	}
	setDay(-8)
	if _, err := f.svc.Consume(ctx, stock.ConsumeInput{ProductID: berries.ID, Amount: 300}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Consume(ctx, stock.ConsumeInput{ProductID: berries.ID, Amount: 200, Spoiled: true}); err != nil {
		t.Fatal(err)
	}

	// Day -5: buy 4 milk @ 2.50 (10.00 -> price up +25% from 2.00!), plus 1 unpriced purchase, plus 1 undone purchase.
	setDay(-5)
	dueSoon := today.AddDays(2)
	if _, err := f.svc.Purchase(ctx, stock.PurchaseInput{
		ProductID: milk.ID, Amount: 4, BestBeforeDate: &dueSoon, Price: ptrF(2.50),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Purchase(ctx, stock.PurchaseInput{
		ProductID: milk.ID, Amount: 1, NeverExpires: true,
	}); err != nil {
		t.Fatal(err)
	}
	undoneRes, err := f.svc.Purchase(ctx, stock.PurchaseInput{
		ProductID: milk.ID, Amount: 10, Price: ptrF(9.99),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.UndoTransaction(ctx, undoneRes.TransactionID); err != nil {
		t.Fatal(err)
	}

	setDay(0)
	stats, err := f.svc.GetAnalytics(ctx, stock.AnalyticsFilter{Period: "30d", DueSoonDays: 5})
	if err != nil {
		t.Fatalf("GetAnalytics: %v", err)
	}

	if stats.Period != "30d" || stats.Days != 30 || !stats.HasPreviousPeriod || stats.Granularity != "week" {
		t.Fatalf("unexpected period metadata: %+v", stats)
	}
	// Current spend = 5.00 (berries) + 10.00 (milk) = 15.00 (undone 99.90 excluded!).
	if math.Abs(stats.Summary.TotalSpend-15.0) > 1e-4 {
		t.Fatalf("TotalSpend = %v, want 15.0", stats.Summary.TotalSpend)
	}
	if stats.Summary.PurchaseCount != 3 || stats.Summary.PricedPurchaseCount != 2 || stats.Summary.UnpricedPurchaseCount != 1 {
		t.Fatalf("purchase counts = %d/%d/%d, want 3/2/1", stats.Summary.PurchaseCount, stats.Summary.PricedPurchaseCount, stats.Summary.UnpricedPurchaseCount)
	}
	// Spend change: (15 - 10) / 10 = +50%
	if stats.Summary.SpendChangePercent == nil || math.Abs(*stats.Summary.SpendChangePercent-50.0) > 0.1 {
		t.Fatalf("SpendChangePercent = %v, want 50.0", stats.Summary.SpendChangePercent)
	}
	// Waste: 200g berries = 2.00; eaten: 300g berries = 3.00 -> waste value rate = 2/(3+2) = 40%
	if math.Abs(stats.Summary.WasteValue-2.0) > 1e-4 || math.Abs(stats.Summary.WasteValueRatePercent-40.0) > 0.1 {
		t.Fatalf("waste = %v rate=%v%%, want 2.0 / 40%%", stats.Summary.WasteValue, stats.Summary.WasteValueRatePercent)
	}
	// Waste change: (2 - 2) / 2 = 0%
	if stats.Summary.WasteChangePercent == nil || math.Abs(*stats.Summary.WasteChangePercent) > 0.1 {
		t.Fatalf("WasteChangePercent = %v, want 0.0", stats.Summary.WasteChangePercent)
	}
	// Live pantry snapshot: 4 milk @ 2.50 = 10.00 (due soon = at risk!) + 1 unpriced milk (no date).
	if math.Abs(stats.Summary.PantryValue-10.0) > 1e-4 || math.Abs(stats.Summary.AtRiskValue-10.0) > 1e-4 || stats.Summary.PantryLotCount != 2 || stats.Summary.AtRiskLotCount != 1 {
		t.Fatalf("live pantry snapshot unexpected: %+v", stats.Summary)
	}
	// Categories: Dairy 10.00, Produce 5.00 (with 2.00 waste)
	if len(stats.SpendByGroup) != 2 || stats.SpendByGroup[0].GroupName != "Dairy" || stats.SpendByGroup[1].GroupName != "Produce" || math.Abs(stats.SpendByGroup[1].WasteValue-2.0) > 1e-4 {
		t.Fatalf("SpendByGroup unexpected: %+v", stats.SpendByGroup)
	}
	// Stores: Organic Co-op 10.00, Corner Market 5.00
	if len(stats.SpendByStore) != 2 || stats.SpendByStore[0].StoreName != "Organic Co-op" || stats.SpendByStore[1].StoreName != "Corner Market" {
		t.Fatalf("SpendByStore unexpected: %+v", stats.SpendByStore)
	}
	// Price trend for Oat Milk: 2.00 (prior period) -> 2.50 (in window) = +25%
	if len(stats.PriceTrends) != 1 || stats.PriceTrends[0].ProductName != "Oat Milk" || math.Abs(stats.PriceTrends[0].ChangePercent-25.0) > 0.1 {
		t.Fatalf("PriceTrends unexpected: %+v", stats.PriceTrends)
	}
	// Top wasted: Strawberries 40% spoil rate
	if len(stats.TopWasted) != 1 || stats.TopWasted[0].ProductName != "Strawberries" || math.Abs(stats.TopWasted[0].SpoilRatePercent-40.0) > 0.1 {
		t.Fatalf("TopWasted unexpected: %+v", stats.TopWasted)
	}
	// Location stats: Fridge holds 10.00 on hand, 10.00 at risk, 2.00 waste
	if len(stats.LocationStats) != 1 || stats.LocationStats[0].LocationName != "Fridge" || math.Abs(stats.LocationStats[0].WasteValue-2.0) > 1e-4 {
		t.Fatalf("LocationStats unexpected: %+v", stats.LocationStats)
	}

	// Verify 365d uses monthly granularity and invalid ranges fail cleanly.
	yr, err := f.svc.GetAnalytics(ctx, stock.AnalyticsFilter{Period: "365d"})
	if err != nil || yr.Granularity != "month" || math.Abs(yr.Summary.TotalSpend-25.0) > 1e-4 {
		t.Fatalf("365d analytics unexpected: err=%v gran=%s spend=%v", err, yr.Granularity, yr.Summary.TotalSpend)
	}
	all, err := f.svc.GetAnalytics(ctx, stock.AnalyticsFilter{Period: "all"})
	if err != nil || all.HasPreviousPeriod || math.Abs(all.Summary.TotalSpend-25.0) > 1e-4 {
		t.Fatalf("all analytics unexpected: err=%v prev=%v spend=%v", err, all.HasPreviousPeriod, all.Summary.TotalSpend)
	}
	if _, err := f.svc.GetAnalytics(ctx, stock.AnalyticsFilter{
		From: today, To: today.AddDays(-5),
	}); err == nil {
		t.Fatal("expected error when from > to")
	}
	if _, err := f.svc.GetAnalytics(ctx, stock.AnalyticsFilter{Period: "bogus"}); err == nil {
		t.Fatal("expected error on invalid period")
	}
}

func TestGetAnalyticsEmptyDatabaseIsZeroSafe(t *testing.T) {
	f := newFixture(t)
	stats, err := f.svc.GetAnalytics(context.Background(), stock.AnalyticsFilter{Period: "all"})
	if err != nil {
		t.Fatalf("empty GetAnalytics: %v", err)
	}
	if stats.Summary.TotalSpend != 0 || stats.Summary.WasteValue != 0 || stats.Summary.PantryValue != 0 {
		t.Fatalf("expected zero summary on empty db, got %+v", stats.Summary)
	}
	if len(stats.Freshness) != 4 || stats.Freshness[0].Status != "fresh" {
		t.Fatalf("expected 4 canonical freshness buckets, got %+v", stats.Freshness)
	}
}
