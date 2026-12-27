package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DamiaPoquet/armarito/internal/api"
	"github.com/DamiaPoquet/armarito/internal/app"
	"github.com/DamiaPoquet/armarito/internal/config"
)

func newTestServer(t *testing.T, authMode config.AuthMode) (*app.App, http.Handler) {
	t.Helper()
	dir := t.TempDir()
	cfg := config.Default()
	cfg.DBPath = filepath.Join(dir, "armarito-api.db")
	cfg.MediaDir = filepath.Join(dir, "media")
	cfg.AuthMode = authMode

	a, err := app.New(context.Background(), cfg)
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	t.Cleanup(func() { _ = a.Close() })
	return a, api.NewHandler(a)
}

func doJSON(t *testing.T, h http.Handler, method, path string, body any, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func TestRESTAuthIdempotencyRFC9457AndOpenAPI(t *testing.T) {
	_, h := newTestServer(t, config.AuthLocal)

	// 1. Public OpenAPI 3.1 + healthz
	rr := doJSON(t, h, "GET", "/api/v1/healthz", nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("healthz expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	rr = doJSON(t, h, "GET", "/api/v1/openapi.json", nil, nil)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"openapi": "3.1.0"`) {
		t.Fatalf("openapi unexpected: %d", rr.Code)
	}

	// 2. Unauthenticated request returns RFC 9457 application/problem+json 401
	rr = doJSON(t, h, "GET", "/api/v1/products", nil, nil)
	if rr.Code != http.StatusUnauthorized || !strings.Contains(rr.Header().Get("Content-Type"), "application/problem+json") {
		t.Fatalf("expected 401 problem+json, got %d ct=%s", rr.Code, rr.Header().Get("Content-Type"))
	}

	// 3. Bootstrap admin via /api/v1/auth/setup -> issues session cookie
	rr = doJSON(t, h, "POST", "/api/v1/auth/setup", map[string]any{
		"username":     "admin",
		"display_name": "Chef Admin",
		"password":     "argon2-kitchen-pass",
	}, nil)
	if rr.Code != http.StatusCreated {
		t.Fatalf("setup expected 201, got %d: %s", rr.Code, rr.Body.String())
	}
	cookies := rr.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("expected session cookie")
	}
	cookieHdr := map[string]string{"Cookie": cookies[0].Name + "=" + cookies[0].Value}

	// 4. Create scoped API key & authenticate via Bearer token
	rr = doJSON(t, h, "POST", "/api/v1/api-keys", map[string]any{"name": "Automation", "scopes": []string{"api", "mcp"}}, cookieHdr)
	if rr.Code != http.StatusCreated {
		t.Fatalf("create api key expected 201, got %d: %s", rr.Code, rr.Body.String())
	}
	var keyResp struct {
		Secret string `json:"secret"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &keyResp)
	authHdr := map[string]string{"Authorization": "Bearer " + keyResp.Secret}

	// 5. Create location, unit, product
	rr = doJSON(t, h, "POST", "/api/v1/locations", map[string]any{"name": "Pantry"}, authHdr)
	if rr.Code != http.StatusCreated {
		t.Fatalf("create location: %d %s", rr.Code, rr.Body.String())
	}
	var loc struct {
		ID int64 `json:"id"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &loc)

	rr = doJSON(t, h, "POST", "/api/v1/quantity-units", map[string]any{"name": "Piece", "name_plural": "Pieces"}, authHdr)
	var qu struct {
		ID int64 `json:"id"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &qu)

	rr = doJSON(t, h, "POST", "/api/v1/products", map[string]any{
		"name": "Sourdough Loaf", "location_id": loc.ID, "qu_id_stock": qu.ID, "default_best_before_days": 4,
	}, authHdr)
	if rr.Code != http.StatusCreated {
		t.Fatalf("create product: %d %s", rr.Code, rr.Body.String())
	}
	var prod struct {
		ID int64 `json:"id"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &prod)

	// 6. Idempotency-Key deduplication on stock purchase
	idemHdr := map[string]string{"Authorization": "Bearer " + keyResp.Secret, "Idempotency-Key": "purch-idem-1"}
	r1 := doJSON(t, h, "POST", "/api/v1/stock/products/1/purchase", map[string]any{"amount": 2}, idemHdr)
	r2 := doJSON(t, h, "POST", "/api/v1/stock/products/1/purchase", map[string]any{"amount": 2}, idemHdr)
	if r1.Code != http.StatusCreated || r2.Code != http.StatusCreated || r2.Header().Get("X-Idempotent-Replay") != "true" {
		t.Fatalf("expected idempotent replay, got r1=%d r2=%d hdr=%s", r1.Code, r2.Code, r2.Header().Get("X-Idempotent-Replay"))
	}
	// Reusing same key with different payload -> 409 Conflict!
	r3 := doJSON(t, h, "POST", "/api/v1/stock/products/1/purchase", map[string]any{"amount": 5}, idemHdr)
	if r3.Code != http.StatusConflict {
		t.Fatalf("expected 409 on mismatched idempotency payload, got %d", r3.Code)
	}

	// Verify stock amount is strictly 2 (not 4)
	detRR := doJSON(t, h, "GET", "/api/v1/stock/products/1", nil, authHdr)
	var det struct {
		StockAmount float64 `json:"stock_amount"`
	}
	_ = json.Unmarshal(detRR.Body.Bytes(), &det)
	if det.StockAmount != 2 {
		t.Fatalf("expected stock_amount=2 after idempotent replay, got %v", det.StockAmount)
	}

	// 7. ETag 304 check on stock overview
	ov1 := doJSON(t, h, "GET", "/api/v1/stock/overview", nil, authHdr)
	etag := ov1.Header().Get("ETag")
	if etag == "" {
		t.Fatal("expected ETag header")
	}
	ov2 := doJSON(t, h, "GET", "/api/v1/stock/overview", nil, map[string]string{
		"Authorization": "Bearer " + keyResp.Secret,
		"If-None-Match": etag,
	})
	if ov2.Code != http.StatusNotModified {
		t.Fatalf("expected 304 Not Modified on matching ETag, got %d", ov2.Code)
	}

	// 8. Kitchen analytics endpoint with ETag and date validation
	an1 := doJSON(t, h, "GET", "/api/v1/stock/analytics?period=30d", nil, authHdr)
	if an1.Code != http.StatusOK || !strings.Contains(an1.Body.String(), `"pantry_lot_count":1`) {
		t.Fatalf("analytics unexpected: code=%d body=%s", an1.Code, an1.Body.String())
	}
	if anETag := an1.Header().Get("ETag"); anETag != "" {
		an2 := doJSON(t, h, "GET", "/api/v1/stock/analytics?period=30d", nil, map[string]string{
			"Authorization": "Bearer " + keyResp.Secret,
			"If-None-Match": anETag,
		})
		if an2.Code != http.StatusNotModified {
			t.Fatalf("expected 304 on analytics ETag, got %d", an2.Code)
		}
	}
	badAn := doJSON(t, h, "GET", "/api/v1/stock/analytics?from=2026-12-30&to=2026-12-01", nil, authHdr)
	if badAn.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for reversed analytics range, got %d", badAn.Code)
	}
}
