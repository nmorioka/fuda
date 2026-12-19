package sqlite_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"fuda/internal/domain"
	"fuda/internal/store/sqlite"
)

func TestSQLiteKanbanAndAudit(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "default", "workspace.db")

	store, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer store.Close()

	now := time.Now().UTC()
	task := &domain.Task{
		ID:          "task-1",
		Title:       "Design sandbox storage",
		Description: "Use Go 1.24 os.Root",
		Status:      domain.StatusTodo,
		Priority:    domain.PriorityHigh,
		Assignee:    "claude-agent",
		CreatedBy:   "Human",
		CreatorType: domain.ActorHuman,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := store.CreateTask(ctx, task); err != nil {
		t.Fatalf("CreateTask failed: %v", err)
	}

	comment := &domain.Comment{
		ID:         "comment-1",
		TaskID:     task.ID,
		AuthorType: domain.ActorAgent,
		AuthorName: "claude-agent",
		Content:    "Starting implementation now.",
		CreatedAt:  now,
	}
	if err := store.AddComment(ctx, comment); err != nil {
		t.Fatalf("AddComment failed: %v", err)
	}

	moved, err := store.MoveTask(ctx, task.ID, domain.StatusProgress, 1)
	if err != nil {
		t.Fatalf("MoveTask failed: %v", err)
	}
	if moved.Status != domain.StatusProgress {
		t.Fatalf("expected status progress, got %s", moved.Status)
	}

	fetched, err := store.GetTask(ctx, task.ID)
	if err != nil {
		t.Fatalf("GetTask failed: %v", err)
	}
	if len(fetched.Comments) != 1 || fetched.Comments[0].AuthorType != domain.ActorAgent {
		t.Fatalf("unexpected comments: %+v", fetched.Comments)
	}

	list, err := store.ListTasks(ctx, domain.DefaultBoardID, domain.StatusProgress)
	if err != nil {
		t.Fatalf("ListTasks failed: %v", err)
	}
	if len(list) != 1 || list[0].CommentCnt != 1 {
		t.Fatalf("unexpected task list: %+v", list)
	}

	// Create second board and verify task isolation
	board2 := &domain.Board{
		ID:        "project-b",
		Name:      "Project B",
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := store.CreateBoard(ctx, board2); err != nil {
		t.Fatalf("CreateBoard failed: %v", err)
	}
	b2Tasks, err := store.ListTasks(ctx, "project-b", "")
	if err != nil || len(b2Tasks) != 0 {
		t.Fatalf("expected 0 tasks in project-b, got %d (err=%v)", len(b2Tasks), err)
	}

	// Audit log persistence and filtering
	if err := store.Record(ctx, &domain.AuditLog{
		ActorType:  domain.ActorAgent,
		ActorName:  "claude-agent",
		Action:     "task.moved",
		TargetType: "task",
		TargetID:   task.ID,
		Summary:    "Moved task to progress",
		CreatedAt:  now,
	}); err != nil {
		t.Fatalf("Record audit failed: %v", err)
	}

	agentLogs, err := store.List(ctx, domain.AuditFilter{ActorType: domain.ActorAgent})
	if err != nil || len(agentLogs) != 1 {
		t.Fatalf("expected 1 agent log, got %d (err=%v)", len(agentLogs), err)
	}
	humanLogs, err := store.List(ctx, domain.AuditFilter{ActorType: domain.ActorHuman})
	if err != nil || len(humanLogs) != 0 {
		t.Fatalf("expected 0 human logs, got %d (err=%v)", len(humanLogs), err)
	}

	// Cascade delete
	if err := store.DeleteTask(ctx, task.ID); err != nil {
		t.Fatalf("DeleteTask failed: %v", err)
	}
	if _, err := store.GetTask(ctx, task.ID); err != domain.ErrNotFound {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}
