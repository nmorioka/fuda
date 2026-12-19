package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"fuda/internal/auth"
	"fuda/internal/domain"
)

type KanbanService struct {
	repo    domain.KanbanRepository
	audit   domain.AuditRepository
	bus     domain.EventBus
	storage domain.StorageBackend
}

func NewKanbanService(repo domain.KanbanRepository, audit domain.AuditRepository, bus domain.EventBus, storage domain.StorageBackend) *KanbanService {
	return &KanbanService{
		repo:    repo,
		audit:   audit,
		bus:     bus,
		storage: storage,
	}
}

type CreateBoardInput struct {
	ID          string
	Name        string
	Description string
}

type UpdateBoardInput struct {
	ID          string
	Name        *string
	Description *string
}

type CreateTaskInput struct {
	BoardID     string
	Title       string
	Description string
	Status      domain.TaskStatus
	Priority    domain.TaskPriority
	Assignee    string
}

type UpdateTaskInput struct {
	ID          string
	Title       *string
	Description *string
	Status      *domain.TaskStatus
	Priority    *domain.TaskPriority
	Assignee    *string
	Position    *int
}

// --- Boards ---

func (s *KanbanService) ListBoards(ctx context.Context) ([]domain.Board, error) {
	p, err := auth.RequireScope(ctx, auth.ScopeKanbanRead)
	if err != nil {
		return nil, err
	}
	boards, err := s.repo.ListBoards(ctx)
	if err != nil {
		return nil, err
	}
	if p.HasAllBoardsAccess() {
		return boards, nil
	}
	filtered := make([]domain.Board, 0, len(boards))
	for _, b := range boards {
		if p.CanAccessBoard(b.ID) {
			filtered = append(filtered, b)
		}
	}
	return filtered, nil
}

func (s *KanbanService) GetBoard(ctx context.Context, id string) (*domain.Board, error) {
	p, err := auth.RequireScope(ctx, auth.ScopeKanbanRead)
	if err != nil {
		return nil, err
	}
	boardID := resolveBoardID(id, p)
	if !p.CanAccessBoard(boardID) {
		return nil, fmt.Errorf("%w: token is not permitted to access board %q", domain.ErrForbidden, boardID)
	}
	return s.repo.GetBoard(ctx, boardID)
}

func (s *KanbanService) CreateBoard(ctx context.Context, in CreateBoardInput) (*domain.Board, error) {
	p, err := auth.RequireScope(ctx, auth.ScopeKanbanWrite)
	if err != nil {
		return nil, err
	}
	if !p.HasAllBoardsAccess() {
		return nil, fmt.Errorf("%w: board-restricted tokens cannot create new boards", domain.ErrForbidden)
	}

	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, fmt.Errorf("%w: board name is required", domain.ErrInvalidInput)
	}

	boardID := strings.TrimSpace(in.ID)
	if boardID == "" {
		boardID = domain.SlugifyBoardID(name)
		if boardID == "" {
			boardID = "board-" + uuid.NewString()[:8]
		}
	} else {
		boardID = strings.ToLower(boardID)
	}
	if !domain.ValidBoardID(boardID) {
		return nil, fmt.Errorf("%w: invalid board id %q (use lowercase letters, digits, '-' or '_')", domain.ErrInvalidInput, boardID)
	}

	now := time.Now().UTC()
	board := &domain.Board{
		ID:          boardID,
		Name:        name,
		Description: strings.TrimSpace(in.Description),
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.repo.CreateBoard(ctx, board); err != nil {
		return nil, err
	}
	if s.storage != nil {
		// Initialize per-board os.Root storage directory immediately.
		_, _ = s.storage.Stats(ctx, board.ID)
	}

	summary := fmt.Sprintf("Created board %q (%s)", board.Name, board.ID)
	s.recordAndPublish(ctx, p, board.ID, "board.created", "board", board.ID, summary, map[string]any{
		"board_id": board.ID,
		"name":     board.Name,
	}, board)

	return board, nil
}

