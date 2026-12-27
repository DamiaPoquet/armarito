package app

import (
	"context"
	"fmt"

	"github.com/DamiaPoquet/armarito/internal/config"
	"github.com/DamiaPoquet/armarito/internal/db"
	"github.com/DamiaPoquet/armarito/internal/domain/auth"
	"github.com/DamiaPoquet/armarito/internal/domain/barcode"
	"github.com/DamiaPoquet/armarito/internal/domain/calendar"
	"github.com/DamiaPoquet/armarito/internal/domain/catalog"
	"github.com/DamiaPoquet/armarito/internal/domain/events"
	"github.com/DamiaPoquet/armarito/internal/domain/mealplan"
	"github.com/DamiaPoquet/armarito/internal/domain/media"
	"github.com/DamiaPoquet/armarito/internal/domain/recipes"
	"github.com/DamiaPoquet/armarito/internal/domain/shopping"
	"github.com/DamiaPoquet/armarito/internal/domain/stock"
	"github.com/DamiaPoquet/armarito/internal/domain/unitgraph"
)

// App brings together the database and all Armarito kitchen services.
type App struct {
	Config   config.Config
	Store    *db.Store
	Events   *events.Hub
	Graph    *unitgraph.Graph
	Auth     *auth.Service
	Media    *media.Store
	Catalog  *catalog.Service
	Stock    *stock.Service
	Barcode  *barcode.Service
	Shopping *shopping.Service
	Recipes  *recipes.Service
	MealPlan *mealplan.Service
	Calendar *calendar.Service
}

// New opens SQLite, runs migrations, preloads the in-memory unit graph, and wires all services.
func New(ctx context.Context, cfg config.Config) (*App, error) {
	store, err := db.Open(ctx, cfg.DBPath)
	if err != nil {
		return nil, fmt.Errorf("open store: %w", err)
	}

	hub := events.NewHub()
	graph := unitgraph.New()
	if err := graph.Reload(ctx, store.Reader()); err != nil {
		_ = store.Close()
		return nil, fmt.Errorf("load unit graph: %w", err)
	}

	authSvc := auth.NewService(store, hub, cfg.SessionTTL)
	mediaStore := media.NewStore(cfg.MediaDir)
	catSvc := catalog.NewService(store, graph, hub)
	stkSvc := stock.NewService(store, catSvc, graph, authSvc, hub)
	bcSvc := barcode.NewService(store, catSvc, cfg.OpenFoodFactsURL)
	shopSvc := shopping.NewService(store, catSvc, stkSvc, graph, authSvc, hub)
	recSvc := recipes.NewService(store, catSvc, stkSvc, shopSvc, graph, hub)
	mpSvc := mealplan.NewService(store, catSvc, stkSvc, recSvc, shopSvc, graph, hub)
	calSvc := calendar.NewService(store)

	// Wire optional auto-add-below-min-stock hook cleanly without import cycles.
	stkSvc.SetBelowMinStockHook(shopSvc.AddProductStockShortfallTx)

	return &App{
		Config:   cfg,
		Store:    store,
		Events:   hub,
		Graph:    graph,
		Auth:     authSvc,
		Media:    mediaStore,
		Catalog:  catSvc,
		Stock:    stkSvc,
		Barcode:  bcSvc,
		Shopping: shopSvc,
		Recipes:  recSvc,
		MealPlan: mpSvc,
		Calendar: calSvc,
	}, nil
}

// Close shuts down underlying database connections cleanly.
func (a *App) Close() error {
	if a.Store != nil {
		return a.Store.Close()
	}
	return nil
}
