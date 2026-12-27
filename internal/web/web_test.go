package web_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DamiaPoquet/armarito/internal/api"
	"github.com/DamiaPoquet/armarito/internal/app"
	"github.com/DamiaPoquet/armarito/internal/config"
	"github.com/DamiaPoquet/armarito/internal/demo"
	"github.com/DamiaPoquet/armarito/internal/web"
)

func TestAllSSRPagesAndStaticAssetsRenderCleanly(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	cfg := config.Default()
	cfg.DBPath = filepath.Join(dir, "armarito-web.db")
	cfg.MediaDir = filepath.Join(dir, "media")
	cfg.AuthMode = config.AuthDisabled

	a, err := app.New(ctx, cfg)
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	defer a.Close()

	if _, err := demo.SeedIfEmpty(ctx, a); err != nil {
		t.Fatalf("demo seed: %v", err)
	}

	h, err := web.NewHandler(a)
	if err != nil {
		t.Fatalf("web.NewHandler: %v", err)
	}

	routes := []struct {
		path     string
		contains string
	}{
		{"/", "In stock"},
		{"/", `commandfor="more-nav"`},
		{"/?location_id=2", `In stock</span> <strong>4</strong>`},
		{"/products/1", "Printable barcode label"},
		{"/products/4", "Check date · Greek Yogurt"},
		{"/recipes/3/cook", `id="cook-warning"`},
		{"/scan", "<armarito-scanner>"},
		{"/shopping", "In-Store Mode"},
		{"/shopping/1?mode=shop", "shop-mode"},
		{"/recipes", "Spinach Marinara Spaghetti"},
		{"/recipes/2/cook", "Finish cooking and update pantry"},
		{"/meal-plan", "Plan a meal"},
		{"/meal-plan", `name="product_id"`},
		{"/calendar", "/api/v1/calendar/ical?token="},
		{"/analytics", "Spending and waste over time"},
		{"/analytics?period=90d", `aria-current="page">90 days</a>`},
		{"/analytics?period=365d", `aria-current="page">12 months</a>`},
		{"/analytics?period=all", `aria-current="page">All time</a>`},
		{"/catalog", "All products"},
		{"/settings", "Access Keys"},
		{"/settings", `data-strings="true"`},
		{"/static/js/pantry.js?v=4", "initPantry"},
		{"/static/js/scan.js?v=4", "initScan"},
		{"/static/js/barcode1d.js?v=4", "FallbackBarcodeDetector"},
		{"/recipes", "data-ingredients="},
		{"/recipes/2/cook?servings=3", `data-base-qty="375"`},
		{"/", `id="repeat-status"`},
		{"/meal-plan", `class="meal-needs row-between"`},
		{"/shopping", `id="shop-items"`},
		{"/static/art/mark.svg", "<svg"},
		{"/static/css/app.css", "@view-transition"},
		{"/static/js/app.js", "initAccessibleFormValidation"},
		{"/static/sw.js", "armarito-shell-v4"},
		{"/static/manifest.webmanifest", "Armarito"},
	}

	for _, tc := range routes {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("GET %s expected 200, got %d: %s", tc.path, rr.Code, rr.Body.String())
		}
		if !strings.Contains(rr.Body.String(), tc.contains) {
			t.Fatalf("GET %s missing expected content %q", tc.path, tc.contains)
		}
		if strings.Contains(rr.Body.String(), "ZgotmplZ") {
			t.Fatalf("GET %s rendered unexpected html/template safety placeholder ZgotmplZ", tc.path)
		}
	}
}

