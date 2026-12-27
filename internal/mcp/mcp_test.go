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