func (s *KanbanService) UpdateBoard(ctx context.Context, in UpdateBoardInput) (*domain.Board, error) {
	p, err := auth.RequireScope(ctx, auth.ScopeKanbanWrite)
	if err != nil {
		return nil, err
	}
	boardID := strings.TrimSpace(in.ID)
	if boardID == "" {
		return nil, fmt.Errorf("%w: board id is required", domain.ErrInvalidInput)
	}
	if !p.CanAccessBoard(boardID) {
		return nil, fmt.Errorf("%w: token is not permitted to access board %q", domain.ErrForbidden, boardID)
	}

	existing, err := s.repo.GetBoard(ctx, boardID)
	if err != nil {
		return nil, err
	}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" {
			return nil, fmt.Errorf("%w: board name cannot be empty", domain.ErrInvalidInput)
		}
		existing.Name = name
	}
	if in.Description != nil {
		existing.Description = strings.TrimSpace(*in.Description)
	}
	existing.UpdatedAt = time.Now().UTC()

	if err := s.repo.UpdateBoard(ctx, existing); err != nil {
		return nil, err
	}

	summary := fmt.Sprintf("Updated board %q", existing.Name)
	s.recordAndPublish(ctx, p, existing.ID, "board.updated", "board", existing.ID, summary, map[string]any{
		"board_id": existing.ID,
		"name":     existing.Name,
	}, existing)

	return existing, nil
}

func (s *KanbanService) DeleteBoard(ctx context.Context, id string) error {
	p, err := auth.RequireScope(ctx, auth.ScopeKanbanWrite)
	if err != nil {
		return err
	}
	if _, err := auth.RequireScope(ctx, auth.ScopeStorageWrite); err != nil {
		return err
	}
	if !p.HasAllBoardsAccess() {
		return fmt.Errorf("%w: board-restricted tokens cannot delete boards", domain.ErrForbidden)
	}
	boardID := strings.TrimSpace(id)
	if boardID == "" {
		return fmt.Errorf("%w: board id is required", domain.ErrInvalidInput)
	}
	if boardID == domain.DefaultBoardID {
		return fmt.Errorf("%w: cannot delete the default board", domain.ErrInvalidInput)
	}

	existing, err := s.repo.GetBoard(ctx, boardID)
	if err != nil {
		return err
	}
	if err := s.repo.DeleteBoard(ctx, boardID); err != nil {
		return err
	}
	if s.storage != nil {
		_ = s.storage.DeleteBoard(ctx, boardID)
	}

	summary := fmt.Sprintf("Deleted board %q (%s)", existing.Name, existing.ID)
	s.recordAndPublish(ctx, p, boardID, "board.deleted", "board", boardID, summary, map[string]any{
		"board_id": boardID,
		"name":     existing.Name,
	}, map[string]string{"id": boardID})

	return nil
}

// --- Tasks ---

func (s *KanbanService) ListTasks(ctx context.Context, boardID string, status domain.TaskStatus) ([]domain.Task, error) {
	p, err := auth.RequireScope(ctx, auth.ScopeKanbanRead)
	if err != nil {
		return nil, err
	}
	bid := resolveBoardID(boardID, p)
	if !p.CanAccessBoard(bid) {
		return nil, fmt.Errorf("%w: token is not permitted to access board %q", domain.ErrForbidden, bid)
	}
	if _, err := s.repo.GetBoard(ctx, bid); err != nil {
		return nil, err
	}
	if status != "" && !status.Valid() {
		return nil, fmt.Errorf("%w: invalid status %q", domain.ErrInvalidInput, status)
	}
	return s.repo.ListTasks(ctx, bid, status)
}

func (s *KanbanService) GetTask(ctx context.Context, id string) (*domain.TaskWithComments, error) {
	p, err := auth.RequireScope(ctx, auth.ScopeKanbanRead)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: task id is required", domain.ErrInvalidInput)
	}
	task, err := s.repo.GetTask(ctx, id)
	if err != nil {
		return nil, err
	}
	if !p.CanAccessBoard(task.BoardID) {
		return nil, fmt.Errorf("%w: token is not permitted to access board %q", domain.ErrForbidden, task.BoardID)
	}
	return task, nil
}

