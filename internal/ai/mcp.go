package ai

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"sitecraft/internal/data"
	"sitecraft/internal/models"
)

// MCP JSON-RPC 2.0 structures
type jsonRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      interface{}     `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type jsonRPCResponse struct {
	JSONRPC string        `json:"jsonrpc"`
	ID      interface{}   `json:"id"`
	Result  interface{}   `json:"result,omitempty"`
	Error   *jsonRPCError `json:"error,omitempty"`
}

type jsonRPCError struct {
	Code    int         `json:"code"`
	Message string      `json:"message"`
	Data    interface{} `json:"data,omitempty"`
}

type mcpToolDefinition struct {
	Name        string      `json:"name"`
	Description string      `json:"description"`
	InputSchema interface{} `json:"inputSchema"`
}

type mcpResourceDefinition struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description"`
	MimeType    string `json:"mimeType"`
}

type mcpToolCallParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

type mcpContentItem struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type mcpToolCallResult struct {
	Content []mcpContentItem `json:"content"`
	IsError bool             `json:"isError,omitempty"`
}

// MCPMediaItem describes a media library asset exposed to MCP clients.
type MCPMediaItem struct {
	Filename   string `json:"filename"`
	URL        string `json:"url"`
	ThumbURL   string `json:"thumb_url"`
	SizeStr    string `json:"size"`
	Dimensions string `json:"dimensions,omitempty"`
	AltText    string `json:"alt_text,omitempty"`
	UsageCount int    `json:"usage_count"`
}

// MCPServer manages incoming Model Context Protocol connections over SSE and HTTP.
type MCPServer struct {
	repo        *data.Repository
	getProvider func(ctx context.Context) (LLMProvider, error)
	authCheck   func(r *http.Request) bool
	checklistFn func(ctx context.Context, settings models.SiteSettings) interface{}
	mediaLister func(ctx context.Context) []MCPMediaItem
	sessions    sync.Map // sessionId -> chan []byte
	tools       []mcpToolDefinition
	resources   []mcpResourceDefinition
}

// SetAuthCheck registers an authorization predicate checked by HandleSSE and HandleMessage.
func (s *MCPServer) SetAuthCheck(fn func(r *http.Request) bool) {
	s.authCheck = fn
}

// SetChecklistFunc injects launch readiness checklist evaluation without breaking layer isolation.
func (s *MCPServer) SetChecklistFunc(fn func(ctx context.Context, settings models.SiteSettings) interface{}) {
	s.checklistFn = fn
}

// SetMediaLister injects media library listing without breaking layer isolation.
func (s *MCPServer) SetMediaLister(fn func(ctx context.Context) []MCPMediaItem) {
	s.mediaLister = fn
}

func (s *MCPServer) authorize(w http.ResponseWriter, r *http.Request) bool {
	if s.authCheck != nil && !s.authCheck(r) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="sitecraft-mcp"`)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"unauthorized","message":"Valid Bearer token required"}`))
		return false
	}
	return true
}

// NewMCPServer instantiates an MCP Server instance.
func NewMCPServer(repo *data.Repository, getProvider func(ctx context.Context) (LLMProvider, error)) *MCPServer {
	server := &MCPServer{
		repo:        repo,
		getProvider: getProvider,
	}
	server.initTools()
	server.initResources()
	return server
}

// HandleSSE handles incoming SSE stream for MCP clients (Cursor, Claude Desktop, Windsurf, Zed).
func (s *MCPServer) HandleSSE(w http.ResponseWriter, r *http.Request) {
	if !s.authorize(w, r) {
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	sessionID := generateSessionID()
	msgChan := make(chan []byte, 16)
	s.sessions.Store(sessionID, msgChan)
	defer s.sessions.Delete(sessionID)

	endpointURL := fmt.Sprintf("/api/v1/mcp/message?sessionId=%s", sessionID)
	_, _ = fmt.Fprintf(w, "event: endpoint\ndata: %s\n\n", endpointURL)
	flusher.Flush()

	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case msg := <-msgChan:
			_, _ = fmt.Fprintf(w, "event: message\ndata: %s\n\n", string(msg))
			flusher.Flush()
		case <-ticker.C:
			_, _ = fmt.Fprintf(w, ": keepalive\n\n")
			flusher.Flush()
		}
	}
}

