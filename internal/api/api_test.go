package api_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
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
	kanbanSvc := service.NewKanbanService(dbStore, dbStore, bus, st)
	storageSvc := service.NewStorageService(st, dbStore, dbStore, bus)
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

func TestTaskAttachmentsAndStreamingPreview(t *testing.T) {
	base := t.TempDir()
	dbStore, err := sqlite.Open(filepath.Join(base, "default", "workspace.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer dbStore.Close()

	// Set maxReadBytes small (128 bytes) while quota is 1 MiB to verify streaming bypasses ReadFile cap.
	st, err := storage.NewLocalRootStorage(filepath.Join(base, "default", "storage"), 1024*1024, 128)
	if err != nil {
		t.Fatalf("open storage: %v", err)
	}
	defer st.Close()

	bus := eventbus.NewMemoryBus()
	kanbanSvc := service.NewKanbanService(dbStore, dbStore, bus, st)
	storageSvc := service.NewStorageService(st, dbStore, dbStore, bus)
	authenticator := auth.NewAuthenticator(nil)

	httpAPI := api.NewServer(api.Options{
		Kanban:          kanbanSvc,
		Storage:         storageSvc,
		Bus:             bus,
		Authenticator:   authenticator,
		AllowLocalHuman: true,
		Addr:            "127.0.0.1:0",
	})
	ts := httptest.NewServer(httpAPI.Handler())
	defer ts.Close()

	// 1. Create a task
	resp, err := http.Post(ts.URL+"/api/tasks", "application/json", strings.NewReader(`{"title":"Design review"}`))
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("create task failed: err=%v status=%v", err, resp.StatusCode)
	}
	var task domain.Task
	_ = json.NewDecoder(resp.Body).Decode(&task)
	resp.Body.Close()

	// 2. Upload a >128-byte PDF and an HTML file to the task via multipart/form-data
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	pdfBytes := append([]byte("%PDF-1.4\n"), bytes.Repeat([]byte("A"), 512)...)
	fw1, _ := mw.CreateFormFile("file", "spec.pdf")
	_, _ = fw1.Write(pdfBytes)
	fw2, _ := mw.CreateFormFile("file", "unsafe.html")
	_, _ = fw2.Write([]byte("<script>alert(1)</script>"))
	_ = mw.Close()

	upReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/tasks/"+task.ID+"/attachments", &mpBuf)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upResp, err := http.DefaultClient.Do(upReq)
	if err != nil || upResp.StatusCode != http.StatusCreated {
		t.Fatalf("upload attachments failed: err=%v status=%v", err, upResp.StatusCode)
	}
	var upResult struct {
		Attachments []domain.Attachment `json:"attachments"`
	}
	_ = json.NewDecoder(upResp.Body).Decode(&upResult)
	upResp.Body.Close()
	if len(upResult.Attachments) != 2 {
		t.Fatalf("expected 2 attachments, got %d", len(upResult.Attachments))
	}

	pdfAtt := upResult.Attachments[0]
	htmlAtt := upResult.Attachments[1]

	// 3. Inline preview of PDF streams >maxReadBytes cleanly with inline disposition
	pdfResp, err := http.Get(ts.URL + "/api/storage/file?inline=1&path=" + pdfAtt.FilePath)
	if err != nil || pdfResp.StatusCode != http.StatusOK {
		t.Fatalf("inline PDF preview failed: err=%v status=%v", err, pdfResp.StatusCode)
	}
	gotPDF, _ := io.ReadAll(pdfResp.Body)
	pdfResp.Body.Close()
	if !bytes.Equal(gotPDF, pdfBytes) {
		t.Fatalf("streamed PDF bytes mismatch (got %d bytes)", len(gotPDF))
	}
	if !strings.HasPrefix(pdfResp.Header.Get("Content-Disposition"), "inline;") {
		t.Fatalf("expected inline disposition for PDF, got %q", pdfResp.Header.Get("Content-Disposition"))
	}

	// 4. Inline preview of HTML must force attachment disposition for XSS safety
	htmlResp, err := http.Get(ts.URL + "/api/storage/file?inline=1&path=" + htmlAtt.FilePath)
	if err != nil || htmlResp.StatusCode != http.StatusOK {
		t.Fatalf("HTML fetch failed: err=%v status=%v", err, htmlResp.StatusCode)
	}
	htmlResp.Body.Close()
	if !strings.HasPrefix(htmlResp.Header.Get("Content-Disposition"), "attachment;") {
		t.Fatalf("expected attachment disposition for HTML, got %q", htmlResp.Header.Get("Content-Disposition"))
	}

	// 5. GET task detail returns both attachments
	detailResp, err := http.Get(ts.URL + "/api/tasks/" + task.ID)
	if err != nil || detailResp.StatusCode != http.StatusOK {
		t.Fatalf("get task failed: err=%v status=%v", err, detailResp.StatusCode)
	}
	var detail domain.TaskWithComments
	_ = json.NewDecoder(detailResp.Body).Decode(&detail)
	detailResp.Body.Close()
	if detail.AttachmentCnt != 2 || len(detail.Attachments) != 2 {
		t.Fatalf("expected 2 attachments on task detail, got cnt=%d len=%d", detail.AttachmentCnt, len(detail.Attachments))
	}

	// 6. Delete single attachment removes underlying storage file
	delReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/tasks/"+task.ID+"/attachments/"+htmlAtt.ID, nil)
	delResp, err := http.DefaultClient.Do(delReq)
	if err != nil || delResp.StatusCode != http.StatusOK {
		t.Fatalf("delete attachment failed: err=%v status=%v", err, delResp.StatusCode)
	}
	delResp.Body.Close()
	if _, err := st.ReadFile(context.Background(), domain.DefaultBoardID, htmlAtt.FilePath); err != domain.ErrNotFound {
		t.Fatalf("expected deleted attachment file to be removed from storage, got %v", err)
	}

	// 7. Deleting the task cleans up remaining attached files
	delTaskReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/tasks/"+task.ID, nil)
	delTaskResp, err := http.DefaultClient.Do(delTaskReq)
	if err != nil || delTaskResp.StatusCode != http.StatusOK {
		t.Fatalf("delete task failed: err=%v status=%v", err, delTaskResp.StatusCode)
	}
	delTaskResp.Body.Close()
	if _, _, err := st.OpenFile(context.Background(), domain.DefaultBoardID, pdfAtt.FilePath); err != domain.ErrNotFound {
		t.Fatalf("expected task deletion to clean up attachment file, got %v", err)
	}
}