func (s *KanbanService) CreateTask(ctx context.Context, in CreateTaskInput) (*domain.Task, error) {
	p, err := auth.RequireScope(ctx, auth.ScopeKanbanWrite)
	if err != nil {
		return nil, err
	}
	bid := resolveBoardID(in.BoardID, p)
	if !p.CanAccessBoard(bid) {
		return nil, fmt.Errorf("%w: token is not permitted to access board %q", domain.ErrForbidden, bid)
	}
	if _, err := s.repo.GetBoard(ctx, bid); err != nil {
		return nil, err
	}

	title := strings.TrimSpace(in.Title)
	if title == "" {
		return nil, fmt.Errorf("%w: title is required", domain.ErrInvalidInput)
	}
	status := in.Status
	if status == "" {
		status = domain.StatusTodo
	}
	if !status.Valid() {
		return nil, fmt.Errorf("%w: invalid status %q", domain.ErrInvalidInput, status)
	}
	priority := in.Priority
	if priority == "" {
		priority = domain.PriorityMedium
	}
	if !priority.Valid() {
		return nil, fmt.Errorf("%w: invalid priority %q", domain.ErrInvalidInput, priority)
	}

	now := time.Now().UTC()
	task := &domain.Task{
		ID:          uuid.NewString(),
		BoardID:     bid,
		Title:       title,
		Description: in.Description,
		Status:      status,
		Priority:    priority,
		Assignee:    strings.TrimSpace(in.Assignee),
		CreatedBy:   p.ActorName,
		CreatorType: p.ActorType,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	if err := s.repo.CreateTask(ctx, task); err != nil {
		return nil, err
	}

	summary := fmt.Sprintf("Created task %q in %s", task.Title, task.Status)
	s.recordAndPublish(ctx, p, bid, "task.created", "task", task.ID, summary, map[string]any{
		"board_id": bid,
		"title":    task.Title,
		"status":   task.Status,
		"priority": task.Priority,
	}, task)

	return task, nil
}

func (s *KanbanService) UpdateTask(ctx context.Context, in UpdateTaskInput) (*domain.Task, error) {
	p, err := auth.RequireScope(ctx, auth.ScopeKanbanWrite)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.ID) == "" {
		return nil, fmt.Errorf("%w: task id is required", domain.ErrInvalidInput)
	}

	existing, err := s.repo.GetTask(ctx, in.ID)
	if err != nil {
		return nil, err
	}
	if !p.CanAccessBoard(existing.BoardID) {
		return nil, fmt.Errorf("%w: token is not permitted to access board %q", domain.ErrForbidden, existing.BoardID)
	}
	task := existing.Task

	if in.Title != nil {
		title := strings.TrimSpace(*in.Title)
		if title == "" {
			return nil, fmt.Errorf("%w: title cannot be empty", domain.ErrInvalidInput)
		}
		task.Title = title
	}
	if in.Description != nil {
		task.Description = *in.Description
	}
	if in.Status != nil {
		if !in.Status.Valid() {
			return nil, fmt.Errorf("%w: invalid status %q", domain.ErrInvalidInput, *in.Status)
		}
		task.Status = *in.Status
	}
	if in.Priority != nil {
		if !in.Priority.Valid() {
			return nil, fmt.Errorf("%w: invalid priority %q", domain.ErrInvalidInput, *in.Priority)
		}
		task.Priority = *in.Priority
	}
	if in.Assignee != nil {
		task.Assignee = strings.TrimSpace(*in.Assignee)
	}
	if in.Position != nil && *in.Position > 0 {
		task.Position = *in.Position
	}
	task.UpdatedAt = time.Now().UTC()

	if err := s.repo.UpdateTask(ctx, &task); err != nil {
		return nil, err
	}

	summary := fmt.Sprintf("Updated task %q", task.Title)
	s.recordAndPublish(ctx, p, task.BoardID, "task.updated", "task", task.ID, summary, map[string]any{
		"board_id": task.BoardID,
		"title":    task.Title,
		"status":   task.Status,
		"priority": task.Priority,
	}, task)

	return &task, nil
}

func (s *KanbanService) MoveTask(ctx context.Context, id string, status domain.TaskStatus, position int) (*domain.Task, error) {
	p, err := auth.RequireScope(ctx, auth.ScopeKanbanWrite)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: task id is required", domain.ErrInvalidInput)
	}
	if !status.Valid() {
		return nil, fmt.Errorf("%w: invalid status %q", domain.ErrInvalidInput, status)
	}

	existing, err := s.repo.GetTask(ctx, id)
	if err != nil {
		return nil, err
	}
	if !p.CanAccessBoard(existing.BoardID) {
		return nil, fmt.Errorf("%w: token is not permitted to access board %q", domain.ErrForbidden, existing.BoardID)
	}
	fromStatus := existing.Status

	moved, err := s.repo.MoveTask(ctx, id, status, position)
	if err != nil {
		return nil, err
	}

	summary := fmt.Sprintf("Moved task %q from %s to %s", moved.Title, fromStatus, moved.Status)
	s.recordAndPublish(ctx, p, moved.BoardID, "task.moved", "task", moved.ID, summary, map[string]any{
		"board_id":    moved.BoardID,
		"title":       moved.Title,
		"from_status": fromStatus,
		"to_status":   moved.Status,
		"position":    moved.Position,
	}, moved)

	return moved, nil
}