// HandleMessage handles incoming JSON-RPC 2.0 messages from MCP clients via POST.
func (s *MCPServer) HandleMessage(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		w.WriteHeader(http.StatusOK)
		return
	}
	if !s.authorize(w, r) {
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			http.Error(w, "Request body too large", http.StatusRequestEntityTooLarge)
			return
		}
		s.writeJSONRPCError(w, nil, -32700, "Parse error: unable to read body")
		return
	}

	var req jsonRPCRequest
	if err := json.Unmarshal(body, &req); err != nil {
		s.writeJSONRPCError(w, nil, -32700, "Parse error: invalid JSON")
		return
	}

	res := s.processRequest(r.Context(), req)
	if res != nil {
		respBytes, _ := json.Marshal(res)
		sessionID := r.URL.Query().Get("sessionId")
		if sessionID != "" {
			if chVal, ok := s.sessions.Load(sessionID); ok {
				ch := chVal.(chan []byte)
				select {
				case ch <- respBytes:
				default:
				}
			}
		}
		_, _ = w.Write(respBytes)
	} else {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *MCPServer) processRequest(ctx context.Context, req jsonRPCRequest) *jsonRPCResponse {
	switch req.Method {
	case "initialize":
		return &jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]interface{}{
				"protocolVersion": "2024-11-05",
				"capabilities": map[string]interface{}{
					"tools": map[string]interface{}{
						"listChanged": false,
					},
					"resources": map[string]interface{}{
						"subscribe":   false,
						"listChanged": false,
					},
				},
				"serverInfo": map[string]interface{}{
					"name":    "sitecraft-mcp",
					"version": "2.0.0",
				},
			},
		}

	case "notifications/initialized":
		return nil

	case "ping":
		return &jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]interface{}{},
		}

	case "tools/list":
		return &jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]interface{}{
				"tools": s.tools,
			},
		}

	case "resources/list":
		return &jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]interface{}{
				"resources": s.resources,
			},
		}

	case "resources/read":
		var params struct {
			URI string `json:"uri"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil || strings.TrimSpace(params.URI) == "" {
			return &jsonRPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &jsonRPCError{Code: -32602, Message: "Invalid params for resources/read"},
			}
		}
		dataObj, err := s.readResource(ctx, strings.TrimSpace(params.URI))
		if err != nil {
			return &jsonRPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &jsonRPCError{Code: -32602, Message: err.Error()},
			}
		}
		textBytes, _ := json.MarshalIndent(dataObj, "", "  ")
		return &jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]interface{}{
				"contents": []map[string]interface{}{
					{
						"uri":      params.URI,
						"mimeType": "application/json",
						"text":     string(textBytes),
					},
				},
			},
		}

	case "tools/call":
		var params mcpToolCallParams
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return &jsonRPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error: &jsonRPCError{
					Code:    -32602,
					Message: "Invalid params for tools/call",
				},
			}
		}

		callRes, err := s.executeTool(ctx, params.Name, params.Arguments)
		if err != nil {
			return &jsonRPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Result: mcpToolCallResult{
					Content: []mcpContentItem{{Type: "text", Text: fmt.Sprintf("Error: %v", err)}},
					IsError: true,
				},
			}
		}

		return &jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  callRes,
		}

	default:
		return &jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error: &jsonRPCError{
				Code:    -32601,
				Message: fmt.Sprintf("Method not found: %s", req.Method),
			},
		}
	}
}

func (s *MCPServer) writeJSONRPCError(w http.ResponseWriter, id interface{}, code int, message string) {
	resp := jsonRPCResponse{
		JSONRPC: "2.0",
		ID:      id,
		Error: &jsonRPCError{
			Code:    code,
			Message: message,
		},
	}
	respBytes, _ := json.Marshal(resp)
	_, _ = w.Write(respBytes)
}

func generateSessionID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
