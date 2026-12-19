package api_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fuda/internal/api"
	"fuda/internal/auth"
	"fuda/internal/domain"
	"fuda/internal/eventbus"
	"fuda/internal/mcpserver"
	"fuda/internal/service"
	"fuda/internal/storage"
	"fuda/internal/store/sqlite"
	"fuda/web"
)

func TestRESTAPIAndSSEAndEmbeddedUI(t *testing.T) {
	base := t.TempDir()
	dbStore, err := sqlite.Open(filepath.Join(base, "default", "workspace.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer dbStore.Close()

	st, err := storage.NewLocalRootStorage(filepath.Join(base, "default", "storage"), 1024*1024, 1024*1024)
	if err != nil {
		t.Fatalf("open storage: %v", err)
	}
	defer st.Close()

	bus := eventbus.NewMemoryBus()
	kanbanSvc := service.NewKanbanService(dbStore, dbStore, bus)
	storageSvc := service.NewStorageService(st, dbStore, bus)
	authenticator := auth.NewAuthenticator([]auth.TokenRecord{
		{
			Token:     "agent-token",
			Name:      "codex-agent",
			ActorType: domain.ActorAgent,
			TenantID:  auth.DefaultTenantID,
			Scopes:    auth.AllScopes,
		},
	})
	mcpSrv := mcpserver.New(kanbanSvc, storageSvc)
	staticFS, err := web.DistFS()
	if err != nil {
		t.Fatalf("load embedded dist: %v", err)
	}

	httpAPI := api.NewServer(api.Options{
		Kanban:          kanbanSvc,
		Storage:         storageSvc,
		Bus:             bus,
		Authenticator:   authenticator,
		MCP:             mcpSrv,
		AllowLocalHuman: true,
		Addr:            "127.0.0.1:0",
		StaticFS:        staticFS,
	})
	ts := httptest.NewServer(httpAPI.Handler())
	defer ts.Close()

	// 1. Embedded Web UI serves index.html
	resp, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(resp.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("expected HTML index page, got status=%d ct=%s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}

	// 2. Connect SSE stream and verify live event delivery
	sseCtx, sseCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer sseCancel()
	sseReq, _ := http.NewRequestWithContext(sseCtx, http.MethodGet, ts.URL+"/api/events", nil)
	sseResp, err := http.DefaultClient.Do(sseReq)
	if err != nil {
		t.Fatalf("GET /api/events: %v", err)
	}
	defer sseResp.Body.Close()

	scanner := bufio.NewScanner(sseResp.Body)
	gotConnected := false
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "event: connected") {
			gotConnected = true
			break
		}
	}
	if !gotConnected {
		t.Fatalf("did not receive SSE connected event")
	}

	// 3. Create task as Human via REST API
	createBody := bytes.NewBufferString(`{"title":"Human task","priority":"medium"}`)
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/tasks", createBody)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Fuda-Actor", "Naoki")
	postResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST /api/tasks: %v", err)
	}
	defer postResp.Body.Close()
	if postResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 Created, got %d", postResp.StatusCode)
	}
	var task domain.Task
	if err := json.NewDecoder(postResp.Body).Decode(&task); err != nil {
		t.Fatalf("decode task: %v", err)
	}
	if task.CreatorType != domain.ActorHuman || task.CreatedBy != "Naoki" {
		t.Fatalf("expected human creator Naoki, got %+v", task)
	}

	// 4. Verify SSE stream receives the update event
	gotUpdate := false
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "data: ") && strings.Contains(line, `"task.created"`) {
			gotUpdate = true
			break
		}
	}
	if !gotUpdate {
		t.Fatalf("did not receive task.created over SSE stream")
	}
}
