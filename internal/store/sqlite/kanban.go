package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"fuda/internal/domain"
)

// --- Boards ---

func (s *Store) ListBoards(ctx context.Context) ([]domain.Board, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT
	b.id, b.name, b.description, b.created_at, b.updated_at,
	(SELECT COUNT(*) FROM tasks t WHERE t.board_id = b.id) AS task_count
FROM boards b
ORDER BY CASE WHEN b.id = 'default' THEN 0 ELSE 1 END, b.created_at ASC`)
	if err != nil {
		return nil, fmt.Errorf("list boards: %w", err)
	}
	defer rows.Close()

	boards := make([]domain.Board, 0)
	for rows.Next() {
		var b domain.Board
		var createdAt, updatedAt string
		if err := rows.Scan(&b.ID, &b.Name, &b.Description, &createdAt, &updatedAt, &b.TaskCount); err != nil {
			return nil, fmt.Errorf("scan board: %w", err)
		}
		b.CreatedAt = parseTime(createdAt)
		b.UpdatedAt = parseTime(updatedAt)
		boards = append(boards, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate boards: %w", err)
	}
	return boards, nil
}

func (s *Store) GetBoard(ctx context.Context, id string) (*domain.Board, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT
	b.id, b.name, b.description, b.created_at, b.updated_at,
	(SELECT COUNT(*) FROM tasks t WHERE t.board_id = b.id) AS task_count
FROM boards b
WHERE b.id = ?`, id)

	var b domain.Board
	var createdAt, updatedAt string
	if err := row.Scan(&b.ID, &b.Name, &b.Description, &createdAt, &updatedAt, &b.TaskCount); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, fmt.Errorf("get board: %w", err)
	}
	b.CreatedAt = parseTime(createdAt)
	b.UpdatedAt = parseTime(updatedAt)
	return &b, nil
}

func (s *Store) CreateBoard(ctx context.Context, board *domain.Board) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO boards (id, name, description, created_at, updated_at)
VALUES (?, ?, ?, ?, ?)`,
		board.ID, board.Name, board.Description, formatTime(board.CreatedAt), formatTime(board.UpdatedAt),
	)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") || strings.Contains(err.Error(), "PRIMARY KEY") {
			return fmt.Errorf("%w: board %q already exists", domain.ErrInvalidInput, board.ID)
		}
		return fmt.Errorf("insert board: %w", err)
	}
	return nil
}

func (s *Store) UpdateBoard(ctx context.Context, board *domain.Board) error {
	res, err := s.db.ExecContext(ctx, `
UPDATE boards SET name = ?, description = ?, updated_at = ?
WHERE id = ?`,
		board.Name, board.Description, formatTime(board.UpdatedAt), board.ID,
	)
	if err != nil {
		return fmt.Errorf("update board: %w", err)
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) DeleteBoard(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `DELETE FROM tasks WHERE board_id = ?`, id); err != nil {
		return fmt.Errorf("delete board tasks: %w", err)
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM boards WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete board: %w", err)
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return domain.ErrNotFound
	}
	return tx.Commit()
}

// --- Tasks ---

func (s *Store) ListTasks(ctx context.Context, boardID string, status domain.TaskStatus) ([]domain.Task, error) {
	query := `
SELECT
	t.id, t.board_id, t.title, t.description, t.status, t.priority, t.assignee,
	t.position, t.created_by, t.creator_type, t.created_at, t.updated_at,
	(SELECT COUNT(*) FROM comments c WHERE c.task_id = t.id) AS comment_count,
	(SELECT COUNT(*) FROM task_attachments a WHERE a.task_id = t.id) AS attachment_count
