package mcp

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/DamiaPoquet/armarito/internal/api"
)

const maxMCPPayloadBytes = 4 << 20 // 4 MiB

// HTTPHandler serves assistant requests at /mcp, checking allowed origins and access keys.
type HTTPHandler struct {
	srv      *Server
	mu       sync.RWMutex
	sessions map[string]string // sessionID -> negotiated protocol version
}

func NewHTTPHandler(srv *Server) *HTTPHandler {
	return &HTTPHandler{
		srv:      srv,
		sessions: make(map[string]string),
	}
}

func (h *HTTPHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// 1. Reject requests from untrusted browser origins.
	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
		if !h.isOriginAllowed(origin, r.Host) {
			api.WriteProblem(w, r, api.Problem{
				Code:   "origin_not_allowed",
				Title:  "Origin Not Allowed",
				Status: http.StatusForbidden,
				Detail: "cross-origin MCP request rejected by Origin validation",
			})
			return
		}
	}

	// 2. Authenticate via Bearer key (requiring mcp scope), session, or AuthDisabled.
	principal, err := api.AuthenticateRequest(h.srv.app, r, "mcp")
	if err != nil {
		api.WriteError(w, r, err)
		return
	}

	switch r.Method {
	case http.MethodDelete:
		if sid := strings.TrimSpace(r.Header.Get("Mcp-Session-Id")); sid != "" {
			h.mu.Lock()
			delete(h.sessions, sid)
			h.mu.Unlock()
		}
		w.WriteHeader(http.StatusNoContent)
		return

	case http.MethodPost:
		defer r.Body.Close()
		body, err := io.ReadAll(io.LimitReader(r.Body, maxMCPPayloadBytes))
		if err != nil {
			api.WriteProblem(w, r, api.Problem{
				Code:   "read_error",
				Title:  "Bad Request",
				Status: http.StatusBadRequest,
				Detail: err.Error(),
			})
			return
		}

		// Inspect method to issue Mcp-Session-Id on initialize for stateful clients.
		var probe struct {
			Method string `json:"method"`
			Params struct {
				ProtocolVersion string `json:"protocolVersion"`
			} `json:"params"`
		}
		_ = json.Unmarshal(body, &probe)

		protoVer := strings.TrimSpace(r.Header.Get("MCP-Protocol-Version"))
		if protoVer == "" {
			protoVer = NegotiateVersion(probe.Params.ProtocolVersion)
		} else {
			protoVer = NegotiateVersion(protoVer)
		}

		ctx := api.WithPrincipal(r.Context(), principal)
		resp := h.srv.HandleMessage(ctx, body, principal.ReadOnly)
		w.Header().Set("MCP-Protocol-Version", protoVer)

		if probe.Method == "initialize" {
			b := make([]byte, 16)
			_, _ = rand.Read(b)
			sid := "mcps_" + hex.EncodeToString(b)
			h.mu.Lock()
			h.sessions[sid] = protoVer
			h.mu.Unlock()
			w.Header().Set("Mcp-Session-Id", sid)
		} else if sid := strings.TrimSpace(r.Header.Get("Mcp-Session-Id")); sid != "" {
			w.Header().Set("Mcp-Session-Id", sid)
		}

		if resp == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		enc := json.NewEncoder(w)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(resp)

	default:
		w.Header().Set("Allow", "POST, DELETE")
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (h *HTTPHandler) isOriginAllowed(origin, reqHost string) bool {
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || host == "127.0.0.1" || host == "::1" {
		return true
	}
	if strings.EqualFold(u.Host, reqHost) {
		return true
	}
	for _, allowed := range h.srv.app.Config.AllowedOrigins {
		if strings.EqualFold(strings.TrimRight(allowed, "/"), strings.TrimRight(origin, "/")) {
			return true
		}
	}
	return false
}

// ServeStdio runs newline-delimited JSON-RPC 2.0 MCP transport over in/out streams.
func (s *Server) ServeStdio(ctx context.Context, in io.Reader, out io.Writer) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 64*1024), maxMCPPayloadBytes)
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)

	for scanner.Scan() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		resp := s.HandleMessage(ctx, []byte(line), false)
		if resp == nil {
			continue
		}
		if err := enc.Encode(resp); err != nil {
			return err
		}
	}
	return scanner.Err()
}
