package sqlite

import (
	"context"
	"fmt"
	"strings"

	"fuda/internal/domain"
)

func (s *Store) Record(ctx context.Context, entry *domain.AuditLog) error {
	meta := entry.Metadata
	if meta == "" {
		meta = "{}"
	}
	boardID := entry.BoardID
	if boardID == "" {
		boardID = domain.DefaultBoardID
	}
	res, err := s.db.ExecContext(ctx, `
INSERT INTO audit_logs (board_id, actor_type, actor_name, action, target_type, target_id, summary, metadata, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		boardID, string(entry.ActorType), entry.ActorName, entry.Action, entry.TargetType,
		entry.TargetID, entry.Summary, meta, formatTime(entry.CreatedAt),
	)
	if err != nil {
		return fmt.Errorf("insert audit log: %w", err)
	}
	if id, err := res.LastInsertId(); err == nil {
		entry.ID = id
	}
	return nil
}

func (s *Store) List(ctx context.Context, filter domain.AuditFilter) ([]domain.AuditLog, error) {
	limit := filter.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}

	var where []string
	var args []any
	if filter.BoardID != "" {
		where = append(where, "board_id = ?")
		args = append(args, filter.BoardID)
	} else if len(filter.AllowedBoards) > 0 {
		placeholders := make([]string, len(filter.AllowedBoards))
		for i, b := range filter.AllowedBoards {
			placeholders[i] = "?"
			args = append(args, b)
		}
		where = append(where, fmt.Sprintf("board_id IN (%s)", strings.Join(placeholders, ",")))
	}
	if filter.ActorType != "" {
		where = append(where, "actor_type = ?")
		args = append(args, string(filter.ActorType))
	}
	if filter.TargetType != "" {
		where = append(where, "target_type = ?")
		args = append(args, filter.TargetType)
	}

	query := `
SELECT id, board_id, actor_type, actor_name, action, target_type, target_id, summary, metadata, created_at
FROM audit_logs
`
	if len(where) > 0 {
		query += "WHERE " + strings.Join(where, " AND ") + "\n"
	}
	query += "ORDER BY id DESC LIMIT ? OFFSET ?"
	args = append(args, limit, offset)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list audit logs: %w", err)
	}
	defer rows.Close()

	logs := make([]domain.AuditLog, 0)
	for rows.Next() {
		var l domain.AuditLog
		var actorType, createdAt string
		if err := rows.Scan(
			&l.ID, &l.BoardID, &actorType, &l.ActorName, &l.Action, &l.TargetType,
			&l.TargetID, &l.Summary, &l.Metadata, &createdAt,
		); err != nil {
			return nil, fmt.Errorf("scan audit log: %w", err)
		}
		l.ActorType = domain.ActorType(actorType)
		l.CreatedAt = parseTime(createdAt)
		logs = append(logs, l)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate audit logs: %w", err)
	}
	return logs, nil
}
