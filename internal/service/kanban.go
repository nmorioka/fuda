package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"fuda/internal/auth"
	"fuda/internal/domain"
)

type KanbanService struct {
	repo  domain.KanbanRepository
	audit domain.AuditRepository
	bus   domain.EventBus
}

func NewKanbanService(repo domain.KanbanRepository, audit domain.AuditRepository, bus domain.EventBus) *KanbanService {
	return &KanbanService{
		repo:  repo,
		audit: audit,
		bus:   bus,
	}
}

type CreateTaskInput struct {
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

func (s *KanbanService) ListTasks(ctx context.Context, status domain.TaskStatus) ([]domain.Task, error) {
	if _, err := auth.RequireScope(ctx, auth.ScopeKanbanRead); err != nil {
		return nil, err
	}
	if status != "" && !status.Valid() {
		return nil, fmt.Errorf("%w: invalid status %q", domain.ErrInvalidInput, status)
	}
	return s.repo.ListTasks(ctx, status)
}

func (s *KanbanService) GetTask(ctx context.Context, id string) (*domain.TaskWithComments, error) {
	if _, err := auth.RequireScope(ctx, auth.ScopeKanbanRead); err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: task id is required", domain.ErrInvalidInput)
	}
	return s.repo.GetTask(ctx, id)
}

func (s *KanbanService) CreateTask(ctx context.Context, in CreateTaskInput) (*domain.Task, error) {
	p, err := auth.RequireScope(ctx, auth.ScopeKanbanWrite)
	if err != nil {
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
	s.recordAndPublish(ctx, p, "task.created", "task", task.ID, summary, map[string]any{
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
	s.recordAndPublish(ctx, p, "task.updated", "task", task.ID, summary, map[string]any{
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
	fromStatus := existing.Status

	moved, err := s.repo.MoveTask(ctx, id, status, position)
	if err != nil {
		return nil, err
	}

	summary := fmt.Sprintf("Moved task %q from %s to %s", moved.Title, fromStatus, moved.Status)
	s.recordAndPublish(ctx, p, "task.moved", "task", moved.ID, summary, map[string]any{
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

	if err := s.repo.DeleteTask(ctx, id); err != nil {
		return err
	}

	summary := fmt.Sprintf("Deleted task %q", existing.Title)
	s.recordAndPublish(ctx, p, "task.deleted", "task", id, summary, map[string]any{
		"title":  existing.Title,
		"status": existing.Status,
	}, map[string]string{"id": id})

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
	s.recordAndPublish(ctx, p, "comment.added", "comment", comment.ID, summary, map[string]any{
		"task_id":    taskID,
		"task_title": existing.Title,
	}, comment)

	return comment, nil
}

func (s *KanbanService) ListAuditLogs(ctx context.Context, filter domain.AuditFilter) ([]domain.AuditLog, error) {
	if _, err := auth.RequireScope(ctx, auth.ScopeKanbanRead); err != nil {
		return nil, err
	}
	return s.audit.List(ctx, filter)
}

func (s *KanbanService) recordAndPublish(ctx context.Context, p auth.Principal, action, targetType, targetID, summary string, meta map[string]any, payload any) {
	now := time.Now().UTC()
	metaBytes, _ := json.Marshal(meta)
	_ = s.audit.Record(ctx, &domain.AuditLog{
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
