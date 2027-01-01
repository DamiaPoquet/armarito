package mcp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DamiaPoquet/armarito/internal/app"
	"github.com/DamiaPoquet/armarito/internal/config"
	"github.com/DamiaPoquet/armarito/internal/domain"
	"github.com/DamiaPoquet/armarito/internal/domain/auth"
	"github.com/DamiaPoquet/armarito/internal/domain/catalog"
	"github.com/DamiaPoquet/armarito/internal/mcp"
	"github.com/DamiaPoquet/armarito/internal/plaindate"
)

func setupMCPFixture(t *testing.T) (*app.App, *mcp.Server, string, string) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	cfg := config.Default()
	cfg.DBPath = filepath.Join(dir, "armarito-mcp.db")
	cfg.MediaDir = filepath.Join(dir, "media")
	cfg.AuthMode = config.AuthLocal

	a, err := app.New(ctx, cfg)
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	t.Cleanup(func() { _ = a.Close() })

	u, _ := a.Auth.CreateUser(ctx, auth.CreateUserInput{Username: "agent", Password: "agent-password-123", Role: domain.RoleAdmin})
	rwKey, _ := a.Auth.CreateAPIKey(ctx, auth.CreateAPIKeyInput{UserID: u.ID, Name: "RW MCP", Scopes: []string{"mcp"}})
	roKey, _ := a.Auth.CreateAPIKey(ctx, auth.CreateAPIKeyInput{UserID: u.ID, Name: "RO MCP", Scopes: []string{"mcp", "readonly"}})

	pantry, _ := a.Catalog.CreateLocation(ctx, catalog.LocationInput{Name: "Pantry"})
	piece, _ := a.Catalog.CreateQuantityUnit(ctx, catalog.QuantityUnitInput{Name: "Piece", NamePlural: "Pieces"})
	_, _ = a.Catalog.CreateProduct(ctx, catalog.ProductInput{Name: "Avocado", LocationID: pantry.ID, QUIDStock: piece.ID, DefaultBestBeforeDays: 3})

	return a, mcp.NewServer(a), rwKey.Secret, roKey.Secret
}

