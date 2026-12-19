package domain

import (
	"context"
	"io"
)

// KanbanRepository defines persistence operations for boards, tasks, comments, and attachments.
// All methods accept context.Context so future multi-tenant or cloud DB backends
// (e.g. PostgreSQL) can extract tenant identity from context without changing signatures.
type KanbanRepository interface {
	ListBoards(ctx context.Context) ([]Board, error)
	GetBoard(ctx context.Context, id string) (*Board, error)
	CreateBoard(ctx context.Context, board *Board) error
	UpdateBoard(ctx context.Context, board *Board) error
	DeleteBoard(ctx context.Context, id string) error

	ListTasks(ctx context.Context, boardID string, status TaskStatus) ([]Task, error)
	GetTask(ctx context.Context, id string) (*TaskWithComments, error)
	CreateTask(ctx context.Context, task *Task) error
	UpdateTask(ctx context.Context, task *Task) error
	MoveTask(ctx context.Context, id string, status TaskStatus, position int) (*Task, error)
	DeleteTask(ctx context.Context, id string) error

	AddComment(ctx context.Context, comment *Comment) error
	ListComments(ctx context.Context, taskID string) ([]Comment, error)

	AddAttachment(ctx context.Context, attachment *Attachment) error
	GetAttachment(ctx context.Context, taskID, attachmentID string) (*Attachment, error)
	ListAttachments(ctx context.Context, taskID string) ([]Attachment, error)
	DeleteAttachment(ctx context.Context, taskID, attachmentID string) error
}

// AuditRepository persists and queries audit trail entries.
type AuditRepository interface {
	Record(ctx context.Context, entry *AuditLog) error
	List(ctx context.Context, filter AuditFilter) ([]AuditLog, error)
}

// StorageBackend defines per-board sandboxed file storage operations.
// Designed for drop-in replacement with GCS / S3 in cloud deployments.
type StorageBackend interface {
	ListFiles(ctx context.Context, boardID, dir string) ([]FileEntry, error)
	ReadFile(ctx context.Context, boardID, path string) ([]byte, error)
	OpenFile(ctx context.Context, boardID, path string) (io.ReadCloser, *FileEntry, error)
	WriteFile(ctx context.Context, boardID, path string, data []byte) (*FileEntry, error)
	DeleteFile(ctx context.Context, boardID, path string) error
	DeleteBoard(ctx context.Context, boardID string) error
	Stats(ctx context.Context, boardID string) (*StorageStats, error)
	Close() error
}

// EventBus broadcasts real-time updates (in-memory SSE hub locally, Pub/Sub in cloud).
type EventBus interface {
	Publish(ctx context.Context, event Event)
	Subscribe(ctx context.Context) (<-chan Event, func())
}