FROM tasks t
`
	var where []string
	var args []any
	if boardID != "" {
		where = append(where, "t.board_id = ?")
		args = append(args, boardID)
	}
	if status != "" {
		where = append(where, "t.status = ?")
		args = append(args, string(status))
	}
	if len(where) > 0 {
		query += "WHERE " + strings.Join(where, " AND ") + " "
	}
	query += `ORDER BY t.status ASC, t.position ASC, t.created_at ASC`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}
	defer rows.Close()

	tasks := make([]domain.Task, 0)
	for rows.Next() {
		var t domain.Task
		var statusStr, prioStr, creatorType, createdAt, updatedAt string
		if err := rows.Scan(
			&t.ID, &t.BoardID, &t.Title, &t.Description, &statusStr, &prioStr, &t.Assignee,
			&t.Position, &t.CreatedBy, &creatorType, &createdAt, &updatedAt, &t.CommentCnt, &t.AttachmentCnt,
		); err != nil {
			return nil, fmt.Errorf("scan task: %w", err)
		}
		t.Status = domain.TaskStatus(statusStr)
		t.Priority = domain.TaskPriority(prioStr)
		t.CreatorType = domain.ActorType(creatorType)
		t.CreatedAt = parseTime(createdAt)
		t.UpdatedAt = parseTime(updatedAt)
		tasks = append(tasks, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate tasks: %w", err)
	}
	return tasks, nil
}

func (s *Store) GetTask(ctx context.Context, id string) (*domain.TaskWithComments, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT
	id, board_id, title, description, status, priority, assignee,
	position, created_by, creator_type, created_at, updated_at
FROM tasks WHERE id = ?`, id)

	var t domain.Task
	var statusStr, prioStr, creatorType, createdAt, updatedAt string
	if err := row.Scan(
		&t.ID, &t.BoardID, &t.Title, &t.Description, &statusStr, &prioStr, &t.Assignee,
		&t.Position, &t.CreatedBy, &creatorType, &createdAt, &updatedAt,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, fmt.Errorf("get task: %w", err)
	}
	t.Status = domain.TaskStatus(statusStr)
	t.Priority = domain.TaskPriority(prioStr)
	t.CreatorType = domain.ActorType(creatorType)
	t.CreatedAt = parseTime(createdAt)
	t.UpdatedAt = parseTime(updatedAt)

	comments, err := s.ListComments(ctx, id)
	if err != nil {
		return nil, err
	}
	attachments, err := s.ListAttachments(ctx, id)
	if err != nil {
		return nil, err
	}
	t.CommentCnt = len(comments)
	t.AttachmentCnt = len(attachments)
	return &domain.TaskWithComments{
		Task:        t,
		Comments:    comments,
		Attachments: attachments,
	}, nil
}

