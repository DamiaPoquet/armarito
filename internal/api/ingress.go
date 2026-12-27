package api

import (
	"context"
	"net"
	"net/http"
	"strings"
)

const (
	ctxIngressKey ctxKey = iota + 100
	ctxBasePathKey
)

// WithIngressContext marks a request as coming through Home Assistant's sidebar proxy
// and attaches its sanitized sub-path prefix.
func WithIngressContext(ctx context.Context, basePath string) context.Context {
	ctx = context.WithValue(ctx, ctxIngressKey, true)
	ctx = context.WithValue(ctx, ctxBasePathKey, SanitizeBasePath(basePath))
	return ctx
}

// IsIngressRequest reports whether this request came through the verified Home Assistant sidebar port.
func IsIngressRequest(ctx context.Context) bool {
	v, _ := ctx.Value(ctxIngressKey).(bool)
	return v
}

// BasePathFromContext returns the active sub-path prefix (empty when running at the root address).
func BasePathFromContext(ctx context.Context) string {
	v, _ := ctx.Value(ctxBasePathKey).(string)
	return v
}

// SanitizeBasePath cleans a proxy path prefix so it can safely be used in links and redirects.
func SanitizeBasePath(raw string) string {
	p := strings.TrimSpace(raw)
	if p == "" || p == "/" {
		return ""
	}
	// Reject external links, scheme-relative URLs, path traversal, or unsafe characters.
	if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") {
		return ""
	}
	if strings.Contains(p, "://") || strings.Contains(p, "..") || strings.Contains(p, `\`) {
		return ""
	}
	for i := 0; i < len(p); i++ {
		ch := p[i]
		if ch <= 0x20 || ch == 0x7f || ch == '"' || ch == '\'' || ch == '<' || ch == '>' || ch == '?' || ch == '#' {
			return ""
		}
	}
	p = strings.TrimRight(p, "/")
	if p == "" || p == "/" {
		return ""
	}
	return p
}

// HomeAssistantIngressMiddleware restricts the sidebar port to Home Assistant's internal proxy
// and extracts the sidebar sub-path prefix.
func HomeAssistantIngressMiddleware(proxyIP string, next http.Handler) http.Handler {
	allowedIP := net.ParseIP(strings.TrimSpace(proxyIP))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		remoteIP := parseRemoteIP(r.RemoteAddr)
		if !isAllowedIngressClient(remoteIP, allowedIP, r.URL.Path) {
			WriteProblem(w, r, Problem{
				Code:   "ingress_forbidden",
				Title:  "Forbidden",
				Status: http.StatusForbidden,
				Detail: "the Home Assistant sidebar port only accepts connections from Home Assistant",
			})
			return
		}

		prefix := r.Header.Get("X-Ingress-Path")
		if strings.TrimSpace(prefix) == "" {
			prefix = r.Header.Get("X-Forwarded-Prefix")
		}
		ctx := WithIngressContext(r.Context(), prefix)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func parseRemoteIP(remoteAddr string) net.IP {
	host := strings.TrimSpace(remoteAddr)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	return net.ParseIP(host)
}

func isAllowedIngressClient(remoteIP, allowedIP net.IP, path string) bool {
	if remoteIP == nil {
		return false
	}
	if allowedIP != nil && remoteIP.Equal(allowedIP) {
		return true
	}
	// Allow local health checks from inside the container on the health endpoint only.
	if path == "/api/v1/healthz" && remoteIP.IsLoopback() {
		return true
	}
	return false
}
