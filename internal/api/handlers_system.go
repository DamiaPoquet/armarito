package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"time"

	"github.com/DamiaPoquet/armarito/internal/domain"
	"github.com/DamiaPoquet/armarito/internal/domain/auth"
)

// Version is set at build time (for example from a SemVer Git tag).
var Version = "dev"

func (h *Handler) handleHealthz(w http.ResponseWriter, r *http.Request) {
	if err := h.app.Store.Reader().PingContext(r.Context()); err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{
		"status":       "ok",
		"version":      Version,
		"data_version": h.app.Events.Version(),
	})
}

func (h *Handler) handleSystemInfo(w http.ResponseWriter, r *http.Request) {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	token, _ := h.app.Auth.EnsureCalendarToken(r.Context())
	WriteJSON(w, http.StatusOK, map[string]any{
		"name":               "armarito",
		"version":            Version,
		"go_version":         runtime.Version(),
		"data_version":       h.app.Events.Version(),
		"auth_mode":          h.app.Config.AuthMode,
		"language":           h.app.Auth.GetSetting(r.Context(), "language", h.app.Config.Language),
		"currency":           h.app.Auth.GetSetting(r.Context(), "currency", h.app.Config.Currency),
		"energy_unit":        h.app.Auth.GetSetting(r.Context(), "energy_unit", h.app.Config.EnergyUnit),
		"calendar_ical_path": "/api/v1/calendar/ical?token=" + token,
		"alloc_mb":           float64(m.Alloc) / (1024 * 1024),
	})
}

func (h *Handler) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	kv, err := h.app.Auth.GetAllSettings(r.Context())
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"settings": kv})
}

func (h *Handler) handlePatchSettings(w http.ResponseWriter, r *http.Request) {
	var body map[string]string
	if err := DecodeJSON(r, &body); err != nil {
		WriteError(w, r, err)
		return
	}
	if err := h.app.Auth.SetSettings(r.Context(), body); err != nil {
		WriteError(w, r, err)
		return
	}
	kv, _ := h.app.Auth.GetAllSettings(r.Context())
	WriteJSON(w, http.StatusOK, map[string]any{"settings": kv})
}

func (h *Handler) setSessionCookie(w http.ResponseWriter, r *http.Request, token string, expires time.Time) {
	secure := h.app.Config.SecureCookies || r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	// #nosec G124 -- Secure is enabled automatically over HTTPS and configurable via ARMARITO_SECURE_COOKIES for home-network HTTP installs
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    token,
		Path:     "/",
		Expires:  expires,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secure,
	})
}

func (h *Handler) clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	secure := h.app.Config.SecureCookies || r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	// #nosec G124 -- matches setSessionCookie so sign-out works over both local HTTP and HTTPS
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secure,
	})
}

// --- Auth & Users & API Keys ---
func (h *Handler) handleAuthSetup(w http.ResponseWriter, r *http.Request) {
	has, err := h.app.Auth.HasUsers(r.Context())
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if has {
		WriteError(w, r, domain.Conflict("already_initialized", "Setup Already Completed", "at least one user already exists"))
		return
	}
	var in auth.CreateUserInput
	if err := DecodeJSON(r, &in); err != nil {
		WriteError(w, r, err)
		return
	}
	in.Role = domain.RoleAdmin
	u, err := h.app.Auth.CreateUser(r.Context(), in)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	tok, exp, err := h.app.Auth.CreateSession(r.Context(), u.ID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	h.setSessionCookie(w, r, tok, exp)
	WriteJSON(w, http.StatusCreated, map[string]any{"user": u})
}

func (h *Handler) handleLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := DecodeJSON(r, &body); err != nil {
		WriteError(w, r, err)
		return
	}
	u, err := h.app.Auth.Authenticate(r.Context(), body.Username, body.Password)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	tok, exp, err := h.app.Auth.CreateSession(r.Context(), u.ID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	h.setSessionCookie(w, r, tok, exp)
	WriteJSON(w, http.StatusOK, map[string]any{"user": u})
}

func (h *Handler) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(SessionCookieName); err == nil && c.Value != "" {
		_ = h.app.Auth.DeleteSession(r.Context(), c.Value)
	}
	h.clearSessionCookie(w, r)
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) handleMe(w http.ResponseWriter, r *http.Request) {
	p, ok := PrincipalFromContext(r.Context())
	if !ok {
		WriteError(w, r, domain.Unauthorized("not authenticated"))
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"user": p.User, "readonly": p.ReadOnly})
}