func (s *KanbanService) DeleteTask(ctx context.Context, id string) error {
	p, err := auth.RequireScope(ctx, auth.ScopeKanbanWrite)
	if err != nil {
		return err
	}
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("%w: task id is required", domain.ErrInvalidInput)
	}

	existing, err := s.repo.GetTask(ctx, id)
	if err != nil {
		return err
	}
	if !p.CanAccessBoard(existing.BoardID) {
		return fmt.Errorf("%w: token is not permitted to access board %q", domain.ErrForbidden, existing.BoardID)
	}

	if err := s.repo.DeleteTask(ctx, id); err != nil {
		return err
	}

	if s.storage != nil && len(existing.Attachments) > 0 {
		for _, att := range existing.Attachments {
			_ = s.storage.DeleteFile(ctx, existing.BoardID, att.FilePath)
		}
		_ = s.storage.DeleteFile(ctx, existing.BoardID, path.Join("attachments", id))
	}

	summary := fmt.Sprintf("Deleted task %q", existing.Title)
	s.recordAndPublish(ctx, p, existing.BoardID, "task.deleted", "task", id, summary, map[string]any{
		"board_id": existing.BoardID,
		"title":    existing.Title,
		"status":   existing.Status,
	}, map[string]string{"id": id, "board_id": existing.BoardID})

	return nil
}

func (s *KanbanService) AddComment(ctx context.Context, taskID, content string) (*domain.Comment, error) {
	p, err := auth.RequireScope(ctx, auth.ScopeKanbanWrite)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(taskID) == "" {
		return nil, fmt.Errorf("%w: task_id is required", domain.ErrInvalidInput)
	}
	body := strings.TrimSpace(content)
	if body == "" {
		return nil, fmt.Errorf("%w: comment content is required", domain.ErrInvalidInput)
	}

	existing, err := s.repo.GetTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if !p.CanAccessBoard(existing.BoardID) {
		return nil, fmt.Errorf("%w: token is not permitted to access board %q", domain.ErrForbidden, existing.BoardID)
	}

	comment := &domain.Comment{
		ID:         uuid.NewString(),
		TaskID:     taskID,
		AuthorType: p.ActorType,
		AuthorName: p.ActorName,
		Content:    body,
		CreatedAt:  time.Now().UTC(),
	}
	if err := s.repo.AddComment(ctx, comment); err != nil {
		return nil, err
	}

	summary := fmt.Sprintf("Commented on task %q", existing.Title)
	s.recordAndPublish(ctx, p, existing.BoardID, "comment.added", "comment", comment.ID, summary, map[string]any{
		"board_id":   existing.BoardID,
		"task_id":    taskID,
		"task_title": existing.Title,
	}, comment)

	return comment, nil
}

func (s *KanbanService) AttachFile(ctx context.Context, taskID, fileName, mimeType string, data []byte) (*domain.Attachment, error) {
	p, err := auth.RequireScope(ctx, auth.ScopeKanbanWrite)
	if err != nil {
		return nil, err
	}
	if _, err := auth.RequireScope(ctx, auth.ScopeStorageWrite); err != nil {
		return nil, err
	}
	if s.storage == nil {
		return nil, fmt.Errorf("storage backend not configured")
	}
	if strings.TrimSpace(taskID) == "" {
		return nil, fmt.Errorf("%w: task_id is required", domain.ErrInvalidInput)
	}

	existing, err := s.repo.GetTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if !p.CanAccessBoard(existing.BoardID) {
		return nil, fmt.Errorf("%w: token is not permitted to access board %q", domain.ErrForbidden, existing.BoardID)
	}

	cleanName := sanitizeAttachmentName(fileName)
	id := uuid.NewString()
	shortID := id[:8]
	storagePath := path.Join("attachments", taskID, shortID+"_"+cleanName)

	ct := strings.TrimSpace(mimeType)
	if ct == "" || ct == "application/octet-stream" {
		if extCT := mime.TypeByExtension(strings.ToLower(filepath.Ext(cleanName))); extCT != "" {
			ct = extCT
		} else if len(data) > 0 {
			ct = http.DetectContentType(data)
		} else {
			ct = "application/octet-stream"
		}
	}
	if idx := strings.Index(ct, ";"); idx > 0 {
		ct = strings.TrimSpace(ct[:idx])
	}

	entry, err := s.storage.WriteFile(ctx, existing.BoardID, storagePath, data)
	if err != nil {
		return nil, err
	}

	att := &domain.Attachment{
		ID:           id,
		TaskID:       taskID,
		FilePath:     entry.Path,
		FileName:     cleanName,
		MimeType:     ct,
		Size:         entry.Size,
		UploadedBy:   p.ActorName,
		UploaderType: p.ActorType,
		CreatedAt:    time.Now().UTC(),
	}
	if err := s.repo.AddAttachment(ctx, att); err != nil {
		_ = s.storage.DeleteFile(ctx, existing.BoardID, entry.Path)
		return nil, err
	}

	summary := fmt.Sprintf("Attached %q (%d bytes) to task %q", att.FileName, att.Size, existing.Title)
	s.recordAndPublish(ctx, p, existing.BoardID, "attachment.added", "task", taskID, summary, map[string]any{
		"board_id":      existing.BoardID,
		"task_id":       taskID,
		"attachment_id": att.ID,
		"file_path":     att.FilePath,
		"file_name":     att.FileName,
		"mime_type":     att.MimeType,
		"size":          att.Size,
	}, att)

	return att, nil
}

