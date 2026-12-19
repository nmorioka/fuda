package api

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"path"
	"strings"

	"fuda/internal/auth"
	"fuda/internal/domain"
	"fuda/internal/mcpserver"
	"fuda/internal/service"
)

type Server struct {
	kanban          *service.KanbanService
	storage         *service.StorageService
	bus             domain.EventBus
	authenticator   *auth.Authenticator
	mcp             *mcpserver.Server
	allowLocalHuman bool
	addr            string
	staticFS        fs.FS
}

type Options struct {
	Kanban          *service.KanbanService
	Storage         *service.StorageService
	Bus             domain.EventBus
	Authenticator   *auth.Authenticator
	MCP             *mcpserver.Server
	AllowLocalHuman bool
	Addr            string
	StaticFS        fs.FS
}

func NewServer(opts Options) *Server {
	return &Server{
		kanban:          opts.Kanban,
		storage:         opts.Storage,
		bus:             opts.Bus,
		authenticator:   opts.Authenticator,
		mcp:             opts.MCP,
		allowLocalHuman: opts.AllowLocalHuman,
		addr:            opts.Addr,
		staticFS:        opts.StaticFS,
	}
}

func (s *Server) Handler() http.Handler {
	rootMux := http.NewServeMux()

	// Health endpoint (unauthenticated)
	rootMux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	// MCP endpoints (always require valid Bearer API token)
	if s.mcp != nil {
		mcpAuth := auth.RequireTokenMiddleware(s.authenticator)
		rootMux.Handle("/mcp", mcpAuth(s.mcp.StreamableHTTP))
		rootMux.Handle("/mcp/sse", mcpAuth(s.mcp.SSE))
		rootMux.Handle("/mcp/message", mcpAuth(s.mcp.SSE))
	}

	// REST API + SSE hub endpoints
	apiMux := http.NewServeMux()
	apiMux.HandleFunc("GET /api/info", s.handleInfo)
	apiMux.HandleFunc("GET /api/events", s.handleSSE)

	apiMux.HandleFunc("GET /api/boards", s.handleListBoards)
	apiMux.HandleFunc("POST /api/boards", s.handleCreateBoard)
	apiMux.HandleFunc("PUT /api/boards/{id}", s.handleUpdateBoard)
	apiMux.HandleFunc("DELETE /api/boards/{id}", s.handleDeleteBoard)

	apiMux.HandleFunc("GET /api/tasks", s.handleListTasks)
	apiMux.HandleFunc("POST /api/tasks", s.handleCreateTask)
	apiMux.HandleFunc("GET /api/tasks/{id}", s.handleGetTask)
	apiMux.HandleFunc("PUT /api/tasks/{id}", s.handleUpdateTask)
	apiMux.HandleFunc("POST /api/tasks/{id}/move", s.handleMoveTask)
	apiMux.HandleFunc("DELETE /api/tasks/{id}", s.handleDeleteTask)
	apiMux.HandleFunc("POST /api/tasks/{id}/comments", s.handleAddComment)
	apiMux.HandleFunc("POST /api/tasks/{id}/attachments", s.handleAddAttachment)
	apiMux.HandleFunc("DELETE /api/tasks/{id}/attachments/{attachmentId}", s.handleDeleteAttachment)

	apiMux.HandleFunc("GET /api/audit", s.handleListAudit)

	apiMux.HandleFunc("GET /api/storage/stats", s.handleStorageStats)
	apiMux.HandleFunc("GET /api/storage/files", s.handleStorageList)
	apiMux.HandleFunc("GET /api/storage/file", s.handleStorageRead)
	apiMux.HandleFunc("PUT /api/storage/file", s.handleStorageWrite)
	apiMux.HandleFunc("POST /api/storage/upload", s.handleStorageUpload)
	apiMux.HandleFunc("DELETE /api/storage/file", s.handleStorageDelete)

	webAuth := auth.WebAPIMiddleware(s.authenticator, s.allowLocalHuman)
	rootMux.Handle("/api/", webAuth(apiMux))

	// Embedded Web UI SPA
	if s.staticFS != nil {
		rootMux.Handle("/", s.spaHandler(s.staticFS))
	}

	return withCORS(rootMux)
}

func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	host := r.Host
	if host == "" {
		host = s.addr
	}
	baseURL := scheme + "://" + host

	writeJSON(w, http.StatusOK, map[string]any{
		"name":      "fuda",
		"version":   mcpserver.ServerVersion,
		"tenant_id": p.TenantID,
		"actor": map[string]any{
			"name":   p.ActorName,
			"type":   p.ActorType,
			"scopes": p.ScopeList(),
			"boards": p.AllowedBoards,
		},
		"mcp": map[string]string{
			"streamable_http": baseURL + "/mcp",
			"sse":             baseURL + "/mcp/sse",
		},
		"tokens": s.authenticator.Summaries(),
	})
}

func (s *Server) spaHandler(staticFS fs.FS) http.Handler {
	fileServer := http.FileServer(http.FS(staticFS))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cleanPath := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if cleanPath == "" {
			cleanPath = "index.html"
		}
		if f, err := staticFS.Open(cleanPath); err == nil {
			_ = f.Close()
			fileServer.ServeHTTP(w, r)
			return
		}
		// Fallback to index.html for client-side routes.
		data, err := fs.ReadFile(staticFS, "index.html")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	})
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Fuda-Actor, Mcp-Session-Id")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Expose-Headers", "Mcp-Session-Id")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, domain.ErrUnauthorized):
		status = http.StatusUnauthorized
	case errors.Is(err, domain.ErrForbidden):
		status = http.StatusForbidden
	case errors.Is(err, domain.ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, domain.ErrInvalidInput), errors.Is(err, domain.ErrInvalidPath):
		status = http.StatusBadRequest
	case errors.Is(err, domain.ErrQuotaExceeded):
		status = http.StatusRequestEntityTooLarge
	}
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
