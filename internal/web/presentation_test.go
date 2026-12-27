package web

import (
	"testing"
	"time"

	"github.com/DamiaPoquet/armarito/internal/domain"
	"github.com/DamiaPoquet/armarito/internal/i18n"
	"github.com/DamiaPoquet/armarito/internal/money"
	"github.com/DamiaPoquet/armarito/internal/plaindate"
)

func TestPantryCounts(t *testing.T) {
	items := []domain.StockOverviewItem{
		{AmountAggregated: 0.25, Freshness: domain.FreshnessDueSoon, IsBelowMinStock: true},
		{AmountAggregated: 2, Freshness: domain.FreshnessOverdue},
		{AmountAggregated: 3, Freshness: domain.FreshnessExpired},
		{AmountAggregated: 1, Freshness: domain.FreshnessNone},
		{IsBelowMinStock: true},
	}
	want := summaryCounts{Stocked: 4, Low: 2, Soon: 1, Past: 2}
	if got := summarize(items); got != want {
		t.Errorf("summary = %+v, want %+v", got, want)
	}
	if got := summarize(nil); got != (summaryCounts{}) {
		t.Errorf("empty pantry summary = %+v", got)
	}
}

func TestShortDate(t *testing.T) {
	date := plaindate.MustNew(2028, time.February, 29)
	for lang, want := range map[string]string{i18n.EN: "Feb 29, 2028", i18n.ES: "29 feb 2028"} {
		if got := shortDate(lang, date); got != want {
			t.Errorf("shortDate(%s, %v) = %q, want %q", lang, date, got, want)
		}
		if got := shortDate(lang, plaindate.PlainDate{}); got != "—" {
			t.Errorf("empty date = %q", got)
		}
	}
}