func TestMCPStreamableHTTPOriginAuthToolsResourcesPrompts(t *testing.T) {
	_, srv, rwKey, roKey := setupMCPFixture(t)
	h := mcp.NewHTTPHandler(srv)

	post := func(body string, key, origin string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("MCP-Protocol-Version", "2026-07-28")
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		return rr
	}

	// 1. Untrusted Origin rejected with 403 (DNS rebinding guard)
	rr := post(`{"jsonrpc":"2.0","id":1,"method":"ping"}`, rwKey, "https://evil.example")
	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on untrusted Origin, got %d", rr.Code)
	}

	// 2. Initialize negotiates protocol version and sets Mcp-Session-Id
	rr = post(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2026-07-28"}}`, rwKey, "http://localhost:3000")
	if rr.Code != http.StatusOK || rr.Header().Get("MCP-Protocol-Version") != "2026-07-28" || rr.Header().Get("Mcp-Session-Id") == "" {
		t.Fatalf("initialize unexpected: code=%d ver=%s sid=%s body=%s", rr.Code, rr.Header().Get("MCP-Protocol-Version"), rr.Header().Get("Mcp-Session-Id"), rr.Body.String())
	}

	// 3. tools/list returns >= 24 tools with annotations
	rr = post(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, rwKey, "")
	var listResp struct {
		Result struct {
			Tools []mcp.ToolDefinition `json:"tools"`
		} `json:"result"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &listResp)
	if len(listResp.Result.Tools) < 24 {
		t.Fatalf("expected >= 24 MCP tools, got %d", len(listResp.Result.Tools))
	}

	// 4. Readonly key blocked from mutating purchase_stock tool
	rr = post(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"purchase_stock","arguments":{"product_id":1,"amount":3}}}`, roKey, "")
	var roResp struct {
		Result mcp.CallToolResult `json:"result"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &roResp)
	if !roResp.Result.IsError {
		t.Fatalf("expected readonly key to be rejected on purchase_stock, got %+v", roResp.Result)
	}

	// 5. RW key executes purchase_stock -> returns structuredContent with transaction_id -> then undo_stock_transaction!
	rr = post(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"purchase_stock","arguments":{"product_id":1,"amount":3}}}`, rwKey, "")
	var purchResp struct {
		Result struct {
			IsError           bool `json:"isError"`
			StructuredContent struct {
				TransactionID string `json:"transaction_id"`
			} `json:"structuredContent"`
		} `json:"result"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &purchResp)
	if purchResp.Result.IsError || purchResp.Result.StructuredContent.TransactionID == "" {
		t.Fatalf("purchase_stock failed: %s", rr.Body.String())
	}

	// 6. Read armarito://stock/volatile & armarito://analytics/summary resources, call get_kitchen_analytics, and get what_can_i_cook prompt
	rr = post(`{"jsonrpc":"2.0","id":5,"method":"resources/read","params":{"uri":"armarito://stock/volatile"}}`, rwKey, "")
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "Avocado") {
		t.Fatalf("volatile resource unexpected: %s", rr.Body.String())
	}
	rr = post(`{"jsonrpc":"2.0","id":51,"method":"resources/read","params":{"uri":"armarito://analytics/summary"}}`, rwKey, "")
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "pantry_lot_count") {
		t.Fatalf("analytics resource unexpected: %s", rr.Body.String())
	}
	rr = post(`{"jsonrpc":"2.0","id":52,"method":"tools/call","params":{"name":"get_kitchen_analytics","arguments":{"period":"30d"}}}`, roKey, "")
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"pantry_lot_count":1`) {
		t.Fatalf("get_kitchen_analytics tool unexpected: %s", rr.Body.String())
	}
	rr = post(`{"jsonrpc":"2.0","id":6,"method":"prompts/get","params":{"name":"what_can_i_cook","arguments":{"dietary_notes":"vegetarian"}}}`, rwKey, "")
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "vegetarian") {
		t.Fatalf("prompt unexpected: %s", rr.Body.String())
	}

	// 7. Undo via MCP tool
	undoReq := `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"undo_stock_transaction","arguments":{"transaction_id":"` + purchResp.Result.StructuredContent.TransactionID + `"}}}`
	rr = post(undoReq, rwKey, "")
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"undone_entries":1`) {
		t.Fatalf("undo_stock_transaction unexpected: %s", rr.Body.String())
	}
}

func TestMCPStdioTransport(t *testing.T) {
	_, srv, _, _ := setupMCPFixture(t)
	in := strings.NewReader(
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25"}}` + "\n" +
			`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n" +
			`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"search_catalog","arguments":{"query":"avoc"}}}` + "\n",
	)
	var out bytes.Buffer
	if err := srv.ServeStdio(context.Background(), in, &out); err != nil {
		t.Fatalf("ServeStdio: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 responses (notification ignored), got %d:\n%s", len(lines), out.String())
	}
	if !strings.Contains(lines[1], "Avocado") {
		t.Fatalf("expected Avocado hit over stdio, got %s", lines[1])
	}
}

func TestMCPToolAnnotationsWireFormat(t *testing.T) {
	_, srv, _, _ := setupMCPFixture(t)
	resp := srv.HandleMessage(context.Background(), []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`), false)
	if resp == nil || resp.Error != nil {
		t.Fatalf("tools/list failed: %+v", resp)
	}
	raw, err := json.Marshal(resp)
	if err != nil {
		t.Fatalf("marshal tools/list response: %v", err)
	}
	var wire struct {
		Result struct {
			Tools []struct {
				Name        string         `json:"name"`
				Annotations map[string]any `json:"annotations"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatalf("unmarshal tools/list wire JSON: %v", err)
	}
	if len(wire.Result.Tools) != 26 {
		t.Fatalf("expected 26 tools, got %d", len(wire.Result.Tools))
	}
	requiredHints := []string{"readOnlyHint", "destructiveHint", "idempotentHint", "openWorldHint"}
	for _, tool := range wire.Result.Tools {
		if tool.Annotations == nil {
			t.Fatalf("tool %q missing annotations object on the wire", tool.Name)
		}
		for _, hint := range requiredHints {
			val, ok := tool.Annotations[hint]
			if !ok {
				t.Errorf("tool %q missing annotation %q", tool.Name, hint)
				continue
			}
			if _, isBool := val.(bool); !isBool {
				t.Errorf("tool %q annotation %q has non-bool type %T (%v)", tool.Name, hint, val, val)
			}
		}
	}
}

func TestMCPAllToolsCoverage(t *testing.T) {
	ctx := context.Background()
	a, srv, _, _ := setupMCPFixture(t)

	freezer, err := a.Catalog.CreateLocation(ctx, catalog.LocationInput{Name: "Freezer", IsFreezer: true})
	if err != nil {
		t.Fatalf("CreateLocation(Freezer): %v", err)
	}

	called := make(map[string]bool)
	callTool := func(name string, args map[string]any) map[string]any {
		t.Helper()
		called[name] = true
		payload, err := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      len(called),
			"method":  "tools/call",
			"params": map[string]any{
				"name":      name,
				"arguments": args,
			},
		})
		if err != nil {
			t.Fatalf("marshal %s request: %v", name, err)
		}
		resp := srv.HandleMessage(ctx, payload, false)
		if resp == nil || resp.Error != nil {
			t.Fatalf("tool %s RPC error: %+v", name, resp)
		}
		res, ok := resp.Result.(mcp.CallToolResult)
		if !ok {
			t.Fatalf("tool %s unexpected result type %T", name, resp.Result)
		}
		if res.IsError {
			t.Fatalf("tool %s returned error: %+v", name, res.Content)
		}
		b, err := json.Marshal(res.StructuredContent)
		if err != nil {
			t.Fatalf("marshal %s structuredContent: %v", name, err)
		}
		var out map[string]any
		_ = json.Unmarshal(b, &out)
		return out
	}

	// 1. create_product (with barcode and min_stock_amount)
	createdProd := callTool("create_product", map[string]any{
		"name":                     "Sourdough Bread",
		"location_id":              1,
		"qu_id_stock":              1,
		"min_stock_amount":         3,
		"default_best_before_days": 4,
		"calories":                 250,
		"barcode":                  "4001234567890",
	})
	breadID := int64(createdProd["id"].(float64))
	if breadID <= 0 {
		t.Fatalf("create_product returned invalid id: %+v", createdProd)
	}

	// 2. search_catalog
	searchOut := callTool("search_catalog", map[string]any{"query": "Sourdough", "limit": 10})
	if prods, ok := searchOut["products"].([]any); !ok || len(prods) == 0 {
		t.Fatalf("search_catalog expected Sourdough match, got %+v", searchOut)
	}

	// 3. resolve_barcode (local lookup, no network)
	bcOut := callTool("resolve_barcode", map[string]any{"code": "4001234567890", "lookup_external": false})
	localBC, _ := bcOut["local"].(map[string]any)
	if localBC["kind"] != "product_barcode" {
		t.Fatalf("resolve_barcode expected product_barcode, got %+v", bcOut)
	}

	// 4. purchase_stock
	purchOut := callTool("purchase_stock", map[string]any{
		"product_id": breadID,
		"amount":     6,
		"price":      3.5,
	})
	purchTxID, _ := purchOut["transaction_id"].(string)
	if purchTxID == "" {
		t.Fatalf("purchase_stock missing transaction_id: %+v", purchOut)
	}

	// 5. get_stock_overview
	ovOut := callTool("get_stock_overview", map[string]any{"query": "Sourdough"})
	if items, ok := ovOut["items"].([]any); !ok || len(items) != 1 {
		t.Fatalf("get_stock_overview expected 1 Sourdough item, got %+v", ovOut)
	}

	// 6. get_volatile_stock
	volOut := callTool("get_volatile_stock", map[string]any{"due_soon_days": 7})
	if due, ok := volOut["due_products"].([]any); !ok || len(due) == 0 {
		t.Fatalf("get_volatile_stock expected due_products, got %+v", volOut)
	}

	// 7. get_product_details
	detOut := callTool("get_product_details", map[string]any{"product_id": breadID})
	if amt, _ := detOut["stock_amount"].(float64); amt != 6 {
		t.Fatalf("get_product_details expected stock_amount=6, got %+v", detOut)
	}

	// 8. open_stock
	openOut := callTool("open_stock", map[string]any{"product_id": breadID, "amount": 1})
	if openOut["transaction_id"] == "" {
		t.Fatalf("open_stock missing transaction_id: %+v", openOut)
	}

	// 9. transfer_stock
	xferOut := callTool("transfer_stock", map[string]any{
		"product_id":       breadID,
		"amount":           2,
		"location_from_id": 1,
		"location_to_id":   freezer.ID,
	})
	if xferOut["transaction_id"] == "" {
		t.Fatalf("transfer_stock missing transaction_id: %+v", xferOut)
	}

	// 10. consume_stock
	consOut := callTool("consume_stock", map[string]any{"product_id": breadID, "amount": 1})
	consTxID, _ := consOut["transaction_id"].(string)
	if consTxID == "" {
		t.Fatalf("consume_stock missing transaction_id: %+v", consOut)
	}

	// 11. undo_stock_transaction (undo the consume so stock returns to 6)
	undoOut := callTool("undo_stock_transaction", map[string]any{"transaction_id": consTxID})
	if undone, _ := undoOut["undone_entries"].(float64); undone < 1 {
		t.Fatalf("undo_stock_transaction expected >=1 undone entries, got %+v", undoOut)
	}

	// 12. inventory_stock (reconcile bread down to 1, below min_stock_amount=3)
	invOut := callTool("inventory_stock", map[string]any{"product_id": breadID, "new_amount": 1})
	if invOut["transaction_id"] == "" {
		t.Fatalf("inventory_stock missing transaction_id: %+v", invOut)
	}

	// 13. list_shopping_lists
	listsOut := callTool("list_shopping_lists", map[string]any{})
	if lists, ok := listsOut["items"].([]any); !ok || len(lists) == 0 {
		t.Fatalf("list_shopping_lists expected default list, got %+v", listsOut)
	}

	// 14. add_to_shopping_list
	addedItem := callTool("add_to_shopping_list", map[string]any{
		"shopping_list_id": 1,
		"note":             "Olive oil",
		"amount":           1,
	})
	itemID := int64(addedItem["id"].(float64))

	// 15. toggle_shopping_item (call twice to verify idempotency)
	toggled := callTool("toggle_shopping_item", map[string]any{
		"shopping_list_id": 1,
		"item_id":          itemID,
		"done":             true,
	})
	if done, _ := toggled["done"].(bool); !done {
		t.Fatalf("toggle_shopping_item expected done=true, got %+v", toggled)
	}
	toggledAgain := callTool("toggle_shopping_item", map[string]any{
		"shopping_list_id": 1,
		"item_id":          itemID,
		"done":             true,
	})
	if done, _ := toggledAgain["done"].(bool); !done {
		t.Fatalf("toggle_shopping_item second call expected done=true, got %+v", toggledAgain)
	}

	// 16. add_missing_to_shopping_list (bread is 1 < min_stock 3; second call adds 0)
	missOut := callTool("add_missing_to_shopping_list", map[string]any{"shopping_list_id": 1})
	if added, _ := missOut["added_count"].(float64); added < 1 {
		t.Fatalf("add_missing_to_shopping_list expected >=1 added product, got %+v", missOut)
	}
	missAgain := callTool("add_missing_to_shopping_list", map[string]any{"shopping_list_id": 1})
	if added, _ := missAgain["added_count"].(float64); added != 0 {
		t.Fatalf("add_missing_to_shopping_list second call expected 0 added, got %+v", missAgain)
	}

	// 17. get_shopping_list
	shopOut := callTool("get_shopping_list", map[string]any{"shopping_list_id": 1})
	if items, ok := shopOut["items"].([]any); !ok || len(items) < 2 {
		t.Fatalf("get_shopping_list expected >=2 items, got %+v", shopOut)
	}

	// 18. create_recipe
	recOut := callTool("create_recipe", map[string]any{
		"name":          "Avocado Toast",
		"description":   "Toast bread and top with sliced avocado",
		"base_servings": 1,
		"ingredients": []map[string]any{
			{"product_id": breadID, "amount": 1},
		},
	})
	recObj, _ := recOut["recipe"].(map[string]any)
	recipeID := int64(recObj["id"].(float64))
	if recipeID <= 0 {
		t.Fatalf("create_recipe returned invalid recipe: %+v", recOut)
	}

	// 19. find_cookable_recipes
	cookableOut := callTool("find_cookable_recipes", map[string]any{
		"only_fulfilled":      true,
		"prioritize_expiring": true,
	})
	if items, ok := cookableOut["items"].([]any); !ok || len(items) != 1 {
		t.Fatalf("find_cookable_recipes expected 1 cookable recipe, got %+v", cookableOut)
	}

	// 20. get_recipe_details
	recDet := callTool("get_recipe_details", map[string]any{"recipe_id": recipeID, "servings": 1})
	if ings, ok := recDet["ingredients"].([]any); !ok || len(ings) != 1 {
		t.Fatalf("get_recipe_details expected 1 ingredient, got %+v", recDet)
	}

	// 21. cook_recipe
	cookedOut := callTool("cook_recipe", map[string]any{"recipe_id": recipeID, "servings": 1})
	if cookedOut["transaction_id"] == "" {
		t.Fatalf("cook_recipe missing transaction_id: %+v", cookedOut)
	}

	// 22. schedule_meal
	today := plaindate.Today().String()
	mealOut := callTool("schedule_meal", map[string]any{
		"day":             today,
		"entry_type":      "recipe",
		"recipe_id":       recipeID,
		"recipe_servings": 1,
	})
	entryID := int64(mealOut["id"].(float64))
	if entryID <= 0 {
		t.Fatalf("schedule_meal returned invalid entry: %+v", mealOut)
	}

	// 23. get_meal_plan
	mpOut := callTool("get_meal_plan", map[string]any{"from": today, "to": today})
	if days, ok := mpOut["days"].([]any); !ok || len(days) != 1 {
		t.Fatalf("get_meal_plan expected 1 day, got %+v", mpOut)
	}

	// 24. get_kitchen_calendar
	calOut := callTool("get_kitchen_calendar", map[string]any{"from": today, "to": plaindate.Today().AddDays(7).String()})
	if items, ok := calOut["items"].([]any); !ok || len(items) == 0 {
		t.Fatalf("get_kitchen_calendar expected >=1 event, got %+v", calOut)
	}

	// 25. remove_meal_entry
	remOut := callTool("remove_meal_entry", map[string]any{"entry_id": entryID})
	if delID, _ := remOut["deleted_id"].(float64); int64(delID) != entryID {
		t.Fatalf("remove_meal_entry expected deleted_id=%d, got %+v", entryID, remOut)
	}

	// 26. get_kitchen_analytics
	anOut := callTool("get_kitchen_analytics", map[string]any{"period": "30d"})
	summary, _ := anOut["summary"].(map[string]any)
	if cooked, _ := summary["recipes_cooked_count"].(float64); cooked < 1 {
		t.Fatalf("get_kitchen_analytics expected recipes_cooked_count>=1, got %+v", anOut)
	}

	// Verify 100% of registered tools were exercised above.
	listResp := srv.HandleMessage(ctx, []byte(`{"jsonrpc":"2.0","id":999,"method":"tools/list"}`), false)
	listMap := listResp.Result.(map[string]any)
	defs := listMap["tools"].([]mcp.ToolDefinition)
	for _, d := range defs {
		if !called[d.Name] {
			t.Errorf("registered MCP tool %q was not exercised by TestMCPAllToolsCoverage", d.Name)
		}
		// Also verify readonly enforcement on every mutating tool.
		if d.Annotations == nil || d.Annotations.ReadOnlyHint == nil || !*d.Annotations.ReadOnlyHint {
			roReq, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      1000,
				"method":  "tools/call",
				"params":  map[string]any{"name": d.Name, "arguments": map[string]any{}},
			})
			roResp := srv.HandleMessage(ctx, roReq, true)
			roRes := roResp.Result.(mcp.CallToolResult)
			if !roRes.IsError {
				t.Errorf("expected readonly session to reject mutating tool %q", d.Name)
			}
		}
	}
}
