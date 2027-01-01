package mcp

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/DamiaPoquet/armarito/internal/domain"
	"github.com/DamiaPoquet/armarito/internal/domain/catalog"
	"github.com/DamiaPoquet/armarito/internal/domain/mealplan"
	"github.com/DamiaPoquet/armarito/internal/domain/recipes"
	"github.com/DamiaPoquet/armarito/internal/domain/shopping"
	"github.com/DamiaPoquet/armarito/internal/domain/stock"
	"github.com/DamiaPoquet/armarito/internal/plaindate"
)

func (s *Server) registerTools() {
	ro := &ToolAnnotations{ReadOnlyHint: boolPtr(true), DestructiveHint: boolPtr(false), IdempotentHint: boolPtr(true), OpenWorldHint: boolPtr(false)}
	roExt := &ToolAnnotations{ReadOnlyHint: boolPtr(true), DestructiveHint: boolPtr(false), IdempotentHint: boolPtr(true), OpenWorldHint: boolPtr(true)}
	writeSafe := &ToolAnnotations{ReadOnlyHint: boolPtr(false), DestructiveHint: boolPtr(false), IdempotentHint: boolPtr(false), OpenWorldHint: boolPtr(false)}
	writeIdempotent := &ToolAnnotations{ReadOnlyHint: boolPtr(false), DestructiveHint: boolPtr(false), IdempotentHint: boolPtr(true), OpenWorldHint: boolPtr(false)}
	writeDestructive := &ToolAnnotations{ReadOnlyHint: boolPtr(false), DestructiveHint: boolPtr(true), IdempotentHint: boolPtr(false), OpenWorldHint: boolPtr(false)}

	objSchema := func(props map[string]any, required ...string) map[string]any {
		m := map[string]any{"type": "object", "properties": props}
		if len(required) > 0 {
			m["required"] = required
		}
		return m
	}

	// 1. search_catalog
	s.addTool(ToolDefinition{
		Name:        "search_catalog",
		Description: "Search products, recipes, and barcodes in Armarito.",
		Annotations: ro,
		InputSchema: objSchema(map[string]any{
			"query": map[string]any{"type": "string", "description": "Search keywords or barcode prefix"},
			"limit": map[string]any{"type": "integer", "description": "Max results per category (default 20)"},
		}, "query"),
		OutputSchema: objSchema(map[string]any{
			"query":    map[string]any{"type": "string"},
			"products": map[string]any{"type": "array"},
			"recipes":  map[string]any{"type": "array"},
			"barcodes": map[string]any{"type": "array"},
		}),
	}, func(ctx context.Context, raw json.RawMessage) (CallToolResult, error) {
		var in struct {
			Query string `json:"query"`
			Limit int    `json:"limit"`
		}
		if err := decodeArgs(raw, &in); err != nil {
			return CallToolResult{}, err
		}
		res, err := s.app.Catalog.Search(ctx, in.Query, in.Limit)
		if err != nil {
			return CallToolResult{}, err
		}
		return structuredOK(fmt.Sprintf("Found %d products, %d recipes, %d barcodes matching %q.", len(res.Products), len(res.Recipes), len(res.Barcodes), in.Query), res), nil
	})

	// 2. get_stock_overview
	s.addTool(ToolDefinition{
		Name:        "get_stock_overview",
		Description: "List items currently in your pantry with quantities, freshness, nearest dates, and low-stock flags.",
		Annotations: ro,
		InputSchema: objSchema(map[string]any{
			"location_id":          map[string]any{"type": "integer"},
			"product_group_id":     map[string]any{"type": "integer"},
			"include_out_of_stock": map[string]any{"type": "boolean"},
			"due_soon_days":        map[string]any{"type": "integer"},
			"query":                map[string]any{"type": "string"},
		}),
		OutputSchema: objSchema(map[string]any{"items": map[string]any{"type": "array"}}),
	}, func(ctx context.Context, raw json.RawMessage) (CallToolResult, error) {
		var in struct {
			LocationID        *int64 `json:"location_id"`
			ProductGroupID    *int64 `json:"product_group_id"`
			IncludeOutOfStock bool   `json:"include_out_of_stock"`
			DueSoonDays       int    `json:"due_soon_days"`
			Query             string `json:"query"`
		}
		if err := decodeArgs(raw, &in); err != nil {
			return CallToolResult{}, err
		}
		items, err := s.app.Stock.GetOverview(ctx, stock.OverviewFilter{
			LocationID:        in.LocationID,
			ProductGroupID:    in.ProductGroupID,
			IncludeOutOfStock: in.IncludeOutOfStock,
			DueSoonDays:       in.DueSoonDays,
			Query:             in.Query,
		})
		if err != nil {
			return CallToolResult{}, err
		}
		return structuredOK(fmt.Sprintf("Stock overview: %d products.", len(items)), map[string]any{"items": items}), nil
	})

	// 3. get_volatile_stock
	s.addTool(ToolDefinition{
		Name:        "get_volatile_stock",
		Description: "Return products expiring soon, overdue (best-before passed), expired (use-by passed), or below minimum stock.",
		Annotations: ro,
		InputSchema: objSchema(map[string]any{
			"due_soon_days": map[string]any{"type": "integer", "description": "Lookahead days for due-soon items (default setting)"},
		}),
		OutputSchema: objSchema(map[string]any{
			"due_products":     map[string]any{"type": "array"},
			"overdue_products": map[string]any{"type": "array"},
			"expired_products": map[string]any{"type": "array"},
			"missing_products": map[string]any{"type": "array"},
		}),
	}, func(ctx context.Context, raw json.RawMessage) (CallToolResult, error) {
		var in struct {
			DueSoonDays int `json:"due_soon_days"`
		}
		_ = decodeArgs(raw, &in)
		vol, err := s.app.Stock.GetVolatile(ctx, in.DueSoonDays)
		if err != nil {
			return CallToolResult{}, err
		}
		return structuredOK(fmt.Sprintf("Volatile stock: %d expired, %d overdue, %d due soon, %d below min stock.",
			len(vol.Expired), len(vol.Overdue), len(vol.DueProducts), len(vol.Missing)), vol), nil
	})

	// 4. get_product_details
	s.addTool(ToolDefinition{
		Name:        "get_product_details",
		Description: "Get full details for one product: current batches, barcodes, unit conversions, prices, shelf life, and waste rate.",
		Annotations: ro,
		InputSchema: objSchema(map[string]any{"product_id": map[string]any{"type": "integer"}}, "product_id"),
	}, func(ctx context.Context, raw json.RawMessage) (CallToolResult, error) {
		var in struct {
			ProductID int64 `json:"product_id"`
		}
		if err := decodeArgs(raw, &in); err != nil {
			return CallToolResult{}, err
		}
		det, err := s.app.Stock.GetProductDetails(ctx, in.ProductID)
		if err != nil {
			return CallToolResult{}, err
		}
		return structuredOK(fmt.Sprintf("%s: %.4g %s in stock across %d lots (spoil rate %.1f%%).",
			det.Product.Name, det.StockAmount, det.StockUnit.FormatName(det.StockAmount), len(det.Lots), det.SpoilRatePercent), det), nil
	})

	// 5. resolve_barcode
	s.addTool(ToolDefinition{
		Name:        "resolve_barcode",
		Description: "Look up a scanned barcode or kitchen label locally, with an optional fallback search on OpenFoodFacts.",
		Annotations: roExt,
		InputSchema: objSchema(map[string]any{
			"code":            map[string]any{"type": "string"},
			"lookup_external": map[string]any{"type": "boolean", "description": "Query OpenFoodFacts if not found locally"},
		}, "code"),
	}, func(ctx context.Context, raw json.RawMessage) (CallToolResult, error) {
		var in struct {
			Code           string `json:"code"`
			LookupExternal bool   `json:"lookup_external"`
		}
		if err := decodeArgs(raw, &in); err != nil {
			return CallToolResult{}, err
		}
		loc, err := s.app.Barcode.Resolve(ctx, in.Code)
		if err != nil {
			return CallToolResult{}, err
		}
		out := map[string]any{"local": loc}
		if loc.Kind == "unknown" && in.LookupExternal {
			if ext, err := s.app.Barcode.LookupExternal(ctx, in.Code); err == nil {
				out["external"] = ext
			}
		}
		return structuredOK(fmt.Sprintf("Barcode %s resolved as %s.", in.Code, loc.Kind), out), nil
	})

	// 6. list_shopping_lists
	s.addTool(ToolDefinition{
		Name:        "list_shopping_lists",
		Description: "List all household shopping lists with item counts.",
		Annotations: ro,
		InputSchema: objSchema(map[string]any{}),
	}, func(ctx context.Context, _ json.RawMessage) (CallToolResult, error) {
		lists, err := s.app.Shopping.ListShoppingLists(ctx)
		if err != nil {
			return CallToolResult{}, err
		}
		return structuredOK(fmt.Sprintf("%d shopping lists.", len(lists)), map[string]any{"items": lists}), nil
	})

	// 7. get_shopping_list
	s.addTool(ToolDefinition{
		Name:        "get_shopping_list",
		Description: "Get all items on a shopping list (defaults to list 1).",
		Annotations: ro,
		InputSchema: objSchema(map[string]any{"shopping_list_id": map[string]any{"type": "integer"}}),
	}, func(ctx context.Context, raw json.RawMessage) (CallToolResult, error) {
		var in struct {
			ShoppingListID int64 `json:"shopping_list_id"`
		}
		_ = decodeArgs(raw, &in)
		if in.ShoppingListID <= 0 {
			in.ShoppingListID = 1
		}
		list, err := s.app.Shopping.GetShoppingList(ctx, in.ShoppingListID)
		if err != nil {
			return CallToolResult{}, err
		}
		items, err := s.app.Shopping.ListItems(ctx, in.ShoppingListID)
		if err != nil {
			return CallToolResult{}, err
		}
		return structuredOK(fmt.Sprintf("Shopping list %q has %d items (%d checked).", list.Name, len(items), list.DoneCount), map[string]any{"list": list, "items": items}), nil
	})

	// 8. find_cookable_recipes
	s.addTool(ToolDefinition{
		Name:        "find_cookable_recipes",
		Description: "Evaluate all recipes against live stock, optionally filtering to cookable/near-cookable dishes and ranking expiring ingredients first.",
		Annotations: ro,
		InputSchema: objSchema(map[string]any{
			"only_fulfilled":      map[string]any{"type": "boolean"},
			"max_missing":         map[string]any{"type": "integer"},
			"prioritize_expiring": map[string]any{"type": "boolean"},
		}),
	}, func(ctx context.Context, raw json.RawMessage) (CallToolResult, error) {
		var in struct {
			OnlyFulfilled      bool  `json:"only_fulfilled"`
			MaxMissing         *int  `json:"max_missing"`
			PrioritizeExpiring *bool `json:"prioritize_expiring"`
		}
		_ = decodeArgs(raw, &in)
		prio := true
		if in.PrioritizeExpiring != nil {
			prio = *in.PrioritizeExpiring
		}
		all, err := s.app.Recipes.ComputeAllFulfillments(ctx, prio)
		if err != nil {
			return CallToolResult{}, err
		}
		filtered := make([]domain.RecipeFulfillment, 0, len(all))
		for _, r := range all {
			if in.OnlyFulfilled && !r.NeedFulfilled {
				continue
			}
			if in.MaxMissing != nil && r.MissingProductsCount > *in.MaxMissing {
				continue
			}
			filtered = append(filtered, r)
		}
		return structuredOK(fmt.Sprintf("Matched %d recipes.", len(filtered)), map[string]any{"items": filtered}), nil
	})

	// 9. get_recipe_details
	s.addTool(ToolDefinition{
		Name:        "get_recipe_details",
		Description: "Get full recipe instructions, ingredients, nested sub-recipes, calories, cost, and stock fulfillment.",
		Annotations: ro,
		InputSchema: objSchema(map[string]any{
			"recipe_id": map[string]any{"type": "integer"},
			"servings":  map[string]any{"type": "number"},
		}, "recipe_id"),
	}, func(ctx context.Context, raw json.RawMessage) (CallToolResult, error) {
		var in struct {
			RecipeID int64    `json:"recipe_id"`
			Servings *float64 `json:"servings"`
		}
		if err := decodeArgs(raw, &in); err != nil {
			return CallToolResult{}, err
		}
		det, err := s.app.Recipes.GetDetails(ctx, in.RecipeID, in.Servings)
		if err != nil {
			return CallToolResult{}, err
		}
		return structuredOK(fmt.Sprintf("Recipe %q (%.4g servings): fulfilled=%v, missing=%d, %.0f kcal.",
			det.Recipe.Name, det.Fulfillment.Servings, det.Fulfillment.NeedFulfilled, det.Fulfillment.MissingProductsCount, det.Fulfillment.CaloriesTotal), det), nil
	})

	// 10. get_meal_plan
	s.addTool(ToolDefinition{
		Name:        "get_meal_plan",
		Description: "Get scheduled meals, daily calories and cost, and missing ingredients for a date range (YYYY-MM-DD).",
		Annotations: ro,
		InputSchema: objSchema(map[string]any{
			"from": map[string]any{"type": "string", "description": "Start date YYYY-MM-DD (defaults to today)"},
			"to":   map[string]any{"type": "string", "description": "End date YYYY-MM-DD (defaults to from + 6 days)"},
		}),
	}, func(ctx context.Context, raw json.RawMessage) (CallToolResult, error) {
		var in struct {
			From string `json:"from"`
			To   string `json:"to"`
		}
		_ = decodeArgs(raw, &in)
		from, _ := plaindate.Parse(in.From)
		to, _ := plaindate.Parse(in.To)
		sum, err := s.app.MealPlan.GetRangeSummary(ctx, from, to)
		if err != nil {
			return CallToolResult{}, err
		}
		return structuredOK(fmt.Sprintf("Meal plan %s..%s: %d days, %.0f kcal total, %d missing ingredients.",
			sum.From, sum.To, len(sum.Days), sum.TotalCalories, len(sum.MissingIngredients)), sum), nil
	})

	// 11. get_kitchen_calendar
	s.addTool(ToolDefinition{
		Name:        "get_kitchen_calendar",
		Description: "List upcoming stock expiration/best-before events and scheduled meals within a date window.",
		Annotations: ro,
		InputSchema: objSchema(map[string]any{
			"from": map[string]any{"type": "string"},
			"to":   map[string]any{"type": "string"},
		}),
	}, func(ctx context.Context, raw json.RawMessage) (CallToolResult, error) {
		var in struct {
			From string `json:"from"`
			To   string `json:"to"`
		}
		_ = decodeArgs(raw, &in)
		from, _ := plaindate.Parse(in.From)
		to, _ := plaindate.Parse(in.To)
		evs, err := s.app.Calendar.ListEvents(ctx, from, to)
		if err != nil {
			return CallToolResult{}, err
		}
		return structuredOK(fmt.Sprintf("Calendar contains %d events.", len(evs)), map[string]any{"items": evs}), nil
	})

	// 12. purchase_stock
	s.addTool(ToolDefinition{
		Name:        "purchase_stock",
		Description: "Add purchased inventory to a product. Returns transaction_id which can be reversed via undo_stock_transaction.",
		Annotations: writeSafe,
		InputSchema: objSchema(map[string]any{
			"product_id":           map[string]any{"type": "integer"},
			"amount":               map[string]any{"type": "number"},
			"qu_id":                map[string]any{"type": "integer"},
			"best_before_date":     map[string]any{"type": "string", "description": "Optional YYYY-MM-DD"},
			"never_expires":        map[string]any{"type": "boolean"},
			"location_id":          map[string]any{"type": "integer"},
			"shopping_location_id": map[string]any{"type": "integer"},
			"price":                map[string]any{"type": "number"},
			"total_price":          map[string]any{"type": "boolean"},
			"exact_amount":         map[string]any{"type": "boolean"},
			"note":                 map[string]any{"type": "string"},
		}, "product_id", "amount"),
	}, func(ctx context.Context, raw json.RawMessage) (CallToolResult, error) {
		var in stock.PurchaseInput
		if err := decodeArgs(raw, &in); err != nil {
			return CallToolResult{}, err
		}
		res, err := s.app.Stock.Purchase(ctx, in)
		if err != nil {
			return CallToolResult{}, err
		}
		return structuredOK(fmt.Sprintf("Purchased %.4g of product %d (transaction_id=%s).", in.Amount, in.ProductID, res.TransactionID), res), nil
	})

	// 13. consume_stock
	s.addTool(ToolDefinition{
		Name:        "consume_stock",
		Description: "Remove used stock from a product (uses opened items and earliest dates first). Can be undone via undo_stock_transaction.",
		Annotations: writeDestructive,
		InputSchema: objSchema(map[string]any{
			"product_id":                    map[string]any{"type": "integer"},
			"amount":                        map[string]any{"type": "number"},
			"qu_id":                         map[string]any{"type": "integer"},
			"spoiled":                       map[string]any{"type": "boolean"},
			"location_id":                   map[string]any{"type": "integer"},
			"specific_lot_uid":              map[string]any{"type": "string"},
			"allow_subproduct_substitution": map[string]any{"type": "boolean"},
			"exact_amount":                  map[string]any{"type": "boolean"},
			"note":                          map[string]any{"type": "string"},
		}, "product_id", "amount"),
	}, func(ctx context.Context, raw json.RawMessage) (CallToolResult, error) {
		var in stock.ConsumeInput
		if err := decodeArgs(raw, &in); err != nil {
			return CallToolResult{}, err
		}
		res, err := s.app.Stock.Consume(ctx, in)
		if err != nil {
			return CallToolResult{}, err
		}
		return structuredOK(fmt.Sprintf("Consumed %.4g of product %d (transaction_id=%s).", in.Amount, in.ProductID, res.TransactionID), res), nil
	})

	// 14. open_stock
	s.addTool(ToolDefinition{
		Name:        "open_stock",
		Description: "Mark an item as opened, updating its shelf life and moving it if configured.",
		Annotations: writeSafe,
		InputSchema: objSchema(map[string]any{
			"product_id":       map[string]any{"type": "integer"},
			"amount":           map[string]any{"type": "number"},
			"location_id":      map[string]any{"type": "integer"},
			"specific_lot_uid": map[string]any{"type": "string"},
		}, "product_id"),
	}, func(ctx context.Context, raw json.RawMessage) (CallToolResult, error) {
		var in stock.OpenInput
		if err := decodeArgs(raw, &in); err != nil {
			return CallToolResult{}, err
		}
		res, err := s.app.Stock.Open(ctx, in)
		if err != nil {
			return CallToolResult{}, err
		}
		return structuredOK(fmt.Sprintf("Opened stock for product %d (transaction_id=%s).", in.ProductID, res.TransactionID), res), nil
	})

	// 15. transfer_stock
	s.addTool(ToolDefinition{
		Name:        "transfer_stock",
		Description: "Transfer stock between storage locations (automatically applies freezing/thawing best-before date adjustments).",
		Annotations: writeSafe,
		InputSchema: objSchema(map[string]any{
			"product_id":       map[string]any{"type": "integer"},
			"amount":           map[string]any{"type": "number"},
			"location_from_id": map[string]any{"type": "integer"},
			"location_to_id":   map[string]any{"type": "integer"},
			"force_freeze":     map[string]any{"type": "boolean"},
		}, "product_id", "amount", "location_from_id", "location_to_id"),
	}, func(ctx context.Context, raw json.RawMessage) (CallToolResult, error) {
		var in stock.TransferInput
		if err := decodeArgs(raw, &in); err != nil {
			return CallToolResult{}, err
		}
		res, err := s.app.Stock.Transfer(ctx, in)
		if err != nil {
			return CallToolResult{}, err
		}
		return structuredOK(fmt.Sprintf("Transferred %.4g of product %d from location %d to %d (transaction_id=%s).", in.Amount, in.ProductID, in.LocationFromID, in.LocationToID, res.TransactionID), res), nil
	})

	// 16. inventory_stock
	s.addTool(ToolDefinition{
		Name:        "inventory_stock",
		Description: "Update a product's stock to match an exact count on hand.",
		Annotations: writeDestructive,
		InputSchema: objSchema(map[string]any{
			"product_id":       map[string]any{"type": "integer"},
			"new_amount":       map[string]any{"type": "number"},
			"best_before_date": map[string]any{"type": "string"},
			"location_id":      map[string]any{"type": "integer"},
			"exact_amount":     map[string]any{"type": "boolean"},
			"note":             map[string]any{"type": "string"},
		}, "product_id", "new_amount"),
	}, func(ctx context.Context, raw json.RawMessage) (CallToolResult, error) {
		var in stock.InventoryInput
		if err := decodeArgs(raw, &in); err != nil {
			return CallToolResult{}, err
		}
		res, err := s.app.Stock.Inventory(ctx, in)
		if err != nil {
			return CallToolResult{}, err
		}
		return structuredOK(fmt.Sprintf("Reconciled product %d inventory to %.4g (transaction_id=%s).", in.ProductID, in.NewAmount, res.TransactionID), res), nil
	})

	// 17. undo_stock_transaction
	s.addTool(ToolDefinition{
		Name:        "undo_stock_transaction",
		Description: "Undo all pantry changes from a previous action using its transaction_id.",
		Annotations: writeSafe,
		InputSchema: objSchema(map[string]any{"transaction_id": map[string]any{"type": "string"}}, "transaction_id"),
	}, func(ctx context.Context, raw json.RawMessage) (CallToolResult, error) {
		var in struct {
			TransactionID string `json:"transaction_id"`
		}
		if err := decodeArgs(raw, &in); err != nil {
			return CallToolResult{}, err
		}
		n, err := s.app.Stock.UndoTransaction(ctx, in.TransactionID)
		if err != nil {
			return CallToolResult{}, err
		}
		return structuredOK(fmt.Sprintf("Undid %d ledger entries for transaction %s.", n, in.TransactionID), map[string]any{"transaction_id": in.TransactionID, "undone_entries": n}), nil
	})

	// 18. create_product
	s.addTool(ToolDefinition{
		Name:        "create_product",
		Description: "Create a new catalog product.",
		Annotations: writeSafe,
		InputSchema: objSchema(map[string]any{
			"name":                     map[string]any{"type": "string"},
			"description":              map[string]any{"type": "string"},
			"location_id":              map[string]any{"type": "integer"},
			"qu_id_stock":              map[string]any{"type": "integer"},
			"qu_id_purchase":           map[string]any{"type": "integer"},
			"product_group_id":         map[string]any{"type": "integer"},
			"min_stock_amount":         map[string]any{"type": "number"},
			"default_best_before_days": map[string]any{"type": "integer"},
			"due_type":                 map[string]any{"type": "string", "enum": []string{"best_before", "expiration"}},
			"calories":                 map[string]any{"type": "number"},
			"barcode":                  map[string]any{"type": "string", "description": "Optional EAN/UPC barcode to link right away"},
		}, "name", "location_id", "qu_id_stock"),
	}, func(ctx context.Context, raw json.RawMessage) (CallToolResult, error) {
		var in catalog.ProductInput
		if err := decodeArgs(raw, &in); err != nil {
			return CallToolResult{}, err
		}
		p, err := s.app.Catalog.CreateProduct(ctx, in)
		if err != nil {
			return CallToolResult{}, err
		}
		return structuredOK(fmt.Sprintf("Created product %q (id=%d).", p.Name, p.ID), p), nil
	})

	// 19. add_to_shopping_list
	s.addTool(ToolDefinition{
		Name:        "add_to_shopping_list",
		Description: "Add a product or freeform note to a shopping list (defaults to list 1).",
		Annotations: writeSafe,
		InputSchema: objSchema(map[string]any{
			"shopping_list_id": map[string]any{"type": "integer"},
			"product_id":       map[string]any{"type": "integer"},
			"amount":           map[string]any{"type": "number"},
			"qu_id":            map[string]any{"type": "integer"},
			"note":             map[string]any{"type": "string"},
		}),
	}, func(ctx context.Context, raw json.RawMessage) (CallToolResult, error) {
		var in struct {
			ShoppingListID int64   `json:"shopping_list_id"`
			ProductID      *int64  `json:"product_id"`
			Amount         float64 `json:"amount"`
			QUID           *int64  `json:"qu_id"`
			Note           string  `json:"note"`
		}
		if err := decodeArgs(raw, &in); err != nil {
			return CallToolResult{}, err
		}
		it, err := s.app.Shopping.AddItem(ctx, in.ShoppingListID, shopping.ItemInput{
			ProductID: in.ProductID, Amount: in.Amount, QUID: in.QUID, Note: in.Note,
		})
		if err != nil {
			return CallToolResult{}, err
		}
		return structuredOK(fmt.Sprintf("Added shopping item #%d (amount %.4g).", it.ID, it.Amount), it), nil
	})

	// 20. toggle_shopping_item
	s.addTool(ToolDefinition{
		Name:        "toggle_shopping_item",
		Description: "Mark a shopping list item checked (done=true) or unchecked (done=false).",
		Annotations: writeIdempotent,
		InputSchema: objSchema(map[string]any{
			"shopping_list_id": map[string]any{"type": "integer"},
			"item_id":          map[string]any{"type": "integer"},
			"done":             map[string]any{"type": "boolean"},
		}, "item_id", "done"),
	}, func(ctx context.Context, raw json.RawMessage) (CallToolResult, error) {
		var in struct {
			ShoppingListID int64 `json:"shopping_list_id"`
			ItemID         int64 `json:"item_id"`
			Done           bool  `json:"done"`
		}
		if err := decodeArgs(raw, &in); err != nil {
			return CallToolResult{}, err
		}
		it, err := s.app.Shopping.UpdateItem(ctx, in.ShoppingListID, in.ItemID, shopping.UpdateItemInput{Done: &in.Done})
		if err != nil {
			return CallToolResult{}, err
		}
		return structuredOK(fmt.Sprintf("Updated shopping item #%d done=%v.", it.ID, it.Done), it), nil
	})

	// 21. add_missing_to_shopping_list
	s.addTool(ToolDefinition{
		Name:        "add_missing_to_shopping_list",
		Description: "Auto-add all products below min_stock_amount (minus already-listed amounts) to a shopping list.",
		Annotations: writeIdempotent,
		InputSchema: objSchema(map[string]any{"shopping_list_id": map[string]any{"type": "integer"}}),
	}, func(ctx context.Context, raw json.RawMessage) (CallToolResult, error) {
		var in struct {
			ShoppingListID int64 `json:"shopping_list_id"`
		}
		_ = decodeArgs(raw, &in)
		n, err := s.app.Shopping.AddMissingProducts(ctx, in.ShoppingListID)
		if err != nil {
			return CallToolResult{}, err
		}
		return structuredOK(fmt.Sprintf("Added %d missing products to shopping list.", n), map[string]any{"added_count": n}), nil
	})

	// 22. create_recipe
	s.addTool(ToolDefinition{
		Name:        "create_recipe",
		Description: "Create a recipe along with its initial ingredients.",
		Annotations: writeSafe,
		InputSchema: objSchema(map[string]any{
			"name":          map[string]any{"type": "string"},
			"description":   map[string]any{"type": "string"},
			"base_servings": map[string]any{"type": "number"},
			"ingredients": map[string]any{
				"type": "array",
				"items": objSchema(map[string]any{
					"product_id": map[string]any{"type": "integer"},
					"amount":     map[string]any{"type": "number"},
					"qu_id":      map[string]any{"type": "integer"},
					"note":       map[string]any{"type": "string"},
				}, "product_id", "amount"),
			},
		}, "name"),
	}, func(ctx context.Context, raw json.RawMessage) (CallToolResult, error) {
		var in struct {
			Name         string                    `json:"name"`
			Description  string                    `json:"description"`
			BaseServings float64                   `json:"base_servings"`
			Ingredients  []recipes.IngredientInput `json:"ingredients"`
		}
		if err := decodeArgs(raw, &in); err != nil {
			return CallToolResult{}, err
		}
		rec, err := s.app.Recipes.Create(ctx, recipes.RecipeInput{
			Name: in.Name, Description: in.Description, BaseServings: in.BaseServings, DesiredServings: in.BaseServings,
		})
		if err != nil {
			return CallToolResult{}, err
		}
		for _, ing := range in.Ingredients {
			if _, err := s.app.Recipes.AddIngredient(ctx, rec.ID, ing); err != nil {
				return CallToolResult{}, err
			}
		}
		det, err := s.app.Recipes.GetDetails(ctx, rec.ID, nil)
		if err != nil {
			return CallToolResult{}, err
		}
		return structuredOK(fmt.Sprintf("Created recipe %q (id=%d) with %d ingredients.", rec.Name, rec.ID, len(det.Ingredients)), det), nil
	})

	// 23. cook_recipe
	s.addTool(ToolDefinition{
		Name:        "cook_recipe",
		Description: "Mark a recipe cooked: removes its ingredients from stock and adds leftover portions if configured. Returns a transaction_id for easy undo.",
		Annotations: writeDestructive,
		InputSchema: objSchema(map[string]any{
			"recipe_id": map[string]any{"type": "integer"},
			"servings":  map[string]any{"type": "number"},
		}, "recipe_id"),
	}, func(ctx context.Context, raw json.RawMessage) (CallToolResult, error) {
		var in struct {
			RecipeID int64    `json:"recipe_id"`
			Servings *float64 `json:"servings"`
		}
		if err := decodeArgs(raw, &in); err != nil {
			return CallToolResult{}, err
		}
		res, err := s.app.Recipes.Cook(ctx, in.RecipeID, in.Servings, nil)
		if err != nil {
			return CallToolResult{}, err
		}
		return structuredOK(fmt.Sprintf("Cooked recipe #%d (%.4g servings): consumed %d ingredients (transaction_id=%s).",
			res.RecipeID, res.Servings, res.ConsumedItems, res.TransactionID), res), nil
	})

	// 24. schedule_meal
	s.addTool(ToolDefinition{
		Name:        "schedule_meal",
		Description: "Schedule a recipe, product, or note on the meal plan for a specific YYYY-MM-DD day.",
		Annotations: writeSafe,
		InputSchema: objSchema(map[string]any{
			"day":             map[string]any{"type": "string", "description": "YYYY-MM-DD"},
			"section_id":      map[string]any{"type": "integer"},
			"entry_type":      map[string]any{"type": "string", "enum": []string{"recipe", "product", "note"}},
			"recipe_id":       map[string]any{"type": "integer"},
			"recipe_servings": map[string]any{"type": "number"},
			"product_id":      map[string]any{"type": "integer"},
			"product_amount":  map[string]any{"type": "number"},
			"note":            map[string]any{"type": "string"},
		}, "day", "entry_type"),
	}, func(ctx context.Context, raw json.RawMessage) (CallToolResult, error) {
		var in mealplan.EntryInput
		if err := decodeArgs(raw, &in); err != nil {
			return CallToolResult{}, err
		}
		e, err := s.app.MealPlan.CreateEntry(ctx, in)
		if err != nil {
			return CallToolResult{}, err
		}
		return structuredOK(fmt.Sprintf("Scheduled %s on %s (entry_id=%d).", e.EntryType, e.Day, e.ID), e), nil
	})

	// 25. remove_meal_entry
	s.addTool(ToolDefinition{
		Name:        "remove_meal_entry",
		Description: "Remove an entry from the meal plan.",
		Annotations: writeDestructive,
		InputSchema: objSchema(map[string]any{"entry_id": map[string]any{"type": "integer"}}, "entry_id"),
	}, func(ctx context.Context, raw json.RawMessage) (CallToolResult, error) {
		var in struct {
			EntryID int64 `json:"entry_id"`
		}
		if err := decodeArgs(raw, &in); err != nil {
			return CallToolResult{}, err
		}
		if err := s.app.MealPlan.DeleteEntry(ctx, in.EntryID); err != nil {
			return CallToolResult{}, err
		}
		return structuredOK(fmt.Sprintf("Deleted meal plan entry #%d.", in.EntryID), map[string]any{"deleted_id": in.EntryID}), nil
	})

	// 26. get_kitchen_analytics
	s.addTool(ToolDefinition{
		Name:        "get_kitchen_analytics",
		Description: "Get kitchen analytics covering grocery spending, food waste, pantry valuation, at-risk stock, store and category breakdowns, price trends, and cooking frequency.",
		Annotations: ro,
		InputSchema: objSchema(map[string]any{
			"period":        map[string]any{"type": "string", "enum": []string{"30d", "90d", "365d", "all"}, "description": "Preset time window (default 30d)"},
			"from":          map[string]any{"type": "string", "description": "Optional custom start date YYYY-MM-DD"},
			"to":            map[string]any{"type": "string", "description": "Optional custom end date YYYY-MM-DD"},
			"due_soon_days": map[string]any{"type": "integer", "description": "Optional lookahead days for at-risk stock"},
		}),
	}, func(ctx context.Context, raw json.RawMessage) (CallToolResult, error) {
		var in struct {
			Period      string `json:"period"`
			From        string `json:"from"`
			To          string `json:"to"`
			DueSoonDays int    `json:"due_soon_days"`
		}
		_ = decodeArgs(raw, &in)
		var fromDate, toDate plaindate.PlainDate
		if in.From != "" {
			parsed, err := plaindate.Parse(in.From)
			if err != nil {
				return CallToolResult{}, domain.InvalidInput("invalid from date: expected YYYY-MM-DD")
			}
			fromDate = parsed
		}
		if in.To != "" {
			parsed, err := plaindate.Parse(in.To)
			if err != nil {
				return CallToolResult{}, domain.InvalidInput("invalid to date: expected YYYY-MM-DD")
			}
			toDate = parsed
		}
		stats, err := s.app.Stock.GetAnalytics(ctx, stock.AnalyticsFilter{
			Period:      in.Period,
			From:        fromDate,
			To:          toDate,
			DueSoonDays: in.DueSoonDays,
		})
		if err != nil {
			return CallToolResult{}, err
		}
		summary := fmt.Sprintf("Kitchen analytics (%s..%s): spend %.2f (%d purchases), waste %.2f (%.1f%% of consumed value, %d spoiled), pantry value %.2f (%.2f at risk), %d recipes cooked.",
			stats.From, stats.To, stats.Summary.TotalSpend, stats.Summary.PurchaseCount,
			stats.Summary.WasteValue, stats.Summary.WasteValueRatePercent, stats.Summary.WasteCount,
			stats.Summary.PantryValue, stats.Summary.AtRiskValue, stats.Summary.RecipesCookedCount)
		return structuredOK(summary, stats), nil
	})
}