func TestHomeAssistantIngressSubpathRendering(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	cfg := config.Default()
	cfg.DBPath = filepath.Join(dir, "armarito-ingress.db")
	cfg.MediaDir = filepath.Join(dir, "media")
	cfg.AuthMode = config.AuthLocal

	a, err := app.New(ctx, cfg)
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	defer a.Close()

	if _, err := demo.SeedIfEmpty(ctx, a); err != nil {
		t.Fatalf("demo seed: %v", err)
	}

	h, err := web.NewHandler(a)
	if err != nil {
		t.Fatalf("web.NewHandler: %v", err)
	}
	securedWeb := api.SecurityHeadersMiddleware(h)
	ingressWeb := api.HomeAssistantIngressMiddleware("172.30.32.2", securedWeb)

	prefix := "/api/hassio_ingress/test-token-42"

	// Pages load directly through Home Assistant Ingress with prefixed assets and links.
	checks := []struct {
		path     string
		contains []string
	}{
		{"/", []string{
			`<meta name="armarito-base" content="` + prefix + `">`,
			`href="` + prefix + `/static/css/app.css?v=4"`,
			`src="` + prefix + `/static/js/app.js?v=4"`,
			`href="` + prefix + `/scan"`,
			`action="` + prefix + `/"`,
			`href="` + prefix + `/products/1"`,
			"Maria",
		}},
		{"/calendar", []string{
			prefix + `/api/v1/calendar/ical?token=`,
		}},
		{"/analytics", []string{
			`href="` + prefix + `/analytics?period=90d"`,
			`href="` + prefix + `/products/`,
		}},
		{"/recipes", []string{
			`href="` + prefix + `/recipes/`,
		}},
	}

	for _, tc := range checks {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		req.RemoteAddr = "172.30.32.2:55100"
		req.Header.Set("X-Ingress-Path", prefix+"/")
		req.Header.Set("X-Remote-User-Name", "maria")
		req.Header.Set("X-Remote-User-Display-Name", "Maria")
		rr := httptest.NewRecorder()
		ingressWeb.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("Ingress GET %s expected 200, got %d: %s", tc.path, rr.Code, rr.Body.String())
		}
		body := rr.Body.String()
		for _, want := range tc.contains {
			if !strings.Contains(body, want) {
				t.Fatalf("Ingress GET %s missing %q", tc.path, want)
			}
		}
		if strings.Contains(body, `data-action="logout"`) {
			t.Fatalf("Ingress GET %s should hide Sign out button", tc.path)
		}
		if strings.Contains(body, `rel="manifest"`) {
			t.Fatalf("Ingress GET %s should omit PWA manifest inside Home Assistant sidebar", tc.path)
		}
		if got := rr.Header().Get("X-Frame-Options"); got != "SAMEORIGIN" {
			t.Fatalf("Ingress GET %s X-Frame-Options = %q, want SAMEORIGIN", tc.path, got)
		}
	}

	// Direct web request without Ingress keeps DENY framing and redirects unauthenticated users to /login.
	directReq := httptest.NewRequest(http.MethodGet, "/", nil)
	directRR := httptest.NewRecorder()
	securedWeb.ServeHTTP(directRR, directReq)
	if directRR.Code != http.StatusSeeOther || directRR.Header().Get("Location") != "/login" {
		t.Fatalf("direct unauthenticated GET / expected 303 -> /login, got %d -> %q", directRR.Code, directRR.Header().Get("Location"))
	}
	if got := directRR.Header().Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("direct web X-Frame-Options = %q, want DENY", got)
	}
}

