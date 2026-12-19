package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"fuda/internal/auth"
	"fuda/internal/domain"
)

type StorageService struct {
	backend domain.StorageBackend
	boards  domain.KanbanRepository
	audit   domain.AuditRepository
	bus     domain.EventBus
}

func NewStorageService(backend domain.StorageBackend, boards domain.KanbanRepository, audit domain.AuditRepository, bus domain.EventBus) *StorageService {
	return &StorageService{
		backend: backend,
		boards:  boards,
		audit:   audit,
		bus:     bus,
	}
}

func (s *StorageService) authorizeBoard(ctx context.Context, scope auth.Scope, requestedBoard string) (auth.Principal, string, error) {
	p, err := auth.RequireScope(ctx, scope)
	if err != nil {
		return auth.Principal{}, "", err
	}
	bid := resolveBoardID(requestedBoard, p)
	if !p.CanAccessBoard(bid) {
		return auth.Principal{}, "", fmt.Errorf("%w: token is not permitted to access board %q", domain.ErrForbidden, bid)
	}
	if s.boards != nil {
		if _, err := s.boards.GetBoard(ctx, bid); err != nil {
			return auth.Principal{}, "", err
		}
	}
	return p, bid, nil
}

func (s *StorageService) ListFiles(ctx context.Context, boardID, dir string) ([]domain.FileEntry, error) {
	_, bid, err := s.authorizeBoard(ctx, auth.ScopeStorageRead, boardID)
	if err != nil {
		return nil, err
	}
	return s.backend.ListFiles(ctx, bid, dir)
}

func (s *StorageService) ReadFile(ctx context.Context, boardID, path string) ([]byte, error) {
	_, bid, err := s.authorizeBoard(ctx, auth.ScopeStorageRead, boardID)
	if err != nil {
		return nil, err
	}
	return s.backend.ReadFile(ctx, bid, path)
}

func (s *StorageService) OpenFile(ctx context.Context, boardID, path string) (io.ReadCloser, *domain.FileEntry, error) {
	_, bid, err := s.authorizeBoard(ctx, auth.ScopeStorageRead, boardID)
	if err != nil {
		return nil, nil, err
	}
	return s.backend.OpenFile(ctx, bid, path)
}

func (s *StorageService) WriteFile(ctx context.Context, boardID, path string, data []byte) (*domain.FileEntry, error) {
	p, bid, err := s.authorizeBoard(ctx, auth.ScopeStorageWrite, boardID)
	if err != nil {
		return nil, err
	}
	entry, err := s.backend.WriteFile(ctx, bid, path, data)
	if err != nil {
		return nil, err
	}

	summary := fmt.Sprintf("Wrote file %q (%d bytes)", entry.Path, entry.Size)
	s.recordAndPublish(ctx, p, bid, "storage.written", "file", entry.Path, summary, map[string]any{
		"board_id": bid,
		"path":     entry.Path,
		"size":     entry.Size,
	}, entry)
	return entry, nil
}

func (s *StorageService) DeleteFile(ctx context.Context, boardID, path string) error {
	p, bid, err := s.authorizeBoard(ctx, auth.ScopeStorageWrite, boardID)
	if err != nil {
		return err
	}
	if err := s.backend.DeleteFile(ctx, bid, path); err != nil {
		return err
	}

	summary := fmt.Sprintf("Deleted %q", path)
	s.recordAndPublish(ctx, p, bid, "storage.deleted", "file", path, summary, map[string]any{
		"board_id": bid,
		"path":     path,
	}, map[string]string{"path": path, "board_id": bid})
	return nil
}

func (s *StorageService) Stats(ctx context.Context, boardID string) (*domain.StorageStats, error) {
	_, bid, err := s.authorizeBoard(ctx, auth.ScopeStorageRead, boardID)
	if err != nil {
		return nil, err
	}
	return s.backend.Stats(ctx, bid)
}

func (s *StorageService) recordAndPublish(ctx context.Context, p auth.Principal, boardID, action, targetType, targetID, summary string, meta map[string]any, payload any) {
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
