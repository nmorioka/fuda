package domain

import (
	"regexp"
	"strings"
	"time"
)

const DefaultBoardID = "default"

var boardIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)

func ValidBoardID(id string) bool {
	return boardIDPattern.MatchString(id)
}

// SlugifyBoardID converts a human-readable board name into a valid slug ID.
func SlugifyBoardID(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	var b strings.Builder
	prevDash := false
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			prevDash = false
		case r == '-' || r == '_' || r == ' ':
			if b.Len() > 0 && !prevDash {
				b.WriteRune('-')
				prevDash = true
			}
		}
		if b.Len() >= 40 {
			break
		}
	}
	out := strings.Trim(b.String(), "-_")
	return out
}

type Board struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	TaskCount   int       `json:"task_count"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type TaskStatus string

const (
	StatusTodo     TaskStatus = "todo"
	StatusProgress TaskStatus = "progress"
	StatusReview   TaskStatus = "review"
	StatusDone     TaskStatus = "done"
)

func (s TaskStatus) Valid() bool {
	switch s {
	case StatusTodo, StatusProgress, StatusReview, StatusDone:
		return true
	default:
		return false
	}
}

type TaskPriority string

const (
	PriorityLow    TaskPriority = "low"
	PriorityMedium TaskPriority = "medium"
	PriorityHigh   TaskPriority = "high"
)

func (p TaskPriority) Valid() bool {
	switch p {
	case PriorityLow, PriorityMedium, PriorityHigh:
		return true
	default:
		return false
	}
}

type ActorType string

const (
	ActorHuman ActorType = "human"
	ActorAgent ActorType = "agent"
)

type Task struct {
	ID            string       `json:"id"`
	BoardID       string       `json:"board_id"`
	Title         string       `json:"title"`
	Description   string       `json:"description"`
	Status        TaskStatus   `json:"status"`
	Priority      TaskPriority `json:"priority"`
	Assignee      string       `json:"assignee"`
	Position      int          `json:"position"`
	CreatedBy     string       `json:"created_by"`
	CreatorType   ActorType    `json:"creator_type"`
	CommentCnt    int          `json:"comment_count"`
	AttachmentCnt int          `json:"attachment_count"`
	CreatedAt     time.Time    `json:"created_at"`
	UpdatedAt     time.Time    `json:"updated_at"`
}

type TaskWithComments struct {
	Task
	Comments    []Comment    `json:"comments"`
	Attachments []Attachment `json:"attachments"`
}

type Attachment struct {
	ID           string    `json:"id"`
	TaskID       string    `json:"task_id"`
	FilePath     string    `json:"file_path"`
	FileName     string    `json:"file_name"`
	MimeType     string    `json:"mime_type"`
	Size         int64     `json:"size"`
	UploadedBy   string    `json:"uploaded_by"`
	UploaderType ActorType `json:"uploader_type"`
	CreatedAt    time.Time `json:"created_at"`
}

type Comment struct {
	ID         string    `json:"id"`
	TaskID     string    `json:"task_id"`
	AuthorType ActorType `json:"author_type"`
	AuthorName string    `json:"author_name"`
	Content    string    `json:"content"`
	CreatedAt  time.Time `json:"created_at"`
}

type AuditLog struct {
	ID         int64     `json:"id"`
	BoardID    string    `json:"board_id"`
	ActorType  ActorType `json:"actor_type"`
	ActorName  string    `json:"actor_name"`
	Action     string    `json:"action"`
	TargetType string    `json:"target_type"`
	TargetID   string    `json:"target_id"`
	Summary    string    `json:"summary"`
	Metadata   string    `json:"metadata"`
	CreatedAt  time.Time `json:"created_at"`
}

type AuditFilter struct {
	BoardID       string
	AllowedBoards []string
	ActorType     ActorType
	TargetType    string
	Limit         int
	Offset        int
}

type FileEntry struct {
	Path    string    `json:"path"`
	Name    string    `json:"name"`
	IsDir   bool      `json:"is_dir"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"mod_time"`
}

type StorageStats struct {
	BoardID        string `json:"board_id"`
	UsedBytes      int64  `json:"used_bytes"`
	TotalUsedBytes int64  `json:"total_used_bytes"`
	QuotaBytes     int64  `json:"quota_bytes"`
	FileCount      int    `json:"file_count"`
}

type Event struct {
	Type       string    `json:"type"`
	TenantID   string    `json:"tenant_id"`
	BoardID    string    `json:"board_id"`
	ActorType  ActorType `json:"actor_type"`
	ActorName  string    `json:"actor_name"`
	TargetType string    `json:"target_type"`
	TargetID   string    `json:"target_id"`
	Summary    string    `json:"summary"`
	Payload    any       `json:"payload,omitempty"`
	Timestamp  time.Time `json:"timestamp"`
}
