package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DamiaPoquet/armarito/internal/api"
	"github.com/DamiaPoquet/armarito/internal/config"
)

func TestSanitizeBasePath(t *testing.T) {
	cases := map[string]string{
		"":                                "",
		"/":                               "",
		"/api/hassio_ingress/abc123/":     "/api/hassio_ingress/abc123",
		"/api/hassio_ingress/tok_1-2.3":   "/api/hassio_ingress/tok_1-2.3",
		"//evil.example":                  "",
		"https://evil.example/path":       "",
		"/api/../secret":                  "",
		`/api/hassio_ingress/bad"quote`:   "",
		"/api/hassio_ingress/bad?query=1": "",
		"relative/path":                   "",
	}
	for in, want := range cases {
		if got := api.SanitizeBasePath(in); got != want {
			t.Fatalf("SanitizeBasePath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestHomeAssistantIngressSecurityAndAutoSignIn(t *testing.T) {
	_, apiHandler := newTestServer(t, config.AuthLocal)
	ingressHandler := api.HomeAssistantIngressMiddleware("172.30.32.2", apiHandler)

	// 1. Untrusted LAN IP is blocked on the sidebar port.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	req.RemoteAddr = "192.168.1.44:51234"
	rr := httptest.NewRecorder()
	ingressHandler.ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("untrusted IP expected 403, got %d: %s", rr.Code, rr.Body.String())
	}

	// 2. Loopback is allowed for health checks, but rejected on normal endpoints.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/healthz", nil)
	req.RemoteAddr = "127.0.0.1:49999"
	rr = httptest.NewRecorder()
	ingressHandler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("loopback healthz expected 200, got %d", rr.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	req.RemoteAddr = "127.0.0.1:49999"
	rr = httptest.NewRecorder()
	ingressHandler.ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("loopback auth/me expected 403, got %d", rr.Code)
	}

	// 3. Trusted Home Assistant proxy signs in user and allows same-origin framing.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	req.RemoteAddr = "172.30.32.2:41200"
	req.Header.Set("X-Ingress-Path", "/api/hassio_ingress/tok123/")
	req.Header.Set("X-Remote-User-Name", "elena")
	req.Header.Set("X-Remote-User-Display-Name", "Elena")
	rr = httptest.NewRecorder()
	ingressHandler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("trusted proxy expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	if got := rr.Header().Get("X-Frame-Options"); got != "SAMEORIGIN" {
		t.Fatalf("ingress X-Frame-Options = %q, want SAMEORIGIN", got)
	}
	if got := rr.Header().Get("Content-Security-Policy"); got != "frame-ancestors 'self'" {
		t.Fatalf("ingress CSP = %q, want frame-ancestors 'self'", got)
	}
	var me struct {
		User struct {
			Username    string `json:"username"`
			DisplayName string `json:"display_name"`
			Role        string `json:"role"`
		} `json:"user"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &me); err != nil {
		t.Fatalf("decode /auth/me: %v", err)
	}
	if me.User.Username != "elena" || me.User.DisplayName != "Elena" || me.User.Role != "admin" {
		t.Fatalf("unexpected auto-provisioned HA user: %+v", me.User)
	}

	// 4. Direct port keeps DENY framing headers and still requires auth.
	directReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	directReq.RemoteAddr = "172.30.32.2:41200"
	directReq.Header.Set("X-Remote-User-Name", "elena")
	directRR := httptest.NewRecorder()
	apiHandler.ServeHTTP(directRR, directReq)
	if directRR.Code != http.StatusUnauthorized {
		t.Fatalf("direct port should still require auth, got %d", directRR.Code)
	}
	if got := directRR.Header().Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("direct X-Frame-Options = %q, want DENY", got)
	}
	if got := directRR.Header().Get("Content-Security-Policy"); got != "frame-ancestors 'none'" {
		t.Fatalf("direct CSP = %q, want frame-ancestors 'none'", got)
	}
}