func (s *Store) CreateTask(ctx context.Context, task *domain.Task) error {
	if task.BoardID == "" {
		task.BoardID = domain.DefaultBoardID
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if task.Position <= 0 {
		var maxPos sql.NullInt64
		if err := tx.QueryRowContext(ctx, `SELECT MAX(position) FROM tasks WHERE board_id = ? AND status = ?`, task.BoardID, string(task.Status)).Scan(&maxPos); err != nil {
			return fmt.Errorf("query max position: %w", err)
		}
		if maxPos.Valid {
			task.Position = int(maxPos.Int64) + 1
		} else {
			task.Position = 1
		}
	}

	_, err = tx.ExecContext(ctx, `
INSERT INTO tasks (
	id, board_id, title, description, status, priority, assignee,
	position, created_by, creator_type, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		task.ID, task.BoardID, task.Title, task.Description, string(task.Status), string(task.Priority), task.Assignee,
		task.Position, task.CreatedBy, string(task.CreatorType), formatTime(task.CreatedAt), formatTime(task.UpdatedAt),
	)
	if err != nil {
		return fmt.Errorf("insert task: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit create task: %w", err)
	}
	return nil
}

func (s *Store) UpdateTask(ctx context.Context, task *domain.Task) error {
	res, err := s.db.ExecContext(ctx, `
UPDATE tasks
SET title = ?, description = ?, status = ?, priority = ?, assignee = ?, position = ?, updated_at = ?
WHERE id = ?`,
		task.Title, task.Description, string(task.Status), string(task.Priority), task.Assignee,
		task.Position, formatTime(task.UpdatedAt), task.ID,
	)
	if err != nil {
		return fmt.Errorf("update task: %w", err)
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) MoveTask(ctx context.Context, id string, status domain.TaskStatus, position int) (*domain.Task, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var boardID string
	if err := tx.QueryRowContext(ctx, `SELECT board_id FROM tasks WHERE id = ?`, id).Scan(&boardID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, fmt.Errorf("check task exists: %w", err)
	}

	if position <= 0 {
		var maxPos sql.NullInt64
		if err := tx.QueryRowContext(ctx, `SELECT MAX(position) FROM tasks WHERE board_id = ? AND status = ? AND id != ?`, boardID, string(status), id).Scan(&maxPos); err != nil {
			return nil, fmt.Errorf("query max position: %w", err)
		}
		if maxPos.Valid {
			position = int(maxPos.Int64) + 1
		} else {
			position = 1
		}
	}

	now := time.Now().UTC()
	if _, err := tx.ExecContext(ctx, `UPDATE tasks SET status = ?, position = ?, updated_at = ? WHERE id = ?`,
		string(status), position, formatTime(now), id,
	); err != nil {
		return nil, fmt.Errorf("move task: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit move task: %w", err)
	}

	twc, err := s.GetTask(ctx, id)
	if err != nil {
		return nil, err
	}
	return &twc.Task, nil
}

func (s *Store) DeleteTask(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM tasks WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete task: %w", err)
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) AddComment(ctx context.Context, comment *domain.Comment) error {
	var exists int
	if err := s.db.QueryRowContext(ctx, `SELECT 1 FROM tasks WHERE id = ?`, comment.TaskID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.ErrNotFound
		}
		return fmt.Errorf("verify task for comment: %w", err)
	}

	_, err := s.db.ExecContext(ctx, `
INSERT INTO comments (id, task_id, author_type, author_name, content, created_at)
VALUES (?, ?, ?, ?, ?, ?)`,
		comment.ID, comment.TaskID, string(comment.AuthorType), comment.AuthorName, comment.Content, formatTime(comment.CreatedAt),
	)
	if err != nil {
		return fmt.Errorf("insert comment: %w", err)
	}

	_, _ = s.db.ExecContext(ctx, `UPDATE tasks SET updated_at = ? WHERE id = ?`, formatTime(comment.CreatedAt), comment.TaskID)
	return nil
}

func (s *Store) ListComments(ctx context.Context, taskID string) ([]domain.Comment, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, task_id, author_type, author_name, content, created_at
FROM comments
WHERE task_id = ?
ORDER BY created_at ASC`, taskID)
	if err != nil {
		return nil, fmt.Errorf("list comments: %w", err)
	}
	defer rows.Close()

	comments := make([]domain.Comment, 0)
	for rows.Next() {
		var c domain.Comment
		var authorType, createdAt string
		if err := rows.Scan(&c.ID, &c.TaskID, &authorType, &c.AuthorName, &c.Content, &createdAt); err != nil {
			return nil, fmt.Errorf("scan comment: %w", err)
		}
		c.AuthorType = domain.ActorType(authorType)
		c.CreatedAt = parseTime(createdAt)
		comments = append(comments, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate comments: %w", err)
	}
	return comments, nil
}

func (s *Store) AddAttachment(ctx context.Context, attachment *domain.Attachment) error {
	var exists int
	if err := s.db.QueryRowContext(ctx, `SELECT 1 FROM tasks WHERE id = ?`, attachment.TaskID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.ErrNotFound
		}
		return fmt.Errorf("verify task for attachment: %w", err)
	}

	_, err := s.db.ExecContext(ctx, `
INSERT INTO task_attachments (id, task_id, file_path, file_name, mime_type, size, uploaded_by, uploader_type, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		attachment.ID, attachment.TaskID, attachment.FilePath, attachment.FileName,
		attachment.MimeType, attachment.Size, attachment.UploadedBy, string(attachment.UploaderType),
		formatTime(attachment.CreatedAt),
	)
	if err != nil {
		return fmt.Errorf("insert attachment: %w", err)
	}
	_, _ = s.db.ExecContext(ctx, `UPDATE tasks SET updated_at = ? WHERE id = ?`, formatTime(attachment.CreatedAt), attachment.TaskID)
	return nil
}

func (s *Store) GetAttachment(ctx context.Context, taskID, attachmentID string) (*domain.Attachment, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT id, task_id, file_path, file_name, mime_type, size, uploaded_by, uploader_type, created_at
FROM task_attachments
WHERE id = ? AND task_id = ?`, attachmentID, taskID)

	var a domain.Attachment
	var uploaderType, createdAt string
	if err := row.Scan(
		&a.ID, &a.TaskID, &a.FilePath, &a.FileName, &a.MimeType, &a.Size,
		&a.UploadedBy, &uploaderType, &createdAt,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, fmt.Errorf("get attachment: %w", err)
	}
	a.UploaderType = domain.ActorType(uploaderType)
	a.CreatedAt = parseTime(createdAt)
	return &a, nil
}

func (s *Store) ListAttachments(ctx context.Context, taskID string) ([]domain.Attachment, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, task_id, file_path, file_name, mime_type, size, uploaded_by, uploader_type, created_at
FROM task_attachments
WHERE task_id = ?
ORDER BY created_at ASC`, taskID)
	if err != nil {
		return nil, fmt.Errorf("list attachments: %w", err)
	}
	defer rows.Close()

	attachments := make([]domain.Attachment, 0)
	for rows.Next() {
		var a domain.Attachment
		var uploaderType, createdAt string
		if err := rows.Scan(
			&a.ID, &a.TaskID, &a.FilePath, &a.FileName, &a.MimeType, &a.Size,
			&a.UploadedBy, &uploaderType, &createdAt,
		); err != nil {
			return nil, fmt.Errorf("scan attachment: %w", err)
		}
		a.UploaderType = domain.ActorType(uploaderType)
		a.CreatedAt = parseTime(createdAt)
		attachments = append(attachments, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate attachments: %w", err)
	}
	return attachments, nil
}

func (s *Store) DeleteAttachment(ctx context.Context, taskID, attachmentID string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM task_attachments WHERE id = ? AND task_id = ?`, attachmentID, taskID)
	if err != nil {
		return fmt.Errorf("delete attachment: %w", err)
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return domain.ErrNotFound
	}
	return nil
}
