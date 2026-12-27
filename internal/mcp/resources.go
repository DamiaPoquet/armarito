package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/DamiaPoquet/armarito/internal/domain"
	"github.com/DamiaPoquet/armarito/internal/domain/stock"
	"github.com/DamiaPoquet/armarito/internal/plaindate"
)

func (s *Server) registerResources() {
	s.resources = []ResourceDefinition{
		{
			URI:         "armarito://stock/overview",
			Name:        "Current Stock Overview",
			Description: "All currently stocked products with aggregated amounts, locations, and freshness status.",
			MIMEType:    "application/json",
		},
		{
			URI:         "armarito://stock/volatile",
			Name:        "Volatile Stock Alerts",
			Description: "Expired, overdue, due-soon, and below-min-stock kitchen products.",
			MIMEType:    "application/json",
		},
		{
			URI:         "armarito://shopping-lists",
			Name:        "Shopping Lists",
			Description: "Summary of all household shopping lists.",
			MIMEType:    "application/json",
		},
		{
			URI:         "armarito://recipes/cookable",
			Name:        "Cookable Recipes",
			Description: "Recipes ranked by stock fulfillment and expiring-ingredient usage.",
			MIMEType:    "application/json",
		},
		{
			URI:         "armarito://meal-plan/current-week",
			Name:        "Current Week Meal Plan",
			Description: "7-day meal plan starting today with daily nutrition, cost, and missing ingredients.",
			MIMEType:    "application/json",
		},
		{
			URI:         "armarito://calendar/upcoming",
			Name:        "Upcoming Kitchen Calendar",
			Description: "Next 14 days of stock expiration alerts and planned meals.",
			MIMEType:    "application/json",
		},
		{
			URI:         "armarito://analytics/summary",
			Name:        "Kitchen Analytics (30 Days)",
			Description: "30-day summary of grocery expenses, food waste, current pantry valuation, price trends, and cooking activity.",
			MIMEType:    "application/json",
		},
	}

	s.resourceTemplates = []ResourceTemplateDefinition{
		{
			URITemplate: "armarito://shopping-lists/{id}",
			Name:        "Shopping List Detail",
			Description: "Items currently on shopping list {id}.",
			MIMEType:    "application/json",
		},
	}
}

func (s *Server) readResource(ctx context.Context, uri string) (ResourceContents, error) {
	var data any
	var err error
	today := plaindate.Today()

	switch {
	case uri == "armarito://stock/overview":
		data, err = s.app.Stock.GetOverview(ctx, stock.OverviewFilter{})
	case uri == "armarito://stock/volatile":
		data, err = s.app.Stock.GetVolatile(ctx, 0)
	case uri == "armarito://shopping-lists":
		data, err = s.app.Shopping.ListShoppingLists(ctx)
	case strings.HasPrefix(uri, "armarito://shopping-lists/"):
		idStr := strings.TrimPrefix(uri, "armarito://shopping-lists/")
		id, pErr := strconv.ParseInt(idStr, 10, 64)
		if pErr != nil || id <= 0 {
			return ResourceContents{}, domain.InvalidInput("invalid shopping list URI: " + uri)
		}
		list, lErr := s.app.Shopping.GetShoppingList(ctx, id)
		if lErr != nil {
			return ResourceContents{}, lErr
		}
		items, iErr := s.app.Shopping.ListItems(ctx, id)
		if iErr != nil {
			return ResourceContents{}, iErr
		}
		data = map[string]any{"list": list, "items": items}
	case uri == "armarito://recipes/cookable":
		data, err = s.app.Recipes.ComputeAllFulfillments(ctx, true)
	case uri == "armarito://meal-plan/current-week":
		data, err = s.app.MealPlan.GetRangeSummary(ctx, today, today.AddDays(6))
	case uri == "armarito://calendar/upcoming":
		data, err = s.app.Calendar.ListEvents(ctx, today, today.AddDays(14))
	case uri == "armarito://analytics/summary":
		data, err = s.app.Stock.GetAnalytics(ctx, stock.AnalyticsFilter{Period: "30d"})
	default:
		return ResourceContents{}, domain.NotFound("mcp_resource", uri)
	}
	if err != nil {
		return ResourceContents{}, err
	}
	b, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return ResourceContents{}, err
	}
	return ResourceContents{URI: uri, MIMEType: "application/json", Text: string(b)}, nil
}