func (s *KanbanService) DeleteAttachment(ctx context.Context, taskID, attachmentID string) error {
	p, err := auth.RequireScope(ctx, auth.ScopeKanbanWrite)
	if err != nil {
		return err
	}
	if _, err := auth.RequireScope(ctx, auth.ScopeStorageWrite); err != nil {
		return err
	}
	if strings.TrimSpace(taskID) == "" || strings.TrimSpace(attachmentID) == "" {
		return fmt.Errorf("%w: task_id and attachment_id are required", domain.ErrInvalidInput)
	}

	existing, err := s.repo.GetTask(ctx, taskID)
	if err != nil {
		return err
	}
	if !p.CanAccessBoard(existing.BoardID) {
		return fmt.Errorf("%w: token is not permitted to access board %q", domain.ErrForbidden, existing.BoardID)
	}

	att, err := s.repo.GetAttachment(ctx, taskID, attachmentID)
	if err != nil {
		return err
	}
	if err := s.repo.DeleteAttachment(ctx, taskID, attachmentID); err != nil {
		return err
	}
	if s.storage != nil {
		if err := s.storage.DeleteFile(ctx, existing.BoardID, att.FilePath); err != nil && !errors.Is(err, domain.ErrNotFound) {
			return err
		}
	}

	summary := fmt.Sprintf("Removed attachment %q from task", att.FileName)
	s.recordAndPublish(ctx, p, existing.BoardID, "attachment.deleted", "task", taskID, summary, map[string]any{
		"board_id":      existing.BoardID,
		"task_id":       taskID,
		"attachment_id": attachmentID,
		"file_path":     att.FilePath,
		"file_name":     att.FileName,
	}, map[string]string{"id": attachmentID, "task_id": taskID, "board_id": existing.BoardID})

	return nil
}

func (s *KanbanService) ListAuditLogs(ctx context.Context, filter domain.AuditFilter) ([]domain.AuditLog, error) {
	p, err := auth.RequireScope(ctx, auth.ScopeKanbanRead)
	if err != nil {
		return nil, err
	}
	if filter.BoardID != "" {
		if !p.CanAccessBoard(filter.BoardID) {
			return nil, fmt.Errorf("%w: token is not permitted to access board %q", domain.ErrForbidden, filter.BoardID)
		}
	} else if !p.HasAllBoardsAccess() {
		filter.AllowedBoards = p.AllowedBoards
	}
	return s.audit.List(ctx, filter)
}

func resolveBoardID(requested string, p auth.Principal) string {
	trimmed := strings.TrimSpace(requested)
	if trimmed != "" {
		return trimmed
	}
	return p.DefaultBoardID()
}

func sanitizeAttachmentName(raw string) string {
	normalized := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	base := path.Base(normalized)
	if base == "" || base == "." || base == "/" || base == ".." {
		return "attachment"
	}
	base = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == '/' || r == '\\' {
			return -1
		}
		return r
	}, base)
	if base == "" || base == "." || base == ".." {
		return "attachment"
	}
	return base
}

func (s *KanbanService) recordAndPublish(ctx context.Context, p auth.Principal, boardID, action, targetType, targetID, summary string, meta map[string]any, payload any) {
	now := time.Now().UTC()
	metaBytes, _ := json.Marshal(meta)
	_ = s.audit.Record(ctx, &domain.AuditLog{
		BoardID:    boardID,
		ActorType:  p.ActorType,
		ActorName:  p.ActorName,
		Action:     action,
		TargetType: targetType,
		TargetID:   targetID,
		Summary:    summary,
		Metadata:   string(metaBytes),
		CreatedAt:  now,
	})
	if s.bus != nil {
		s.bus.Publish(ctx, domain.Event{
			Type:       action,
			TenantID:   p.TenantID,
			BoardID:    boardID,
			ActorType:  p.ActorType,
			ActorName:  p.ActorName,
			TargetType: targetType,
			TargetID:   targetID,
			Summary:    summary,
			Payload:    payload,
			Timestamp:  now,
		})
	}
}
