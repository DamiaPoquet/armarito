package api

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/DamiaPoquet/armarito/internal/app"
	"github.com/DamiaPoquet/armarito/internal/config"
	"github.com/DamiaPoquet/armarito/internal/domain"
	"github.com/DamiaPoquet/armarito/internal/domain/auth"
)

const SessionCookieName = "armarito_session"

type ctxKey int

const (
	ctxUserKey ctxKey = iota
	ctxReadOnlyKey
	ctxRequestIDKey
)

// Principal represents the authenticated caller attached to request context.
type Principal struct {
	User     domain.User
	ReadOnly bool
}

func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	u, ok := ctx.Value(ctxUserKey).(domain.User)
	if !ok {
		return Principal{}, false
	}
	ro, _ := ctx.Value(ctxReadOnlyKey).(bool)
	return Principal{User: u, ReadOnly: ro}, true
}

func WithPrincipal(ctx context.Context, p Principal) context.Context {
	ctx = context.WithValue(ctx, ctxUserKey, p.User)
	ctx = context.WithValue(ctx, ctxReadOnlyKey, p.ReadOnly)
	return ctx
}

func UserIDPtr(ctx context.Context) *int64 {
	if p, ok := PrincipalFromContext(ctx); ok && p.User.ID > 0 {
		id := p.User.ID
		return &id
	}
	return nil
}

// RecoverMiddleware catches unexpected crashes and returns a clean 500 JSON error.
func RecoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				slog.Error("http panic recovered", "path", r.URL.Path, "panic", rec)
				WriteProblem(w, r, Problem{
					Code:   "internal_panic",
					Title:  "Internal Server Error",
					Status: http.StatusInternalServerError,
					Detail: "an unexpected internal error occurred",
				})
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// RequestIDMiddleware attaches a unique X-Request-Id header and structured access logging.
func RequestIDMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-Id")
		if id == "" {
			b := make([]byte, 8)
			_, _ = rand.Read(b)
			id = hex.EncodeToString(b)
		}
		w.Header().Set("X-Request-Id", id)
		ctx := context.WithValue(r.Context(), ctxRequestIDKey, id)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// SecurityHeadersMiddleware sets baseline browser safety headers.
// Inside Home Assistant's sidebar, same-origin framing is allowed so the panel can load.
func SecurityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		if IsIngressRequest(r.Context()) {
			w.Header().Set("Content-Security-Policy", "frame-ancestors 'self'")
			w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		} else {
			w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
			w.Header().Set("X-Frame-Options", "DENY")
		}
		next.ServeHTTP(w, r)
	})
}

// GzipMiddleware compresses text/JSON/SVG/JS/CSS responses while bypassing SSE streams.
type gzipResponseWriter struct {
	http.ResponseWriter
	gz *gzip.Writer
}

func (g *gzipResponseWriter) Write(b []byte) (int, error) {
	return g.gz.Write(b)
}

func (g *gzipResponseWriter) Flush() {
	_ = g.gz.Flush()
	if f, ok := g.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func GzipMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") ||
			strings.HasSuffix(r.URL.Path, "/events") ||
			strings.HasPrefix(r.URL.Path, "/mcp") {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Add("Vary", "Accept-Encoding")
		w.Header().Set("Content-Encoding", "gzip")
		gz, err := gzip.NewWriterLevel(w, gzip.BestSpeed)
		if err != nil {
			next.ServeHTTP(w, r)
			return
		}
		defer gz.Close()
		next.ServeHTTP(&gzipResponseWriter{ResponseWriter: w, gz: gz}, r)
	})
}

// AuthenticateRequest resolves the caller from Home Assistant sidebar headers, access key, or sign-in cookie.
func AuthenticateRequest(a *app.App, r *http.Request, requiredScope string) (Principal, error) {
	// 1. Bearer access key (for external apps and AI assistants)
	if authz := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(strings.ToLower(authz), "bearer ") {
		rawKey := strings.TrimSpace(authz[7:])
		u, scopes, err := a.Auth.ValidateAPIKey(r.Context(), rawKey, requiredScope)
		if err != nil {
			return Principal{}, err
		}
		ro := u.Role == domain.RoleReadOnly
		for _, sc := range scopes {
			if sc == "readonly" {
				ro = true
			}
		}
		return Principal{User: u, ReadOnly: ro}, nil
	}

	// 2. Verified Home Assistant sidebar session (Home Assistant handles sign-in)
	if IsIngressRequest(r.Context()) {
		return authenticateIngressUser(a, r)
	}

	// 3. Disabled sign-in mode (trusted home network)
	if a.Config.AuthMode == config.AuthDisabled {
		return Principal{
			User: domain.User{ID: 0, Username: "local", DisplayName: "Kitchen", Role: domain.RoleAdmin},
		}, nil
	}

	// 4. Reverse proxy header sign-in
	if a.Config.AuthMode == config.AuthReverseProxy {
		hdr := strings.TrimSpace(r.Header.Get(a.Config.ReverseProxyHeader))
		if hdr == "" {
			return Principal{}, domain.Unauthorized("missing reverse proxy auth header")
		}
		return ensureProxyUser(a, r.Context(), hdr, hdr)
	}

	// 5. Browser sign-in cookie
	if c, err := r.Cookie(SessionCookieName); err == nil && c.Value != "" {
		u, err := a.Auth.ValidateSession(r.Context(), c.Value)
		if err == nil {
			return Principal{User: u, ReadOnly: u.Role == domain.RoleReadOnly}, nil
		}
	}

	return Principal{}, domain.Unauthorized("authentication required")
}