func (h *Handler) requireAdmin(r *http.Request) error {
	p, ok := PrincipalFromContext(r.Context())
	if !ok || p.User.Role != domain.RoleAdmin {
		return domain.Forbidden("admin role required")
	}
	return nil
}

func (h *Handler) handleListUsers(w http.ResponseWriter, r *http.Request) {
	if err := h.requireAdmin(r); err != nil {
		WriteError(w, r, err)
		return
	}
	users, err := h.app.Auth.ListUsers(r.Context())
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"items": users})
}

func (h *Handler) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	if err := h.requireAdmin(r); err != nil {
		WriteError(w, r, err)
		return
	}
	var in auth.CreateUserInput
	if err := DecodeJSON(r, &in); err != nil {
		WriteError(w, r, err)
		return
	}
	u, err := h.app.Auth.CreateUser(r.Context(), in)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusCreated, u)
}

func (h *Handler) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	if err := h.requireAdmin(r); err != nil {
		WriteError(w, r, err)
		return
	}
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var in auth.UpdateUserInput
	if err := DecodeJSON(r, &in); err != nil {
		WriteError(w, r, err)
		return
	}
	u, err := h.app.Auth.UpdateUser(r.Context(), id, in)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, u)
}

func (h *Handler) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	if err := h.requireAdmin(r); err != nil {
		WriteError(w, r, err)
		return
	}
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if err := h.app.Auth.DeleteUser(r.Context(), id); err != nil {
		WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) handleListAPIKeys(w http.ResponseWriter, r *http.Request) {
	p, _ := PrincipalFromContext(r.Context())
	uid := p.User.ID
	if uid == 0 {
		// AuthDisabled mode: list keys for user 1 if present.
		uid = 1
	}
	keys, err := h.app.Auth.ListAPIKeys(r.Context(), uid)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"items": keys})
}

func (h *Handler) handleCreateAPIKey(w http.ResponseWriter, r *http.Request) {
	p, _ := PrincipalFromContext(r.Context())
	var in auth.CreateAPIKeyInput
	if err := DecodeJSON(r, &in); err != nil {
		WriteError(w, r, err)
		return
	}
	in.UserID = p.User.ID
	if in.UserID == 0 {
		// In AuthDisabled mode ensure a backing user exists for FK.
		_, _ = h.app.Auth.EnsureBootstrapAdmin(r.Context(), "admin", "armarito-local-admin")
		if u, err := h.app.Auth.GetUserByUsername(r.Context(), "admin"); err == nil {
			in.UserID = u.ID
		}
	}
	created, err := h.app.Auth.CreateAPIKey(r.Context(), in)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusCreated, created)
}

func (h *Handler) handleDeleteAPIKey(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if err := h.app.Auth.DeleteAPIKey(r.Context(), id); err != nil {
		WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- Media ---
func (h *Handler) handlePutMedia(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	name := r.PathValue("filename")
	defer r.Body.Close()
	etag, mime, err := h.app.Media.Put(bucket, name, r.Body)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusCreated, map[string]any{"bucket": bucket, "filename": name, "mime_type": mime, "etag": etag})
}

func (h *Handler) handleGetMedia(w http.ResponseWriter, r *http.Request) {
	f, err := h.app.Media.Get(r.PathValue("bucket"), r.PathValue("filename"))
	if err != nil {
		WriteError(w, r, err)
		return
	}
	w.Header().Set("ETag", f.ETag)
	w.Header().Set("Cache-Control", "public, max-age=86400")
	if r.Header.Get("If-None-Match") == f.ETag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", f.MIMEType)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(f.Data)
}

func (h *Handler) handleDeleteMedia(w http.ResponseWriter, r *http.Request) {
	if err := h.app.Media.Delete(r.PathValue("bucket"), r.PathValue("filename")); err != nil {
		WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- SSE Live Events ---
func (h *Handler) handleEventsSSE(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		WriteError(w, r, domain.InvalidInput("streaming unsupported"))
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)

	// Send initial version sync frame
	fmt.Fprintf(w, "event: sync\ndata: {\"version\":%d}\n\n", h.app.Events.Version())
	flusher.Flush()

	ch := h.app.Events.Subscribe(r.Context())
	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			_, _ = w.Write([]byte(": keepalive\n\n"))
			flusher.Flush()
		case ev, open := <-ch:
			if !open {
				return
			}
			b, _ := json.Marshal(ev)
			fmt.Fprintf(w, "id: %d\nevent: update\ndata: %s\n\n", ev.Version, b)
			flusher.Flush()
		}
	}
}
