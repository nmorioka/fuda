package mcpserver_test

import (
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
)

func setupTestServer(t *testing.T) (*httptest.Server, *sqlite.Store, *eventbus.MemoryBus) {
	t.Helper()
	base := t.TempDir()
	dbStore, err := sqlite.Open(filepath.Join(base, "default", "workspace.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = dbStore.Close() })

	st, err := storage.NewLocalRootStorage(filepath.Join(base, "default", "storage"), 1024*1024, 1024*1024)
	if err != nil {
		t.Fatalf("open storage: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	bus := eventbus.NewMemoryBus()
	kanbanSvc := service.NewKanbanService(dbStore, dbStore, bus, st)
	storageSvc := service.NewStorageService(st, dbStore, dbStore, bus)

	authenticator := auth.NewAuthenticator([]auth.TokenRecord{
		{
			Token:     "tok-full",
			Name:      "claude-agent",
			ActorType: domain.ActorAgent,
			TenantID:  auth.DefaultTenantID,
			Scopes:    auth.AllScopes,
		},
		{
			Token:     "tok-readonly",
			Name:      "readonly-agent",
			ActorType: domain.ActorAgent,
			TenantID:  auth.DefaultTenantID,
			Scopes:    []auth.Scope{auth.ScopeKanbanRead, auth.ScopeStorageRead},
		},
		{
			Token:     "tok-project-a",
			Name:      "project-a-token",
			ActorType: domain.ActorAgent,
			TenantID:  auth.DefaultTenantID,
			Scopes:    auth.AllScopes,
			Boards:    []string{"project-a"},
		},
	})

	mcpSrv := mcpserver.New(kanbanSvc, storageSvc)
	httpAPI := api.NewServer(api.Options{
		Kanban:          kanbanSvc,
		Storage:         storageSvc,
		Bus:             bus,
		Authenticator:   authenticator,
		MCP:             mcpSrv,
		AllowLocalHuman: true,
		Addr:            "127.0.0.1:0",
	})

	ts := httptest.NewServer(httpAPI.Handler())
	t.Cleanup(ts.Close)
	return ts, dbStore, bus
}

func callMCPTool(t *testing.T, url, token, toolName string, args map[string]any) (int, map[string]any) {
	t.Helper()
	payload := map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      toolName,
			"arguments": args,
		},
	}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequest(http.MethodPost, url+"/mcp", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do request: %v", err)
	}
	defer resp.Body.Close()

	var decoded map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&decoded)
	return resp.StatusCode, decoded
}

func TestMCPAuthScopesAndRealtimeBroadcast(t *testing.T) {
	ts, dbStore, bus := setupTestServer(t)

	// Subscribe to EventBus to verify mutating MCP tools broadcast updates.
	subCtx := auth.WithPrincipal(context.Background(), auth.LocalHumanPrincipal("Human"))
	eventsCh, unsubscribe := bus.Subscribe(subCtx)
	defer unsubscribe()

	// 1. Missing token must be rejected with 401
	code, _ := callMCPTool(t, ts.URL, "", "kanban_list_tasks", map[string]any{})
	if code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", code)
	}

	// 2. Read-only agent cannot call kanban_create_task
	code, res := callMCPTool(t, ts.URL, "tok-readonly", "kanban_create_task", map[string]any{
		"title": "Should fail",
	})
	if code != http.StatusOK {
		t.Fatalf("expected 200 JSON-RPC response, got %d", code)
	}
	resultMap, _ := res["result"].(map[string]any)
	if isErr, _ := resultMap["isError"].(bool); !isErr {
		t.Fatalf("expected tool error for missing scope, got %+v", res)
	}

	// 3. Full-scoped agent creates a task via MCP
	code, res = callMCPTool(t, ts.URL, "tok-full", "kanban_create_task", map[string]any{
		"title":       "Agent Task",
		"description": "Created via MCP",
		"priority":    "high",
	})
	if code != http.StatusOK {
		t.Fatalf("expected 200, got %d", code)
	}
	resultMap, _ = res["result"].(map[string]any)
	if isErr, _ := resultMap["isError"].(bool); isErr {
		t.Fatalf("unexpected tool error: %+v", res)
	}

	// Verify real-time event was published
	select {
	case evt := <-eventsCh:
		if evt.Type != "task.created" || evt.ActorType != domain.ActorAgent || evt.ActorName != "claude-agent" {
			t.Fatalf("unexpected event: %+v", evt)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for SSE EventBus notification")
	}

	// Extract task ID from returned JSON text
	contentArr := resultMap["content"].([]any)
	text := contentArr[0].(map[string]any)["text"].(string)
	var createdTask domain.Task
	if err := json.Unmarshal([]byte(text), &createdTask); err != nil {
		t.Fatalf("unmarshal task text: %v (%s)", err, text)
	}

	// 4. Move task and add comment via MCP
	_, res = callMCPTool(t, ts.URL, "tok-full", "kanban_move_task", map[string]any{
		"task_id": createdTask.ID,
		"status":  "review",
	})
	if isErr, _ := res["result"].(map[string]any)["isError"].(bool); isErr {
		t.Fatalf("move task failed: %+v", res)
	}

	_, res = callMCPTool(t, ts.URL, "tok-full", "kanban_add_comment", map[string]any{
		"task_id": createdTask.ID,
		"content": "Ready for human review",
	})
	if isErr, _ := res["result"].(map[string]any)["isError"].(bool); isErr {
		t.Fatalf("add comment failed: %+v", res)
	}

	// 5. Write and read file via MCP storage tools
	_, res = callMCPTool(t, ts.URL, "tok-full", "storage_write_file", map[string]any{
		"path":    "reports/summary.md",
		"content": "# Report\nAll checks passed.",
	})
	if isErr, _ := res["result"].(map[string]any)["isError"].(bool); isErr {
		t.Fatalf("write file failed: %+v", res)
	}

	// Read-only agent can read the written file
	_, res = callMCPTool(t, ts.URL, "tok-readonly", "storage_read_file", map[string]any{
		"path": "reports/summary.md",
	})
	readText := res["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(readText, "All checks passed.") {
		t.Fatalf("unexpected file content: %q", readText)
	}

	// 6. Verify audit trail recorded all 4 agent actions
	logs, err := dbStore.List(context.Background(), domain.AuditFilter{ActorType: domain.ActorAgent})
	if err != nil {
		t.Fatalf("list audit logs: %v", err)
	}
	if len(logs) != 4 {
		t.Fatalf("expected 4 agent audit logs, got %d", len(logs))
	}
}

func TestMCPProjectScopedBoardTokenIsolation(t *testing.T) {
	ts, _, _ := setupTestServer(t)

	// 1. Admin token creates board "project-a" via MCP
	_, res := callMCPTool(t, ts.URL, "tok-full", "kanban_create_board", map[string]any{
		"id":   "project-a",
		"name": "Project A",
	})
	if isErr, _ := res["result"].(map[string]any)["isError"].(bool); isErr {
		t.Fatalf("create board failed: %+v", res)
	}

	// Create a task and file on default board (should be invisible to project-a token)
	_, res = callMCPTool(t, ts.URL, "tok-full", "kanban_create_task", map[string]any{
		"board_id": "default",
		"title":    "Default Board Secret Task",
	})
	defaultTaskText := res["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	var defaultTask domain.Task
	_ = json.Unmarshal([]byte(defaultTaskText), &defaultTask)

	_, _ = callMCPTool(t, ts.URL, "tok-full", "storage_write_file", map[string]any{
		"board_id": "default",
		"path":     "secret.md",
		"content":  "default board secret",
	})

	// 2. Project-a token calling kanban_list_boards only sees project-a
	_, res = callMCPTool(t, ts.URL, "tok-project-a", "kanban_list_boards", map[string]any{})
	boardsText := res["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(boardsText, `"project-a"`) || strings.Contains(boardsText, `"default"`) {
		t.Fatalf("expected only project-a in list_boards, got: %s", boardsText)
	}

	// 3. Project-a token omitting board_id automatically creates task & file inside project-a
	_, res = callMCPTool(t, ts.URL, "tok-project-a", "kanban_create_task", map[string]any{
		"title": "Project A Task",
	})
	if isErr, _ := res["result"].(map[string]any)["isError"].(bool); isErr {
		t.Fatalf("project-a create task failed: %+v", res)
	}
	paTaskText := res["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	var paTask domain.Task
	_ = json.Unmarshal([]byte(paTaskText), &paTask)
	if paTask.BoardID != "project-a" {
		t.Fatalf("expected task board_id=project-a, got %q", paTask.BoardID)
	}

	_, res = callMCPTool(t, ts.URL, "tok-project-a", "storage_write_file", map[string]any{
		"path":    "notes.md",
		"content": "project a notes",
	})
	if isErr, _ := res["result"].(map[string]any)["isError"].(bool); isErr {
		t.Fatalf("project-a write file failed: %+v", res)
	}

	// 4. Project-a token is forbidden from accessing default board tasks, files, or creating boards
	_, res = callMCPTool(t, ts.URL, "tok-project-a", "kanban_list_tasks", map[string]any{"board_id": "default"})
	if isErr, _ := res["result"].(map[string]any)["isError"].(bool); !isErr {
		t.Fatalf("expected forbidden error for default board list_tasks, got %+v", res)
	}

	_, res = callMCPTool(t, ts.URL, "tok-project-a", "kanban_get_task", map[string]any{"task_id": defaultTask.ID})
	if isErr, _ := res["result"].(map[string]any)["isError"].(bool); !isErr {
		t.Fatalf("expected forbidden error for default board get_task, got %+v", res)
	}

	_, res = callMCPTool(t, ts.URL, "tok-project-a", "storage_read_file", map[string]any{
		"board_id": "default",
		"path":     "secret.md",
	})
	if isErr, _ := res["result"].(map[string]any)["isError"].(bool); !isErr {
		t.Fatalf("expected forbidden error for default board storage_read_file, got %+v", res)
	}

	_, res = callMCPTool(t, ts.URL, "tok-project-a", "kanban_create_board", map[string]any{"name": "Sneaky"})
	if isErr, _ := res["result"].(map[string]any)["isError"].(bool); !isErr {
		t.Fatalf("expected forbidden error for board-restricted create_board, got %+v", res)
	}
}