func TestCatalogPrefillsScannedBarcodeAndCalories(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	cfg := config.Default()
	cfg.DBPath = filepath.Join(dir, "armarito-scan-prefill.db")
	cfg.MediaDir = filepath.Join(dir, "media")
	cfg.AuthMode = config.AuthDisabled

	a, err := app.New(ctx, cfg)
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	defer a.Close()

	if _, err := demo.SeedIfEmpty(ctx, a); err != nil {
		t.Fatalf("demo seed: %v", err)
	}
	h, err := web.NewHandler(a)
	if err != nil {
		t.Fatalf("web.NewHandler: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/catalog?new_name=Oat+Milk&new_barcode=0012345678905&new_calories=45.5", nil)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	body := rr.Body.String()
	for _, want := range []string{
		`value="Oat Milk"`,
		`value="0012345678905"`,
		`value="45.5"`,
		`data-redirect="/scan"`,
		`Create Product &amp; Link Barcode`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("catalog prefill response missing %q", want)
		}
	}

	// Invalid calories query falls back safely to 0.
	badReq := httptest.NewRequest(http.MethodGet, "/catalog?new_calories=-20", nil)
	badRR := httptest.NewRecorder()
	h.ServeHTTP(badRR, badReq)
	if badRR.Code != http.StatusOK || !strings.Contains(badRR.Body.String(), `name="calories" type="number" step="any" min="0" value="0"`) {
		t.Fatalf("expected invalid new_calories to fall back to 0")
	}
}

func TestSpanishLocalizationAutoAndSettingOverride(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	cfg := config.Default()
	cfg.DBPath = filepath.Join(dir, "armarito-es.db")
	cfg.MediaDir = filepath.Join(dir, "media")
	cfg.AuthMode = config.AuthDisabled

	a, err := app.New(ctx, cfg)
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	defer a.Close()

	if _, err := demo.SeedIfEmpty(ctx, a); err != nil {
		t.Fatalf("demo seed: %v", err)
	}
	h, err := web.NewHandler(a)
	if err != nil {
		t.Fatalf("web.NewHandler: %v", err)
	}

	// 1. Auto-detect Spanish from Accept-Language across all pages.
	routes := []struct {
		path     string
		contains string
	}{
		{"/", "En despensa"},
		{"/products/1", "Etiqueta imprimible"},
		{"/scan", "Escáner de códigos"},
		{"/shopping", "Modo supermercado"},
		{"/recipes", "Cocinar"},
		{"/recipes/2/cook", "Terminar y descontar"},
		{"/meal-plan", "Planificar comida"},
		{"/calendar", "Calendario de cocina"},
		{"/analytics", "Gasto y desperdicio en el tiempo"},
		{"/catalog", "Todos los productos"},
		{"/settings", "Claves de acceso"},
	}
	for _, tc := range routes {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		req.Header.Set("Accept-Language", "es-ES,es;q=0.9,en;q=0.5")
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("Spanish GET %s expected 200, got %d: %s", tc.path, rr.Code, rr.Body.String())
		}
		body := rr.Body.String()
		if !strings.Contains(body, `<html lang="es">`) {
			t.Fatalf("Spanish GET %s missing lang=\"es\"", tc.path)
		}
		if !strings.Contains(body, tc.contains) {
			t.Fatalf("Spanish GET %s missing %q", tc.path, tc.contains)
		}
		if !strings.Contains(body, `"Deshacer"`) {
			t.Fatalf("Spanish GET %s missing Spanish client i18n JSON", tc.path)
		}
	}

	// 2. Saved household language setting overrides browser header.
	if err := a.Auth.SetSettings(ctx, map[string]string{"language": "es"}); err != nil {
		t.Fatalf("set language=es: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `<html lang="es">`) || !strings.Contains(rr.Body.String(), "Añadir compra") {
		t.Fatalf("expected saved language=es to override en-US header")
	}

	// 3. Switching setting back to "en" overrides Spanish browser header.
	if err := a.Auth.SetSettings(ctx, map[string]string{"language": "en"}); err != nil {
		t.Fatalf("set language=en: %v", err)
	}
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.Header.Set("Accept-Language", "es-ES,es;q=0.9")
	rr2 := httptest.NewRecorder()
	h.ServeHTTP(rr2, req2)
	if rr2.Code != http.StatusOK || !strings.Contains(rr2.Body.String(), `<html lang="en">`) || !strings.Contains(rr2.Body.String(), "Add groceries") {
		t.Fatalf("expected saved language=en to override es-ES header")
	}
}
