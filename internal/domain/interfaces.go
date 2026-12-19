package domain

import "context"

// KanbanRepository defines persistence operations for tasks and comments.
// All methods accept context.Context so future multi-tenant or cloud DB backends
// (e.g. PostgreSQL) can extract tenant identity from context without changing signatures.
type KanbanRepository interface {
	ListTasks(ctx context.Context, status TaskStatus) ([]Task, error)
	GetTask(ctx context.Context, id string) (*TaskWithComments, error)
	CreateTask(ctx context.Context, task *Task) error
	UpdateTask(ctx context.Context, task *Task) error
	MoveTask(ctx context.Context, id string, status TaskStatus, position int) (*Task, error)
	DeleteTask(ctx context.Context, id string) error
	AddComment(ctx context.Context, comment *Comment) error
	ListComments(ctx context.Context, taskID string) ([]Comment, error)
}

// AuditRepository persists and queries audit trail entries.
type AuditRepository interface {
	Record(ctx context.Context, entry *AuditLog) error
	List(ctx context.Context, filter AuditFilter) ([]AuditLog, error)
}

// StorageBackend defines sandboxed file storage operations.
// Designed for drop-in replacement with GCS / S3 in cloud deployments.
type StorageBackend interface {
	ListFiles(ctx context.Context, dir string) ([]FileEntry, error)
	ReadFile(ctx context.Context, path string) ([]byte, error)
	WriteFile(ctx context.Context, path string, data []byte) (*FileEntry, error)
	DeleteFile(ctx context.Context, path string) error
	Stats(ctx context.Context) (*StorageStats, error)
	Close() error
}

// EventBus broadcasts real-time updates (in-memory SSE hub locally, Pub/Sub in cloud).
type EventBus interface {
	Publish(ctx context.Context, event Event)
	Subscribe(ctx context.Context) (<-chan Event, func())
}
