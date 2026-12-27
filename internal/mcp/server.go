package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/DamiaPoquet/armarito/internal/api"
	"github.com/DamiaPoquet/armarito/internal/app"
	"github.com/DamiaPoquet/armarito/internal/domain"
)

type ToolHandler func(ctx context.Context, args json.RawMessage) (CallToolResult, error)
type ResourceHandler func(ctx context.Context, uri string) (ResourceContents, error)
type PromptHandler func(ctx context.Context, args map[string]string) (GetPromptResult, error)

type registeredTool struct {
	def     ToolDefinition
	handler ToolHandler
}

// Server lets AI assistants read and update your Armarito kitchen data directly.
type Server struct {
	app               *app.App
	tools             map[string]registeredTool
	resources         []ResourceDefinition
	resourceTemplates []ResourceTemplateDefinition
	prompts           map[string]PromptDefinition
	promptHandlers    map[string]PromptHandler
}

func NewServer(a *app.App) *Server {
	s := &Server{
		app:            a,
		tools:          make(map[string]registeredTool),
		prompts:        make(map[string]PromptDefinition),
		promptHandlers: make(map[string]PromptHandler),
	}
	s.registerTools()
	s.registerResources()
	s.registerPrompts()
	return s
}

func (s *Server) addTool(def ToolDefinition, fn ToolHandler) {
	s.tools[def.Name] = registeredTool{def: def, handler: fn}
}

func (s *Server) addPrompt(def PromptDefinition, fn PromptHandler) {
	s.prompts[def.Name] = def
	s.promptHandlers[def.Name] = fn
}

// HandleMessage processes a single JSON-RPC 2.0 request or notification.
// Returns nil response for JSON-RPC notifications (requests without id).
func (s *Server) HandleMessage(ctx context.Context, raw []byte, readOnly bool) *RPCResponse {
	var req RPCRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return &RPCResponse{
			JSONRPC: "2.0",
			Error:   &RPCError{Code: ErrCodeParse, Message: "invalid JSON-RPC payload: " + err.Error()},
		}
	}
	if req.JSONRPC != "2.0" || req.Method == "" {
		return &RPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &RPCError{Code: ErrCodeInvalidRequest, Message: "jsonrpc must be '2.0' and method is required"},
		}
	}

	// Notifications carry no ID and expect no JSON-RPC response body.
	isNotification := len(req.ID) == 0 || string(req.ID) == "null"

	switch req.Method {
	case "notifications/initialized", "notifications/cancelled":
		return nil
	case "ping":
		if isNotification {
			return nil
		}
		return &RPCResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}}

	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &params)
		ver := NegotiateVersion(params.ProtocolVersion)
		return &RPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": ver,
				"capabilities": map[string]any{
					"tools":     map[string]any{"listChanged": false},
					"resources": map[string]any{"subscribe": false, "listChanged": false},
					"prompts":   map[string]any{"listChanged": false},
				},
				"serverInfo": map[string]any{
					"name":    "armarito",
					"version": api.Version,
				},
				"instructions": "Armarito tracks your household pantry, shopping lists, recipes, meal plan, and barcodes. Check current stock before making changes; stock updates return a transaction_id that can be undone with undo_stock_transaction.",
			},
		}

	case "tools/list":
		defs := make([]ToolDefinition, 0, len(s.tools))
		for _, t := range s.tools {
			defs = append(defs, t.def)
		}
		sort.Slice(defs, func(i, j int) bool { return defs[i].Name < defs[j].Name })
		return &RPCResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"tools": defs}}

	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil || params.Name == "" {
			return &RPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &RPCError{Code: ErrCodeInvalidParams, Message: "tools/call requires name"},
			}
		}
		t, ok := s.tools[params.Name]
		if !ok {
			return &RPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &RPCError{Code: ErrCodeMethodNotFound, Message: fmt.Sprintf("unknown tool %q", params.Name)},
			}
		}
		isReadOnlyTool := t.def.Annotations != nil && t.def.Annotations.ReadOnlyHint != nil && *t.def.Annotations.ReadOnlyHint
		if readOnly && !isReadOnlyTool {
			return &RPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Result:  toolError(domain.Forbidden("readonly credentials cannot execute mutating tool " + params.Name)),
			}
		}
		res, err := t.handler(ctx, params.Arguments)
		if err != nil {
			return &RPCResponse{JSONRPC: "2.0", ID: req.ID, Result: toolError(err)}
		}
		return &RPCResponse{JSONRPC: "2.0", ID: req.ID, Result: res}

	case "resources/list":
		return &RPCResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"resources": s.resources}}

	case "resources/templates/list":
		return &RPCResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"resourceTemplates": s.resourceTemplates}}

	case "resources/read":
		var params struct {
			URI string `json:"uri"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil || params.URI == "" {
			return &RPCResponse{JSONRPC: "2.0", ID: req.ID, Error: &RPCError{Code: ErrCodeInvalidParams, Message: "resources/read requires uri"}}
		}
		content, err := s.readResource(ctx, params.URI)
		if err != nil {
			return &RPCResponse{JSONRPC: "2.0", ID: req.ID, Error: &RPCError{Code: ErrCodeInvalidParams, Message: err.Error()}}
		}
		return &RPCResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"contents": []ResourceContents{content}}}

	case "prompts/list":
		defs := make([]PromptDefinition, 0, len(s.prompts))
		for _, p := range s.prompts {
			defs = append(defs, p)
		}
		sort.Slice(defs, func(i, j int) bool { return defs[i].Name < defs[j].Name })
		return &RPCResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"prompts": defs}}

	case "prompts/get":
		var params struct {
			Name      string            `json:"name"`
			Arguments map[string]string `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil || params.Name == "" {
			return &RPCResponse{JSONRPC: "2.0", ID: req.ID, Error: &RPCError{Code: ErrCodeInvalidParams, Message: "prompts/get requires name"}}
		}
		fn, ok := s.promptHandlers[params.Name]
		if !ok {
			return &RPCResponse{JSONRPC: "2.0", ID: req.ID, Error: &RPCError{Code: ErrCodeMethodNotFound, Message: fmt.Sprintf("unknown prompt %q", params.Name)}}
		}
		res, err := fn(ctx, params.Arguments)
		if err != nil {
			return &RPCResponse{JSONRPC: "2.0", ID: req.ID, Error: &RPCError{Code: ErrCodeInternal, Message: err.Error()}}
		}
		return &RPCResponse{JSONRPC: "2.0", ID: req.ID, Result: res}

	default:
		if isNotification {
			return nil
		}
		return &RPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &RPCError{Code: ErrCodeMethodNotFound, Message: fmt.Sprintf("unsupported MCP method %q", req.Method)},
		}
	}
}

func structuredOK(summary string, data any) CallToolResult {
	return CallToolResult{
		Content:           []ContentBlock{{Type: "text", Text: summary}},
		StructuredContent: data,
	}
}

func toolError(err error) CallToolResult {
	msg := err.Error()
	var structured map[string]any
	if de, ok := domain.AsError(err); ok {
		msg = fmt.Sprintf("[%s] %s", de.Code, de.Detail)
		structured = map[string]any{"code": de.Code, "detail": de.Detail, "meta": de.Meta}
	} else {
		structured = map[string]any{"error": msg}
	}
	return CallToolResult{
		Content:           []ContentBlock{{Type: "text", Text: msg}},
		StructuredContent: structured,
		IsError:           true,
	}
}

func decodeArgs(raw json.RawMessage, dst any) error {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return domain.InvalidInput("invalid tool arguments: " + err.Error())
	}
	return nil
}