func (s *Server) registerPrompts() {
	// 1. what_can_i_cook
	s.addPrompt(PromptDefinition{
		Name:        "what_can_i_cook",
		Description: "Recommend dishes to cook right now prioritizing ingredients that expire soonest to prevent food waste.",
		Arguments: []PromptArgument{
			{Name: "dietary_notes", Description: "Optional preferences (e.g. vegetarian, quick < 30 min)", Required: false},
		},
	}, func(ctx context.Context, args map[string]string) (GetPromptResult, error) {
		vol, _ := s.app.Stock.GetVolatile(ctx, 5)
		recs, _ := s.app.Recipes.ComputeAllFulfillments(ctx, true)
		vb, _ := json.Marshal(vol)
		rb, _ := json.Marshal(recs)
		notes := args["dietary_notes"]
		if notes == "" {
			notes = "None"
		}
		return GetPromptResult{
			Description: "Anti-waste cooking recommendation using live Armarito stock and recipe fulfillment.",
			Messages: []PromptMessage{
				{
					Role: "user",
					Content: ContentBlock{
						Type: "text",
						Text: fmt.Sprintf("Help me decide what to cook next using my Armarito pantry.\nDietary/time notes: %s\n\nPrioritize ingredients expiring or due soonest. Suggest both recipes already in my catalog and creative ideas from available stock.\n\nVolatile Stock:\n%s\n\nRecipe Fulfillment (ranked by expiring usage):\n%s", notes, vb, rb),
					},
				},
			},
		}, nil
	})

	// 2. plan_weekly_meals
	s.addPrompt(PromptDefinition{
		Name:        "plan_weekly_meals",
		Description: "Draft a balanced 7-day meal plan maximizing current pantry stock and minimizing extra groceries.",
		Arguments: []PromptArgument{
			{Name: "start_date", Description: "Week start YYYY-MM-DD (defaults to today)", Required: false},
			{Name: "servings", Description: "Target servings per meal (default 2)", Required: false},
		},
	}, func(ctx context.Context, args map[string]string) (GetPromptResult, error) {
		start := args["start_date"]
		if start == "" {
			start = plaindate.Today().String()
		}
		serv := args["servings"]
		if serv == "" {
			serv = "2"
		}
		ov, _ := s.app.Stock.GetOverview(ctx, stock.OverviewFilter{})
		recs, _ := s.app.Recipes.ComputeAllFulfillments(ctx, true)
		ob, _ := json.Marshal(ov)
		rb, _ := json.Marshal(recs)
		return GetPromptResult{
			Description: "Draft a 7-day Armarito meal plan.",
			Messages: []PromptMessage{{
				Role: "user",
				Content: ContentBlock{
					Type: "text",
					Text: fmt.Sprintf("Draft a 7-day meal plan starting %s for %s servings per meal.\nMaximize ingredients already in stock (especially due_soon items) and minimize shopping. After I confirm the plan, schedule it via schedule_meal and add shortfalls to the shopping list.\n\nCurrent Stock:\n%s\n\nRecipes:\n%s", start, serv, ob, rb),
				},
			}},
		}, nil
	})

	// 3. parse_grocery_receipt
	s.addPrompt(PromptDefinition{
		Name:        "parse_grocery_receipt",
		Description: "Match raw receipt lines to catalog products and prepare confirmed purchase_stock calls.",
		Arguments: []PromptArgument{
			{Name: "receipt_text", Description: "Raw pasted or OCR receipt text", Required: true},
		},
	}, func(ctx context.Context, args map[string]string) (GetPromptResult, error) {
		prods, _ := s.app.Catalog.ListProducts(ctx, false)
		pb, _ := json.Marshal(prods)
		return GetPromptResult{
			Description: "Parse a grocery receipt into structured Armarito purchases.",
			Messages: []PromptMessage{{
				Role: "user",
				Content: ContentBlock{
					Type: "text",
					Text: fmt.Sprintf("Parse the following grocery receipt and match each line item to an existing Armarito product_id (or propose create_product if missing). Show a confirmation table with product, quantity, unit, unit/total price, and estimated best-before date before calling purchase_stock.\n\nReceipt:\n%s\n\nExisting Products:\n%s", args["receipt_text"], pb),
				},
			}},
		}, nil
	})

	// 4. pantry_waste_audit
	s.addPrompt(PromptDefinition{
		Name:        "pantry_waste_audit",
		Description: "Audit expiring lots, overdue stock, and spoil rates to recommend freeze/cook/min-stock adjustments.",
	}, func(ctx context.Context, _ map[string]string) (GetPromptResult, error) {
		vol, _ := s.app.Stock.GetVolatile(ctx, 7)
		vb, _ := json.Marshal(vol)
		return GetPromptResult{
			Description: "Pantry food-waste audit.",
			Messages: []PromptMessage{{
				Role: "user",
				Content: ContentBlock{
					Type: "text",
					Text: fmt.Sprintf("Audit my Armarito pantry for waste risks over the next 7 days. Suggest items to freeze immediately (via transfer_stock), cook first, discard as spoiled (consume_stock with spoiled=true), or lower min_stock_amount.\n\nVolatile Stock:\n%s", vb),
				},
			}},
		}, nil
	})
}
