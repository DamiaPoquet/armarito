package demo

import (
	"context"

	"github.com/DamiaPoquet/armarito/internal/app"
	"github.com/DamiaPoquet/armarito/internal/domain"
	"github.com/DamiaPoquet/armarito/internal/domain/auth"
	"github.com/DamiaPoquet/armarito/internal/domain/catalog"
	"github.com/DamiaPoquet/armarito/internal/domain/mealplan"
	"github.com/DamiaPoquet/armarito/internal/domain/recipes"
	"github.com/DamiaPoquet/armarito/internal/domain/shopping"
	"github.com/DamiaPoquet/armarito/internal/domain/stock"
	"github.com/DamiaPoquet/armarito/internal/plaindate"
)

// SeedResult reports credentials created when populating demo data.
type SeedResult struct {
	Seeded   bool
	Username string
	Password string
	APIKey   string
}

// SeedIfEmpty adds sample groceries, recipes, and meal plans when starting with an empty database.
func SeedIfEmpty(ctx context.Context, a *app.App) (SeedResult, error) {
	prods, err := a.Catalog.ListProducts(ctx, true)
	if err != nil || len(prods) > 0 {
		return SeedResult{Seeded: false}, err
	}

	res := SeedResult{Seeded: true, Username: "admin", Password: "armarito-demo"}
	if created, err := a.Auth.EnsureBootstrapAdmin(ctx, res.Username, res.Password); err == nil && created {
		if u, err := a.Auth.GetUserByUsername(ctx, res.Username); err == nil {
			if k, err := a.Auth.CreateAPIKey(ctx, auth.CreateAPIKeyInput{
				UserID: u.ID,
				Name:   "Demo Assistant & App Key",
				Scopes: []string{"api", "mcp", "ical"},
			}); err == nil {
				res.APIKey = k.Secret
			}
		}
	}

	// Locations
	pantry, _ := a.Catalog.CreateLocation(ctx, catalog.LocationInput{Name: "Pantry", Description: "Dry shelves & jars"})
	fridge, _ := a.Catalog.CreateLocation(ctx, catalog.LocationInput{Name: "Fridge", Description: "Main refrigerator (4 °C)"})
	freezer, _ := a.Catalog.CreateLocation(ctx, catalog.LocationInput{Name: "Chest Freezer", Description: "Deep freeze (-18 °C)", IsFreezer: true})

	// Product Groups
	grpProduce, _ := a.Catalog.CreateProductGroup(ctx, catalog.ProductGroupInput{Name: "Produce", SortOrder: 10})
	grpDairy, _ := a.Catalog.CreateProductGroup(ctx, catalog.ProductGroupInput{Name: "Dairy & Eggs", SortOrder: 20})
	grpGrains, _ := a.Catalog.CreateProductGroup(ctx, catalog.ProductGroupInput{Name: "Grains & Pasta", SortOrder: 30})
	grpPantry, _ := a.Catalog.CreateProductGroup(ctx, catalog.ProductGroupInput{Name: "Sauces & Canned", SortOrder: 40})
	grpProtein, _ := a.Catalog.CreateProductGroup(ctx, catalog.ProductGroupInput{Name: "Proteins", SortOrder: 50})
	grpPrepared, _ := a.Catalog.CreateProductGroup(ctx, catalog.ProductGroupInput{Name: "Cooked Meals", SortOrder: 60})

	// Stores
	storeMarket, _ := a.Catalog.CreateShoppingLocation(ctx, catalog.ShoppingLocationInput{Name: "Local Market"})
	storeCoop, _ := a.Catalog.CreateShoppingLocation(ctx, catalog.ShoppingLocationInput{Name: "Neighborhood Co-op"})

	// Units & Global Conversions
	quG, _ := a.Catalog.CreateQuantityUnit(ctx, catalog.QuantityUnitInput{Name: "g", NamePlural: "g", Description: "Grams"})
	quKg, _ := a.Catalog.CreateQuantityUnit(ctx, catalog.QuantityUnitInput{Name: "kg", NamePlural: "kg", Description: "Kilograms"})
	quML, _ := a.Catalog.CreateQuantityUnit(ctx, catalog.QuantityUnitInput{Name: "mL", NamePlural: "mL", Description: "Milliliters"})
	quL, _ := a.Catalog.CreateQuantityUnit(ctx, catalog.QuantityUnitInput{Name: "L", NamePlural: "L", Description: "Liters"})
	quPiece, _ := a.Catalog.CreateQuantityUnit(ctx, catalog.QuantityUnitInput{Name: "piece", NamePlural: "pieces"})
	quPack, _ := a.Catalog.CreateQuantityUnit(ctx, catalog.QuantityUnitInput{Name: "pack", NamePlural: "packs"})
	quPortion, _ := a.Catalog.CreateQuantityUnit(ctx, catalog.QuantityUnitInput{Name: "portion", NamePlural: "portions"})

	_, _ = a.Catalog.CreateUnitConversion(ctx, catalog.UnitConversionInput{FromQUID: quKg.ID, ToQUID: quG.ID, Factor: 1000})
	_, _ = a.Catalog.CreateUnitConversion(ctx, catalog.UnitConversionInput{FromQUID: quL.ID, ToQUID: quML.ID, Factor: 1000})

	// Sample products covering fridge, pantry, freezer, and jar-weight items
	milk, _ := a.Catalog.CreateProduct(ctx, catalog.ProductInput{
		Name: "Whole Milk", LocationID: fridge.ID, ProductGroupID: &grpDairy.ID, ShoppingLocationID: &storeCoop.ID,
		QUIDStock: quML.ID, QUIDPurchase: quL.ID, QUIDConsume: quML.ID, QUIDPrice: quL.ID,
		MinStockAmount: 1000, DueType: domain.DueTypeExpiration, DefaultBestBeforeDays: 7, DefaultBestBeforeDaysAfterOpen: 3,
		ShouldNotBeFrozen: true, Calories: 0.62, QuickConsumeAmount: 250,
	})
	eggs, _ := a.Catalog.CreateProduct(ctx, catalog.ProductInput{
		Name: "Free-Range Eggs", LocationID: fridge.ID, ProductGroupID: &grpDairy.ID, ShoppingLocationID: &storeMarket.ID,
		QUIDStock: quPiece.ID, QUIDPurchase: quPack.ID, QUIDConsume: quPiece.ID, QUIDPrice: quPack.ID,
		MinStockAmount: 6, DueType: domain.DueTypeBestBefore, DefaultBestBeforeDays: 21, Calories: 72, QuickConsumeAmount: 2,
	})
	_, _ = a.Catalog.CreateUnitConversion(ctx, catalog.UnitConversionInput{FromQUID: quPack.ID, ToQUID: quPiece.ID, Factor: 12, ProductID: &eggs.ID})

	spinach, _ := a.Catalog.CreateProduct(ctx, catalog.ProductInput{
		Name: "Baby Spinach", LocationID: fridge.ID, ProductGroupID: &grpProduce.ID, ShoppingLocationID: &storeMarket.ID,
		QUIDStock: quG.ID, QUIDPurchase: quG.ID, MinStockAmount: 150, DueType: domain.DueTypeExpiration,
		DefaultBestBeforeDays: 5, DefaultBestBeforeDaysAfterFreezing: 90, Calories: 0.23, QuickConsumeAmount: 75,
	})
	yogurt, _ := a.Catalog.CreateProduct(ctx, catalog.ProductInput{
		Name: "Greek Yogurt", LocationID: fridge.ID, ProductGroupID: &grpDairy.ID,
		QUIDStock: quG.ID, QUIDPurchase: quG.ID, MinStockAmount: 250, DueType: domain.DueTypeBestBefore,
		DefaultBestBeforeDays: 14, Calories: 0.97, QuickConsumeAmount: 150,
	})
	pasta, _ := a.Catalog.CreateProduct(ctx, catalog.ProductInput{
		Name: "Bronze-Die Spaghetti", LocationID: pantry.ID, ProductGroupID: &grpGrains.ID, ShoppingLocationID: &storeCoop.ID,
		QUIDStock: quG.ID, QUIDPurchase: quPack.ID, MinStockAmount: 500, DueType: domain.DueTypeBestBefore,
		DefaultBestBeforeDays: 365, Calories: 3.55, QuickConsumeAmount: 100,
	})
	_, _ = a.Catalog.CreateUnitConversion(ctx, catalog.UnitConversionInput{FromQUID: quPack.ID, ToQUID: quG.ID, Factor: 500, ProductID: &pasta.ID})

	tomatoes, _ := a.Catalog.CreateProduct(ctx, catalog.ProductInput{
		Name: "San Marzano Tomatoes", LocationID: pantry.ID, DefaultConsumeLocationID: &fridge.ID, MoveOnOpen: true,
		ProductGroupID: &grpPantry.ID, QUIDStock: quG.ID, QUIDPurchase: quPack.ID, MinStockAmount: 400,
		DefaultBestBeforeDays: 540, DefaultBestBeforeDaysAfterOpen: 4, Calories: 0.28, QuickConsumeAmount: 400,
	})
	_, _ = a.Catalog.CreateUnitConversion(ctx, catalog.UnitConversionInput{FromQUID: quPack.ID, ToQUID: quG.ID, Factor: 400, ProductID: &tomatoes.ID})

	oats, _ := a.Catalog.CreateProduct(ctx, catalog.ProductInput{
		Name: "Rolled Oats (Glass Jar)", Description: "Empty glass jar weighs 320 g.",
		LocationID: pantry.ID, ProductGroupID: &grpGrains.ID, QUIDStock: quG.ID, QUIDPurchase: quG.ID,
		MinStockAmount: 300, DefaultBestBeforeDays: 240, EnableTareWeight: true, TareWeight: 320, Calories: 3.89, QuickConsumeAmount: 60,
	})
	oliveOil, _ := a.Catalog.CreateProduct(ctx, catalog.ProductInput{
		Name: "Extra Virgin Olive Oil", LocationID: pantry.ID, ProductGroupID: &grpPantry.ID,
		QUIDStock: quML.ID, QUIDPurchase: quL.ID, MinStockAmount: 250, DefaultBestBeforeDays: 365, Calories: 8.84, QuickConsumeAmount: 15,
	})
	garlic, _ := a.Catalog.CreateProduct(ctx, catalog.ProductInput{
		Name: "Garlic", LocationID: pantry.ID, ProductGroupID: &grpProduce.ID,
		QUIDStock: quPiece.ID, MinStockAmount: 2, DefaultBestBeforeDays: 30, Calories: 45, QuickConsumeAmount: 1,
	})
	chicken, _ := a.Catalog.CreateProduct(ctx, catalog.ProductInput{
		Name: "Chicken Thighs", LocationID: freezer.ID, ProductGroupID: &grpProtein.ID,
		QUIDStock: quG.ID, QUIDPurchase: quKg.ID, MinStockAmount: 500, DueType: domain.DueTypeExpiration,
		DefaultBestBeforeDays: 3, DefaultBestBeforeDaysAfterFreezing: 120, DefaultBestBeforeDaysAfterThawing: 2, Calories: 1.77,
	})
	batchMarinara, _ := a.Catalog.CreateProduct(ctx, catalog.ProductInput{
		Name: "Homemade Marinara (Batch)", LocationID: fridge.ID, ProductGroupID: &grpPrepared.ID,
		QUIDStock: quPortion.ID, DefaultBestBeforeDays: 5, DefaultBestBeforeDaysAfterFreezing: 90, Calories: 110,
	})

	// Barcodes
	_, _ = a.Catalog.CreateBarcode(ctx, milk.ID, catalog.BarcodeInput{Barcode: "8410128000101", QUID: &quL.ID})
	_, _ = a.Catalog.CreateBarcode(ctx, pasta.ID, catalog.BarcodeInput{Barcode: "8001250120120", QUID: &quPack.ID})
	_, _ = a.Catalog.CreateBarcode(ctx, tomatoes.ID, catalog.BarcodeInput{Barcode: "8001420001012", QUID: &quPack.ID})

	// Recipes (including nested recipe + cook-to-stock)
	recMarinara, _ := a.Recipes.Create(ctx, recipes.RecipeInput{
		Name: "Quick Garlic Marinara", Description: "1. Gently sauté sliced garlic in olive oil for 2 minutes.\n2. Crush San Marzano tomatoes and simmer 20 minutes.\n3. Season to taste.",
		BaseServings: 4, DesiredServings: 4, ProducesProductID: &batchMarinara.ID, ProducesProductQty: 4,
	})
	_, _ = a.Recipes.AddIngredient(ctx, recMarinara.ID, recipes.IngredientInput{ProductID: tomatoes.ID, Amount: 800, QUID: quG.ID})
	_, _ = a.Recipes.AddIngredient(ctx, recMarinara.ID, recipes.IngredientInput{ProductID: oliveOil.ID, Amount: 30, QUID: quML.ID})
	_, _ = a.Recipes.AddIngredient(ctx, recMarinara.ID, recipes.IngredientInput{ProductID: garlic.ID, Amount: 1, QUID: quPiece.ID})

	recPasta, _ := a.Recipes.Create(ctx, recipes.RecipeInput{
		Name: "Spinach Marinara Spaghetti", Description: "1. Boil spaghetti in salted water until al dente.\n2. Fold baby spinach into warm Quick Garlic Marinara until wilted.\n3. Toss pasta with sauce and serve immediately.",
		BaseServings: 2, DesiredServings: 2,
	})
	_, _ = a.Recipes.AddIngredient(ctx, recPasta.ID, recipes.IngredientInput{ProductID: pasta.ID, Amount: 250, QUID: quG.ID})
	_, _ = a.Recipes.AddIngredient(ctx, recPasta.ID, recipes.IngredientInput{ProductID: spinach.ID, Amount: 120, QUID: quG.ID})
	_, _ = a.Recipes.AddNesting(ctx, recPasta.ID, recMarinara.ID, 2)

	recOats, _ := a.Recipes.Create(ctx, recipes.RecipeInput{
		Name: "Creamy Morning Oats", Description: "1. Simmer rolled oats with milk for 6 minutes.\n2. Top with Greek yogurt.",
		BaseServings: 1, DesiredServings: 2,
	})
	_, _ = a.Recipes.AddIngredient(ctx, recOats.ID, recipes.IngredientInput{ProductID: oats.ID, Amount: 60, QUID: quG.ID})
	_, _ = a.Recipes.AddIngredient(ctx, recOats.ID, recipes.IngredientInput{ProductID: milk.ID, Amount: 200, QUID: quML.ID})
	_, _ = a.Recipes.AddIngredient(ctx, recOats.ID, recipes.IngredientInput{ProductID: yogurt.ID, Amount: 80, QUID: quG.ID})

	recShakshuka, _ := a.Recipes.Create(ctx, recipes.RecipeInput{
		Name: "Skillet Spinach Shakshuka", Description: "1. Simmer tomatoes, garlic, and wilted spinach in a cast-iron skillet.\n2. Crack 4 eggs into wells, cover 6 minutes until whites set.",
		BaseServings: 2, DesiredServings: 2,
	})
	_, _ = a.Recipes.AddIngredient(ctx, recShakshuka.ID, recipes.IngredientInput{ProductID: tomatoes.ID, Amount: 400, QUID: quG.ID})
	_, _ = a.Recipes.AddIngredient(ctx, recShakshuka.ID, recipes.IngredientInput{ProductID: spinach.ID, Amount: 100, QUID: quG.ID})
	_, _ = a.Recipes.AddIngredient(ctx, recShakshuka.ID, recipes.IngredientInput{ProductID: eggs.ID, Amount: 4, QUID: quPiece.ID})

	// Historical pantry activity (fully consumed before today so live on-hand lots stay exact)
	today := plaindate.Today()
	setDay := func(offsetDays int) {
		d := today.AddDays(offsetDays)
		a.Stock.SetClock(func() plaindate.PlainDate { return d })
	}
	fPtr := func(v float64) *float64 { return &v }
	defer a.Stock.SetClock(plaindate.Today)

	// Prior-month activity (55..32 days ago) for trend & period comparisons
	setDay(-55)
	_, _ = a.Stock.Purchase(ctx, stock.PurchaseInput{ProductID: milk.ID, Amount: 2, ShoppingLocationID: &storeCoop.ID, Price: fPtr(1.70)})
	_, _ = a.Stock.Purchase(ctx, stock.PurchaseInput{ProductID: eggs.ID, Amount: 1, ShoppingLocationID: &storeMarket.ID, Price: fPtr(4.50)})
	_, _ = a.Stock.Purchase(ctx, stock.PurchaseInput{ProductID: spinach.ID, Amount: 250, ShoppingLocationID: &storeMarket.ID, Price: fPtr(2.65), TotalPrice: true})
	_, _ = a.Stock.Purchase(ctx, stock.PurchaseInput{ProductID: oliveOil.ID, Amount: 1, ShoppingLocationID: &storeCoop.ID, Price: fPtr(10.40)})
	_, _ = a.Stock.Purchase(ctx, stock.PurchaseInput{ProductID: chicken.ID, Amount: 1.2, LocationID: &freezer.ID, ShoppingLocationID: &storeMarket.ID, Price: fPtr(8.90)})
	setDay(-50)
	_, _ = a.Stock.Consume(ctx, stock.ConsumeInput{ProductID: spinach.ID, Amount: 180, ExactAmount: true})
	_, _ = a.Stock.Consume(ctx, stock.ConsumeInput{ProductID: spinach.ID, Amount: 70, Spoiled: true, ExactAmount: true})
	setDay(-49)
	_, _ = a.Stock.Consume(ctx, stock.ConsumeInput{ProductID: milk.ID, Amount: 2000, ExactAmount: true})
	setDay(-45)
	_, _ = a.Stock.Consume(ctx, stock.ConsumeInput{ProductID: eggs.ID, Amount: 12, ExactAmount: true})
	setDay(-42)
	_, _ = a.Stock.Consume(ctx, stock.ConsumeInput{ProductID: chicken.ID, Amount: 1200, ExactAmount: true})
	setDay(-32)
	_, _ = a.Stock.Consume(ctx, stock.ConsumeInput{ProductID: oliveOil.ID, Amount: 1000, ExactAmount: true})

	// Recent 30-day activity (24..4 days ago) including cooked recipes and minor spoilage
	setDay(-24)
	_, _ = a.Stock.Purchase(ctx, stock.PurchaseInput{ProductID: pasta.ID, Amount: 1, ShoppingLocationID: &storeCoop.ID, Price: fPtr(2.10)})
	_, _ = a.Stock.Purchase(ctx, stock.PurchaseInput{ProductID: tomatoes.ID, Amount: 2, ShoppingLocationID: &storeCoop.ID, Price: fPtr(2.45)})
	_, _ = a.Stock.Purchase(ctx, stock.PurchaseInput{ProductID: oliveOil.ID, Amount: 0.03, ShoppingLocationID: &storeCoop.ID, Price: fPtr(11.20)})
	_, _ = a.Stock.Purchase(ctx, stock.PurchaseInput{ProductID: garlic.ID, Amount: 1, ShoppingLocationID: &storeMarket.ID, Price: fPtr(0.65)})
	_, _ = a.Stock.Purchase(ctx, stock.PurchaseInput{ProductID: spinach.ID, Amount: 300, ShoppingLocationID: &storeMarket.ID, Price: fPtr(2.80), TotalPrice: true})
	_, _ = a.Stock.Purchase(ctx, stock.PurchaseInput{ProductID: milk.ID, Amount: 2, ShoppingLocationID: &storeCoop.ID, Price: fPtr(1.80)})
	_, _ = a.Stock.Purchase(ctx, stock.PurchaseInput{ProductID: yogurt.ID, Amount: 500, ShoppingLocationID: &storeMarket.ID, Price: fPtr(3.20), TotalPrice: true})
	_, _ = a.Stock.Purchase(ctx, stock.PurchaseInput{ProductID: oats.ID, Amount: 500, ExactAmount: true, ShoppingLocationID: &storeCoop.ID, Price: fPtr(3.00), TotalPrice: true})
	setDay(-22)
	_, _ = a.Recipes.Cook(ctx, recPasta.ID, fPtr(2), nil)
	setDay(-19)
	_, _ = a.Recipes.Cook(ctx, recPasta.ID, fPtr(2), nil)
	setDay(-18)
	_, _ = a.Stock.Consume(ctx, stock.ConsumeInput{ProductID: spinach.ID, Amount: 60, Spoiled: true, ExactAmount: true})
	setDay(-16)
	_, _ = a.Recipes.Cook(ctx, recOats.ID, fPtr(2), nil)
	setDay(-17)
	_, _ = a.Stock.Purchase(ctx, stock.PurchaseInput{ProductID: chicken.ID, Amount: 1.0, LocationID: &freezer.ID, ShoppingLocationID: &storeMarket.ID, Price: fPtr(9.20)})
	_, _ = a.Stock.Purchase(ctx, stock.PurchaseInput{ProductID: eggs.ID, Amount: 1, ShoppingLocationID: &storeMarket.ID, Price: fPtr(4.65)})
	setDay(-14)
	_, _ = a.Stock.Consume(ctx, stock.ConsumeInput{ProductID: oats.ID, Amount: 380, ExactAmount: true})
	_, _ = a.Stock.Consume(ctx, stock.ConsumeInput{ProductID: milk.ID, Amount: 1600, ExactAmount: true})
	_, _ = a.Stock.Consume(ctx, stock.ConsumeInput{ProductID: yogurt.ID, Amount: 240, ExactAmount: true})
	_, _ = a.Stock.Consume(ctx, stock.ConsumeInput{ProductID: yogurt.ID, Amount: 100, Spoiled: true, ExactAmount: true})

	setDay(-10)
	_, _ = a.Stock.Purchase(ctx, stock.PurchaseInput{ProductID: milk.ID, Amount: 1, ShoppingLocationID: &storeCoop.ID, Price: fPtr(1.85)})
	setDay(-8)
	_, _ = a.Stock.Consume(ctx, stock.ConsumeInput{ProductID: chicken.ID, Amount: 1000, ExactAmount: true})
	setDay(-6)
	_, _ = a.Stock.Consume(ctx, stock.ConsumeInput{ProductID: eggs.ID, Amount: 12, ExactAmount: true})
	setDay(-4)
	_, _ = a.Stock.Consume(ctx, stock.ConsumeInput{ProductID: milk.ID, Amount: 800, ExactAmount: true})
	_, _ = a.Stock.Consume(ctx, stock.ConsumeInput{ProductID: milk.ID, Amount: 200, Spoiled: true, ExactAmount: true})

	// Restore real-time clock for today's live stock lots.
	a.Stock.SetClock(plaindate.Today)

	// Stock Lots with varied freshness (Fresh, Due Soon, Overdue, Low Stock)
	pMilk := 1.85
	due2 := today.AddDays(2)
	_, _ = a.Stock.Purchase(ctx, stock.PurchaseInput{ProductID: milk.ID, Amount: 1, BestBeforeDate: &due2, Price: &pMilk})

	pEggs := 1.60
	due14 := today.AddDays(14)
	_, _ = a.Stock.Purchase(ctx, stock.PurchaseInput{ProductID: eggs.ID, Amount: 4, QUID: &quPiece.ID, BestBeforeDate: &due14, Price: &pEggs, TotalPrice: true}) // Below min stock 6!

	pSpinach := 2.90
	due1 := today.AddDays(1)
	_, _ = a.Stock.Purchase(ctx, stock.PurchaseInput{ProductID: spinach.ID, Amount: 200, BestBeforeDate: &due1, Price: &pSpinach, TotalPrice: true})

	pYogurt := 3.40
	overdue1 := today.AddDays(-1)
	_, _ = a.Stock.Purchase(ctx, stock.PurchaseInput{ProductID: yogurt.ID, Amount: 400, BestBeforeDate: &overdue1, ShoppingLocationID: &storeMarket.ID, Price: &pYogurt, TotalPrice: true})

	pPasta := 2.20
	_, _ = a.Stock.Purchase(ctx, stock.PurchaseInput{ProductID: pasta.ID, Amount: 2, Price: &pPasta})

	pTom := 2.60
	_, _ = a.Stock.Purchase(ctx, stock.PurchaseInput{ProductID: tomatoes.ID, Amount: 3, ShoppingLocationID: &storeCoop.ID, Price: &pTom})

	pOats := 3.10
	_, _ = a.Stock.Purchase(ctx, stock.PurchaseInput{ProductID: oats.ID, Amount: 650, ExactAmount: true, ShoppingLocationID: &storeCoop.ID, Price: &pOats, TotalPrice: true})

	pOil := 11.50
	_, _ = a.Stock.Purchase(ctx, stock.PurchaseInput{ProductID: oliveOil.ID, Amount: 0.75, ShoppingLocationID: &storeCoop.ID, Price: &pOil})
	_, _ = a.Stock.Purchase(ctx, stock.PurchaseInput{ProductID: garlic.ID, Amount: 4, ShoppingLocationID: &storeMarket.ID})

	pChick := 9.50
	_, _ = a.Stock.Purchase(ctx, stock.PurchaseInput{ProductID: chicken.ID, Amount: 1.0, LocationID: &freezer.ID, ShoppingLocationID: &storeMarket.ID, Price: &pChick})

	// Populate Meal Plan for next 3 days
	secs, _ := a.MealPlan.ListSections(ctx)
	if len(secs) >= 3 {
		bfID, dinID := secs[0].ID, secs[2].ID
		s2 := 2.0
		_, _ = a.MealPlan.CreateEntry(ctx, mealplan.EntryInput{Day: today, SectionID: &dinID, EntryType: domain.MealPlanTypeRecipe, RecipeID: &recPasta.ID, RecipeServings: &s2})
		_, _ = a.MealPlan.CreateEntry(ctx, mealplan.EntryInput{Day: today.AddDays(1), SectionID: &bfID, EntryType: domain.MealPlanTypeRecipe, RecipeID: &recOats.ID, RecipeServings: &s2})
		_, _ = a.MealPlan.CreateEntry(ctx, mealplan.EntryInput{Day: today.AddDays(1), SectionID: &dinID, EntryType: domain.MealPlanTypeRecipe, RecipeID: &recShakshuka.ID, RecipeServings: &s2})
		_, _ = a.MealPlan.CreateEntry(ctx, mealplan.EntryInput{Day: today.AddDays(2), SectionID: &dinID, EntryType: domain.MealPlanTypeNote, Note: "Thaw Chicken Thighs for sheet-pan roast"})
	}

	// Populate Shopping List (enable round-up so partial pack shortfalls display cleanly as whole packs)
	_ = a.Auth.SetSettings(ctx, map[string]string{"shopping_list_round_up": "true"})
	_, _ = a.Shopping.AddMissingProducts(ctx, 1)
	_, _ = a.Shopping.AddItem(ctx, 1, shopping.ItemInput{Note: "Fresh basil bunch (Farmers Market)"})

	return res, nil
}
