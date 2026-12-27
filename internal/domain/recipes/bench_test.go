package recipes_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/DamiaPoquet/armarito/internal/db"
	"github.com/DamiaPoquet/armarito/internal/domain/auth"
	"github.com/DamiaPoquet/armarito/internal/domain/catalog"
	"github.com/DamiaPoquet/armarito/internal/domain/events"
	"github.com/DamiaPoquet/armarito/internal/domain/recipes"
	"github.com/DamiaPoquet/armarito/internal/domain/shopping"
	"github.com/DamiaPoquet/armarito/internal/domain/stock"
	"github.com/DamiaPoquet/armarito/internal/domain/unitgraph"
)

func BenchmarkRecipeFulfillment100Recipes(b *testing.B) {
	ctx := context.Background()
	store, err := db.OpenTest(ctx, b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	defer store.Close()

	hub := events.NewHub()
	graph := unitgraph.New()
	cat := catalog.NewService(store, graph, hub)
	authSvc := auth.NewService(store, hub, time.Hour)
	stk := stock.NewService(store, cat, graph, authSvc, hub)
	shop := shopping.NewService(store, cat, stk, graph, authSvc, hub)
	rec := recipes.NewService(store, cat, stk, shop, graph, hub)

	pantry, _ := cat.CreateLocation(ctx, catalog.LocationInput{Name: "Pantry"})
	gram, _ := cat.CreateQuantityUnit(ctx, catalog.QuantityUnitInput{Name: "g", NamePlural: "g"})

	prodIDs := make([]int64, 40)
	for i := 0; i < 40; i++ {
		p, _ := cat.CreateProduct(ctx, catalog.ProductInput{Name: fmt.Sprintf("Ing %02d", i), LocationID: pantry.ID, QUIDStock: gram.ID, DefaultBestBeforeDays: 30, Calories: 2.0})
		prodIDs[i] = p.ID
		if i%2 == 0 {
			_, _ = stk.Purchase(ctx, stock.PurchaseInput{ProductID: p.ID, Amount: 1000})
		}
	}
	for r := 0; r < 100; r++ {
		created, _ := rec.Create(ctx, recipes.RecipeInput{Name: fmt.Sprintf("Dish %03d", r), BaseServings: 2, DesiredServings: 2})
		for k := 0; k < 5; k++ {
			_, _ = rec.AddIngredient(ctx, created.ID, recipes.IngredientInput{
				ProductID: prodIDs[(r+k)%len(prodIDs)],
				Amount:    100,
				QUID:      gram.ID,
			})
		}
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		all, err := rec.ComputeAllFulfillments(ctx, true)
		if err != nil || len(all) != 100 {
			b.Fatalf("fulfillments=%d err=%v", len(all), err)
		}
	}
}
