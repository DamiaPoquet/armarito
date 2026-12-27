package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealthURLFromAddrAndProbe(t *testing.T) {
	cases := map[string]string{
		"0.0.0.0:8080":   "http://127.0.0.1:8080/api/v1/healthz",
		":9090":          "http://127.0.0.1:9090/api/v1/healthz",
		"[::]:8080":      "http://127.0.0.1:8080/api/v1/healthz",
		"127.0.0.1:8123": "http://127.0.0.1:8123/api/v1/healthz",
	}
	for in, want := range cases {
		if got := healthURLFromAddr(in); got != want {
			t.Fatalf("healthURLFromAddr(%q) = %q, want %q", in, got, want)
		}
	}

	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer okSrv.Close()
	if err := runHealthcheck([]string{"--url", okSrv.URL}); err != nil {
		t.Fatalf("expected healthy probe to pass: %v", err)
	}

	badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer badSrv.Close()
	if err := runHealthcheck([]string{"--url", badSrv.URL}); err == nil {
		t.Fatal("expected 503 probe to fail")
	}
}