func TestFoodArtworkMatchesWholeWords(t *testing.T) {
	for name, want := range map[string]string{
		"Free-range EGGS (6)": "eggs",
		"Brócoli congelado":   "broccoli",
		"Leche entera":        "milk",
		"Eggplant":            "bag",
		"":                    "bag",
	} {
		if got := foodArt(name); got != want {
			t.Errorf("foodArt(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestMoneyAndUnitCostFormatting(t *testing.T) {
	if got := fmtMoney(i18n.EN, "EUR", money.FromFloat(2.67)); got != "€2.67" {
		t.Errorf("fmtMoney EN EUR = %q, want €2.67", got)
	}
	if got := fmtMoney(i18n.ES, "EUR", money.FromFloat(2.67)); got != "2,67\u00a0€" {
		t.Errorf("fmtMoney ES EUR = %q, want 2,67 €", got)
	}
	perGram := money.FromFloat(0.0145)
	cost := fmtUnitCost(i18n.EN, "EUR", &perGram, 1, domain.QuantityUnit{Name: "g", NamePlural: "g"})
	if cost.Price != "€1.45" || cost.Per != "100\u00a0g" {
		t.Errorf("fmtUnitCost small g = %+v, want €1.45 / 100 g", cost)
	}
}

func TestRecipeStepsAndCalendarGrouping(t *testing.T) {
	steps := recipeSteps("1. Boil water.\n2) Add pasta.\n\n3. Toss with sauce.")
	if len(steps) != 3 || steps[0] != "Boil water." || steps[1] != "Add pasta." || steps[2] != "Toss with sauce." {
		t.Fatalf("unexpected recipeSteps: %#v", steps)
	}
	today := plaindate.MustNew(2026, time.December, 26)
	evs := []domain.CalendarEvent{
		{Date: today.AddDays(-1), Category: "stock_due", Title: "Best before: Yogurt (400 g)"},
		{Date: today, Category: "meal_plan", Title: "Dinner: Pasta"},
		{Date: today.AddDays(1), Category: "stock_expiration", Title: "Expires: Eggs (4 pieces)"},
	}
	groups, food, meal := groupCalendarEvents(i18n.ES, evs, today)
	if len(groups) != 3 || food != 2 || meal != 1 {
		t.Fatalf("groupCalendarEvents = (%d groups, food=%d, meal=%d)", len(groups), food, meal)
	}
	if !groups[0].IsPast || !groups[1].IsToday {
		t.Fatalf("expected past and today flags on groups: %+v", groups)
	}
	if got := eventTitle(i18n.ES, evs[2]); got != "Eggs (4 uds.)" {
		t.Errorf("eventTitle ES = %q, want Eggs (4 uds.)", got)
	}
}

func TestRecipeCardListsIngredientsAndSeparatesWarnings(t *testing.T) {
	card := makeRecipeCard(domain.RecipeFulfillment{
		Ingredients: []domain.RecipeIngredientFulfillment{
			{ProductID: 2, ProductName: "Milk", Freshness: domain.FreshnessDueSoon},
			{ProductID: 12, ProductName: "Cream", Freshness: domain.FreshnessExpired},
			{ProductID: 20, ProductName: "Oats", Freshness: domain.FreshnessOverdue},
			{ProductID: 91, ProductName: "Honey", Freshness: domain.FreshnessNone},
		},
	})
	if card.Keys != "2 12 20 91" || card.Search != "Milk Cream Oats Honey" {
		t.Errorf("unexpected ingredient search data %q %q", card.Keys, card.Search)
	}
	if card.Soon != "Milk" || card.Past != "Cream, Oats" {
		t.Errorf("unexpected recipe warnings for soon %q and past %q", card.Soon, card.Past)
	}
}

func TestMealShoppingNeedsExcludeItemsAlreadyListed(t *testing.T) {
	shortages := []domain.RecipeIngredientFulfillment{
		{ProductID: 1, MissingAmount: 0.3, AmountOnShoppingList: 0.2},
		{ProductID: 2, MissingAmount: 2, AmountOnShoppingList: 2},
		{ProductID: 3, MissingAmount: 1, AmountOnShoppingList: 4},
	}
	got := shoppingNeeds(shortages)
	if len(got) != 1 || got[0].ProductID != 1 || got[0].MissingAmount != 0.1 || shortages[0].MissingAmount != 0.3 {
		t.Errorf("net shopping needs = %+v, original = %+v", got, shortages)
	}
}

func TestDetailListsDistinctCurrentLocations(t *testing.T) {
	product := domain.ProductDetails{DefaultLocation: domain.Location{Name: "Pantry"}}
	if got := lotLocations(product); got != "Pantry" {
		t.Errorf("location without stock = %q", got)
	}
	product.Lots = []domain.StockLot{
		{LocationName: "Fridge", Amount: 1}, {LocationName: "Freezer", Amount: 0.5},
		{LocationName: "Fridge", Amount: 2}, {LocationName: "Pantry", Amount: 0},
	}
	if got := lotLocations(product); got != "Freezer, Fridge" {
		t.Errorf("location with multiple batches = %q", got)
	}
}

func TestPantryShortcutRequiresAValidAmountAndCurrentDate(t *testing.T) {
	item := domain.StockOverviewItem{AmountAggregated: 300, Product: domain.Product{QuickConsumeAmount: 1}}
	gram := domain.QuantityUnit{Name: "g"}
	if got := useFor(item, 1, gram); !got.Ask || got.Amount != 0 {
		t.Errorf("default gram should prompt for an amount, got %+v", got)
	}
	item.Product.QuickConsumeAmount = 100
	if got := useFor(item, 2, gram); got.Amount != 100 || got.Available != 150 {
		t.Errorf("expected a 100 g action and 150 g available, got %+v", got)
	}
	for _, freshness := range []domain.FreshnessStatus{domain.FreshnessExpired, domain.FreshnessOverdue} {
		item.Freshness = freshness
		if got := useFor(item, 1, gram); got.Amount != 0 || got.Available != 300 {
			t.Errorf("shortcut should be disabled for %s, got %+v", freshness, got)
		}
	}
}

func TestAnalyticsFormattingAndChartView(t *testing.T) {
	if got := fmtSignedPercent(i18n.EN, 12.4); got != "+12.4%" {
		t.Errorf("fmtSignedPercent EN + = %q", got)
	}
	if got := fmtSignedPercent(i18n.ES, -8.5); got != "−8,5\u00a0%" {
		t.Errorf("fmtSignedPercent ES - = %q", got)
	}
	if got := fmtWholeInt(i18n.ES, 12450); got != "12.450" {
		t.Errorf("fmtWholeInt ES = %q", got)
	}
	if got := niceAxisCeiling(37.2); got != 40 {
		t.Errorf("niceAxisCeiling(37.2) = %v, want 40", got)
	}
	if got := niceAxisCeiling(46.37); got != 60 {
		t.Errorf("niceAxisCeiling(46.37) = %v, want 60", got)
	}
	d1 := plaindate.MustNew(2026, time.December, 1)
	d2 := plaindate.MustNew(2026, time.December, 7)
	view := buildAnalyticsPageView(i18n.EN, "EUR", domain.KitchenAnalytics{
		Period:      "30d",
		From:        d1,
		To:          d2,
		Granularity: "week",
		Summary:     domain.AnalyticsSummary{PantryLotCount: 4},
		Timeline: []domain.AnalyticsTimeBucket{
			{Key: "2026-12-01", StartDate: d1, EndDate: d2, SpendMicros: money.FromFloat(24.5), WasteValueMicros: money.FromFloat(3.2), PurchaseCount: 2},
		},
		Freshness: []domain.AnalyticsFreshnessBucket{
			{Status: "fresh", LotCount: 3, LotSharePct: 75, ValueMicros: money.FromFloat(18)},
			{Status: "due_soon", LotCount: 1, LotSharePct: 25, ValueMicros: money.FromFloat(4)},
			{Status: "past_date"},
			{Status: "no_date"},
		},
	})
	if !view.Chart.HasData || len(view.Chart.Ticks) != 5 || len(view.Chart.Groups) != 1 {
		t.Fatalf("unexpected chart view: %+v", view.Chart)
	}
	if !view.Freshness.HasLots || view.Freshness.RingStyle == "" {
		t.Fatalf("expected non-empty freshness ring style: %+v", view.Freshness)
	}
}
