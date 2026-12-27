package recipes_test

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/DamiaPoquet/armarito/internal/db"
	"github.com/DamiaPoquet/armarito/internal/domain"
	"github.com/DamiaPoquet/armarito/internal/domain/auth"
	"github.com/DamiaPoquet/armarito/internal/domain/calendar"
	"github.com/DamiaPoquet/armarito/internal/domain/catalog"
	"github.com/DamiaPoquet/armarito/internal/domain/events"
	"github.com/DamiaPoquet/armarito/internal/domain/mealplan"
	"github.com/DamiaPoquet/armarito/internal/domain/recipes"
	"github.com/DamiaPoquet/armarito/internal/domain/shopping"
	"github.com/DamiaPoquet/armarito/internal/domain/stock"
	"github.com/DamiaPoquet/armarito/internal/domain/unitgraph"
	"github.com/DamiaPoquet/armarito/internal/plaindate"
)

func TestRecipesNestedFulfillmentCookUndoMealPlanAndICal(t *testing.T) {
	ctx := context.Background()
	store, err := db.OpenTest(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer store.Close()

	hub := events.NewHub()
	graph := unitgraph.New()
	cat := catalog.NewService(store, graph, hub)
	authSvc := auth.NewService(store, hub, time.Hour)
	stk := stock.NewService(store, cat, graph, authSvc, hub)
	today := plaindate.MustNew(2026, time.June, 10)
	stk.SetClock(func() plaindate.PlainDate { return today })

	shop := shopping.NewService(store, cat, stk, graph, authSvc, hub)
	rec := recipes.NewService(store, cat, stk, shop, graph, hub)
	mp := mealplan.NewService(store, cat, stk, rec, shop, graph, hub)
	cal := calendar.NewService(store)

	pantry, _ := cat.CreateLocation(ctx, catalog.LocationInput{Name: "Pantry"})
	fridge, _ := cat.CreateLocation(ctx, catalog.LocationInput{Name: "Fridge"})
	gram, _ := cat.CreateQuantityUnit(ctx, catalog.QuantityUnitInput{Name: "Gram", NamePlural: "Grams"})
	portion, _ := cat.CreateQuantityUnit(ctx, catalog.QuantityUnitInput{Name: "Portion", NamePlural: "Portions"})

	pasta, _ := cat.CreateProduct(ctx, catalog.ProductInput{Name: "Spaghetti", LocationID: pantry.ID, QUIDStock: gram.ID, Calories: 3.5, MinStockAmount: 500, DefaultBestBeforeDays: 365})
	tomato, _ := cat.CreateProduct(ctx, catalog.ProductInput{Name: "Crushed Tomatoes", LocationID: pantry.ID, QUIDStock: gram.ID, Calories: 0.3})
	cookedMeal, _ := cat.CreateProduct(ctx, catalog.ProductInput{Name: "Leftover Pasta", LocationID: fridge.ID, QUIDStock: portion.ID, DefaultBestBeforeDays: 3})

	// Stock 400g pasta (below 500g min) and 500g tomatoes (expiring soon!)
	pPasta := 0.004
	dueSoon := today.AddDays(2)
	_, _ = stk.Purchase(ctx, stock.PurchaseInput{ProductID: pasta.ID, Amount: 400, Price: &pPasta})
	_, _ = stk.Purchase(ctx, stock.PurchaseInput{ProductID: tomato.ID, Amount: 500, BestBeforeDate: &dueSoon})

	// Sub-recipe: Marinara Sauce (base 2 servings -> 400g tomatoes)
	sauceRec, err := rec.Create(ctx, recipes.RecipeInput{Name: "Marinara Sauce", BaseServings: 2, DesiredServings: 2})
	if err != nil {
		t.Fatalf("create sauce recipe: %v", err)
	}
	_, _ = rec.AddIngredient(ctx, sauceRec.ID, recipes.IngredientInput{ProductID: tomato.ID, Amount: 400, QUID: gram.ID})

	// Main recipe: Pasta Marinara (base 2 servings -> 250g pasta + 2 servings Marinara, produces 2 portions Leftover Pasta)
	mainRec, err := rec.Create(ctx, recipes.RecipeInput{
		Name:               "Pasta Marinara",
		BaseServings:       2,
		DesiredServings:    2,
		ProducesProductID:  &cookedMeal.ID,
		ProducesProductQty: 2,
	})
	if err != nil {
		t.Fatalf("create main recipe: %v", err)
	}
	_, _ = rec.AddIngredient(ctx, mainRec.ID, recipes.IngredientInput{ProductID: pasta.ID, Amount: 250, QUID: gram.ID})
	if _, err := rec.AddNesting(ctx, mainRec.ID, sauceRec.ID, 2); err != nil {
		t.Fatalf("add nesting: %v", err)
	}

	// Cycle detection: adding mainRec inside sauceRec MUST fail!
	if _, err := rec.AddNesting(ctx, sauceRec.ID, mainRec.ID, 1); err == nil {
		t.Fatal("expected nested recipe cycle error")
	}

	// Fulfillment for 2 servings: fulfilled, uses 1 expiring ingredient (tomatoes), calories = 250*3.5 + 400*0.3 = 995
	ful, err := rec.ComputeFulfillment(ctx, mainRec.ID, nil)
	if err != nil {
		t.Fatalf("fulfillment: %v", err)
	}
	if !ful.NeedFulfilled || ful.ExpiringIngredientsUsed != 1 || math.Abs(ful.CaloriesTotal-995) > 0.2 {
		t.Fatalf("unexpected fulfillment: %+v", ful)
	}

	// Cook recipe: consumes 250g pasta + 400g tomatoes AND produces 2 portions Leftover Pasta in 1 transaction!
	cookRes, err := rec.Cook(ctx, mainRec.ID, nil, nil)
	if err != nil {
		t.Fatalf("cook recipe: %v", err)
	}
	if cookRes.ConsumedItems != 2 || cookRes.ProducedAmount != 2 {
		t.Fatalf("unexpected cook result: %+v", cookRes)
	}
	pastaDet, _ := stk.GetProductDetails(ctx, pasta.ID)
	leftoverDet, _ := stk.GetProductDetails(ctx, cookedMeal.ID)
	if math.Abs(pastaDet.StockAmount-150) > 1e-6 || math.Abs(leftoverDet.StockAmount-2) > 1e-6 {
		t.Fatalf("unexpected stock after cook: pasta=%v leftover=%v", pastaDet.StockAmount, leftoverDet.StockAmount)
	}

	// Single UndoTransaction reverses BOTH ingredient consumption AND self-production!
	if _, err := stk.UndoTransaction(ctx, cookRes.TransactionID); err != nil {
		t.Fatalf("undo cook tx: %v", err)
	}
	pastaDet, _ = stk.GetProductDetails(ctx, pasta.ID)
	leftoverDet, _ = stk.GetProductDetails(ctx, cookedMeal.ID)
	if math.Abs(pastaDet.StockAmount-400) > 1e-6 || math.Abs(leftoverDet.StockAmount-0) > 1e-6 {
		t.Fatalf("expected full restore after undo cook: pasta=%v leftover=%v", pastaDet.StockAmount, leftoverDet.StockAmount)
	}

	// Meal Plan: schedule 4 servings of Pasta Marinara on tomorrow (needs 500g pasta, 800g tomatoes -> missing 100g pasta + 300g tomatoes)
	secs, _ := mp.ListSections(ctx)
	dinnerID := secs[2].ID
	serv4 := 4.0
	entry, err := mp.CreateEntry(ctx, mealplan.EntryInput{
		Day:            today.AddDays(1),
		SectionID:      &dinnerID,
		EntryType:      domain.MealPlanTypeRecipe,
		RecipeID:       &mainRec.ID,
		RecipeServings: &serv4,
	})
	if err != nil {
		t.Fatalf("create meal plan entry: %v", err)
	}

	// Verify zero shadow recipes were created!
	allRecs, _ := rec.List(ctx)
	if len(allRecs) != 2 {
		t.Fatalf("expected strictly 2 recipes (no shadow recipes), got %d", len(allRecs))
	}

	weekSum, err := mp.GetRangeSummary(ctx, today, today.AddDays(6))
	if err != nil {
		t.Fatalf("meal plan range summary: %v", err)
	}
	if len(weekSum.MissingIngredients) != 2 {
		t.Fatalf("expected 2 missing ingredients for 4 servings, got %+v", weekSum.MissingIngredients)
	}

	// Add meal plan missing -> shopping list, check off, PurchaseCheckedToStock!
	added, err := mp.AddRangeMissingToShoppingList(ctx, today, today.AddDays(6), 1)
	if err != nil || added != 2 {
		t.Fatalf("add meal plan missing to shopping list: added=%d err=%v", added, err)
	}
	items, _ := shop.ListItems(ctx, 1)
	done := true
	for _, it := range items {
		_, _ = shop.UpdateItem(ctx, 1, it.ID, shopping.UpdateItemInput{Done: &done})
	}
	pRes, err := shop.PurchaseCheckedToStock(ctx, 1, nil)
	if err != nil || pRes.StockedCount != 2 {
		t.Fatalf("purchase checked to stock: %+v err=%v", pRes, err)
	}

	// Calendar & RFC 5545 iCal feed check
	ics, err := cal.GenerateICal(ctx, today, today.AddDays(14), "https://armarito.local")
	if err != nil {
		t.Fatalf("generate ical: %v", err)
	}
	if !strings.Contains(ics, "BEGIN:VCALENDAR\r\n") || !strings.Contains(ics, "Pasta Marinara") || !strings.Contains(ics, "Crushed Tomatoes") {
		t.Fatalf("unexpected ical output:\n%s", ics)
	}
	// Failed and duplicate finishes must never mark a partially cooked meal
	// complete or deduct any ingredients. A changed serving count is saved.
	t.Run("scheduled recipe completion is atomic", func(t *testing.T) {
		before, _ := stk.GetProductDetails(ctx, pasta.ID)
		tooMany := 100.0
		if _, err := mp.CookEntryWithServings(ctx, entry.ID, &tooMany, nil); err == nil {
			t.Fatal("cooking without sufficient ingredients should fail")
		}
		scheduled, err := mp.GetEntry(ctx, entry.ID)
		if err != nil || scheduled.Done || scheduled.RecipeServings == nil || *scheduled.RecipeServings != 4 {
			t.Fatalf("plan changed after a failed cook: %+v, %v", scheduled, err)
		}
		afterFailure, _ := stk.GetProductDetails(ctx, pasta.ID)
		if afterFailure.StockAmount != before.StockAmount {
			t.Fatal("pantry changed after a failed cook")
		}
		two := 2.0
		if _, err := mp.CookEntryWithServings(ctx, entry.ID, &two, nil); err != nil {
			t.Fatal(err)
		}
		cooked, err := mp.GetEntry(ctx, entry.ID)
		if err != nil || !cooked.Done || cooked.RecipeServings == nil || *cooked.RecipeServings != 2 {
			t.Fatalf("actual servings were not recorded: %+v, %v", cooked, err)
		}
		if _, err := rec.CookPlanned(ctx, mainRec.ID, entry.ID, &two, nil); err == nil {
			t.Fatal("second request to finish the same entry should fail")
		}
		after, _ := stk.GetProductDetails(ctx, pasta.ID)
		if before.StockAmount-after.StockAmount != 250 {
			t.Fatalf("stock should decrease by one batch of 250 g, got %v", before.StockAmount-after.StockAmount)
		}
	})

	t.Run("scheduled product is deducted only once", func(t *testing.T) {
		before, err := stk.GetProductDetails(ctx, pasta.ID)
		if err != nil || before.StockAmount < 2 {
			t.Fatalf("need enough stock for two taps: %v, %v", before.StockAmount, err)
		}
		tooMuch := before.StockAmount + 1
		item, err := mp.CreateEntry(ctx, mealplan.EntryInput{
			Day: today, EntryType: domain.MealPlanTypeProduct,
			ProductID: &pasta.ID, ProductAmount: &tooMuch, ProductQUID: &gram.ID,
		})
		if err != nil {
			t.Fatal(err)
		}
		check := func(done bool, grams float64) {
			t.Helper()
			current, err := mp.GetEntry(ctx, item.ID)
			if err != nil || current.Done != done {
				t.Fatalf("meal done = %v, want %v: %v", current.Done, done, err)
			}
			details, err := stk.GetProductDetails(ctx, pasta.ID)
			if err != nil || details.StockAmount != grams {
				t.Fatalf("stock = %v, want %v: %v", details.StockAmount, grams, err)
			}
		}
		if _, err := mp.CookEntry(ctx, item.ID, nil); err == nil {
			t.Fatal("expected insufficient stock")
		}
		check(false, before.StockAmount)
		one := 1.0
		if _, err := mp.UpdateEntry(ctx, item.ID, mealplan.EntryInput{ProductAmount: &one}); err != nil {
			t.Fatal(err)
		}
		if _, err := store.Writer().ExecContext(ctx, `CREATE TRIGGER reject_finish BEFORE UPDATE OF done
			ON meal_plan_entries WHEN NEW.done=1 BEGIN SELECT RAISE(ABORT, 'reject finish'); END`); err != nil {
			t.Fatal(err)
		}
		if _, err := mp.CookEntry(ctx, item.ID, nil); err == nil {
			t.Fatal("expected failed meal update")
		}
		check(false, before.StockAmount)
		if _, err := store.Writer().ExecContext(ctx, "DROP TRIGGER reject_finish"); err != nil {
			t.Fatal(err)
		}

		start := make(chan struct{})
		results := make(chan error, 2)
		for range 2 {
			go func() {
				<-start
				_, err := mp.CookEntry(ctx, item.ID, nil)
				results <- err
			}()
		}
		close(start)
		first, second := <-results, <-results
		if first != nil {
			first, second = second, first
		}
		var conflict *domain.Error
		if first != nil || !errors.As(second, &conflict) || conflict.Code != "meal_already_done" {
			t.Fatalf("expected one completion and one duplicate: %v, %v", first, second)
		}
		check(true, before.StockAmount-1)
	})
}