func authenticateIngressUser(a *app.App, r *http.Request) (Principal, error) {
	username := strings.TrimSpace(r.Header.Get("X-Remote-User-Name"))
	displayName := strings.TrimSpace(r.Header.Get("X-Remote-User-Display-Name"))
	if username == "" {
		username = strings.TrimSpace(r.Header.Get("X-Remote-User-Id"))
	}
	if username == "" {
		username = "homeassistant"
		if displayName == "" {
			displayName = "Home Assistant"
		}
	}
	if displayName == "" {
		displayName = username
	}
	return ensureProxyUser(a, r.Context(), username, displayName)
}

func ensureProxyUser(a *app.App, ctx context.Context, username, displayName string) (Principal, error) {
	u, err := a.Auth.GetUserByUsername(ctx, username)
	if err != nil {
		// Create a matching account automatically (the first household account becomes an admin).
		has, _ := a.Auth.HasUsers(ctx)
		role := domain.RoleMember
		if !has {
			role = domain.RoleAdmin
		}
		randPw := make([]byte, 16)
		_, _ = rand.Read(randPw)
		u, err = a.Auth.CreateUser(ctx, auth.CreateUserInput{
			Username:    username,
			DisplayName: displayName,
			Password:    hex.EncodeToString(randPw),
			Role:        role,
		})
		if err != nil {
			// Handle simultaneous first requests for the same username cleanly.
			u, err = a.Auth.GetUserByUsername(ctx, username)
			if err != nil {
				return Principal{}, err
			}
		}
	}
	return Principal{User: u, ReadOnly: u.Role == domain.RoleReadOnly}, nil
}

// APIAuthMiddleware enforces authentication and readonly restrictions on /api/v1 routes.
func APIAuthMiddleware(a *app.App, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Public API routes
		switch r.URL.Path {
		case "/api/v1/healthz", "/api/v1/auth/login", "/api/v1/openapi.json", "/api/v1/docs", "/api/v1/calendar/ical":
			next.ServeHTTP(w, r)
			return
		}
		// Allow initial setup bootstrap if zero users exist and client calls POST /api/v1/auth/setup
		if r.URL.Path == "/api/v1/auth/setup" {
			next.ServeHTTP(w, r)
			return
		}

		p, err := AuthenticateRequest(a, r, "api")
		if err != nil {
			WriteError(w, r, err)
			return
		}
		if p.ReadOnly && r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			WriteError(w, r, domain.Forbidden("readonly credentials cannot perform mutating requests"))
			return
		}
		next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), p)))
	})
}

// IdempotencyMiddleware remembers recent Idempotency-Key requests so retries never apply the same change twice.
type responseRecorder struct {
	http.ResponseWriter
	status int
	buf    bytes.Buffer
}

func (rr *responseRecorder) WriteHeader(code int) {
	rr.status = code
	rr.ResponseWriter.WriteHeader(code)
}

func (rr *responseRecorder) Write(b []byte) (int, error) {
	if rr.status == 0 {
		rr.status = http.StatusOK
	}
	rr.buf.Write(b)
	return rr.ResponseWriter.Write(b)
}

func IdempotencyMiddleware(a *app.App, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
		if key == "" || (r.Method != http.MethodPost && r.Method != http.MethodPut && r.Method != http.MethodPatch && r.Method != http.MethodDelete) {
			next.ServeHTTP(w, r)
			return
		}
		if len(key) > 128 {
			WriteError(w, r, domain.InvalidInput("Idempotency-Key exceeds 128 characters"))
			return
		}

		var bodyBytes []byte
		if r.Body != nil {
			var err error
			bodyBytes, err = io.ReadAll(io.LimitReader(r.Body, maxJSONBodyBytes))
			if err != nil {
				WriteError(w, r, domain.InvalidInput("failed reading request body"))
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(bodyBytes))
		}
		reqHash := sha256.Sum256(bodyBytes)

		// Lookup existing key
		var storedMethod, storedPath, contentType string
		var storedHash, storedBody []byte
		var storedStatus int
		err := a.Store.Reader().QueryRowContext(r.Context(), `
			SELECT method, path, request_hash, status_code, content_type, response_body
			FROM idempotency_keys WHERE key = ?
		`, key).Scan(&storedMethod, &storedPath, &storedHash, &storedStatus, &contentType, &storedBody)
		if err == nil {
			if storedMethod != r.Method || storedPath != r.URL.Path || !bytes.Equal(storedHash, reqHash[:]) {
				WriteError(w, r, domain.Conflict("idempotency_key_conflict", "Idempotency Key Reused with Different Payload", "this Idempotency-Key was already used for a different request"))
				return
			}
			w.Header().Set("Content-Type", contentType)
			w.Header().Set("X-Idempotent-Replay", "true")
			w.WriteHeader(storedStatus)
			_, _ = w.Write(storedBody)
			return
		}
		if !errors.Is(err, sql.ErrNoRows) {
			WriteError(w, r, err)
			return
		}

		// Execute and persist response on 2xx/4xx deterministic status.
		rec := &responseRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)

		if rec.status >= 200 && rec.status < 500 {
			ct := rec.Header().Get("Content-Type")
			if ct == "" {
				ct = "application/json; charset=utf-8"
			}
			_ = a.Store.WithTx(r.Context(), func(tx *sql.Tx) error {
				_, err := tx.ExecContext(r.Context(), `
					INSERT OR IGNORE INTO idempotency_keys (key, method, path, request_hash, status_code, content_type, response_body)
					VALUES (?, ?, ?, ?, ?, ?, ?)
				`, key, r.Method, r.URL.Path, reqHash[:], rec.status, ct, rec.buf.Bytes())
				// Lazily purge keys older than 24h.
				_, _ = tx.ExecContext(r.Context(), `DELETE FROM idempotency_keys WHERE created_at < ?`, time.Now().UTC().Add(-24*time.Hour).Format(time.RFC3339Nano))
				return err
			})
		}
	})
}
