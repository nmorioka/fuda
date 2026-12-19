package service

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"fuda/internal/auth"
	"fuda/internal/domain"
)

type StorageService struct {
	backend domain.StorageBackend
	audit   domain.AuditRepository
	bus     domain.EventBus
}

func NewStorageService(backend domain.StorageBackend, audit domain.AuditRepository, bus domain.EventBus) *StorageService {
	return &StorageService{
		backend: backend,
		audit:   audit,
		bus:     bus,
	}
}

func (s *StorageService) ListFiles(ctx context.Context, dir string) ([]domain.FileEntry, error) {
	if _, err := auth.RequireScope(ctx, auth.ScopeStorageRead); err != nil {
		return nil, err
	}
	return s.backend.ListFiles(ctx, dir)
}

func (s *StorageService) ReadFile(ctx context.Context, path string) ([]byte, error) {
	if _, err := auth.RequireScope(ctx, auth.ScopeStorageRead); err != nil {
		return nil, err
	}
	return s.backend.ReadFile(ctx, path)
}

func (s *StorageService) WriteFile(ctx context.Context, path string, data []byte) (*domain.FileEntry, error) {
	p, err := auth.RequireScope(ctx, auth.ScopeStorageWrite)
	if err != nil {
		return nil, err
	}
	entry, err := s.backend.WriteFile(ctx, path, data)
	if err != nil {
		return nil, err
	}

	summary := fmt.Sprintf("Wrote file %q (%d bytes)", entry.Path, entry.Size)
	s.recordAndPublish(ctx, p, "storage.written", "file", entry.Path, summary, map[string]any{
		"path": entry.Path,
		"size": entry.Size,
	}, entry)
	return entry, nil
}

func (s *StorageService) DeleteFile(ctx context.Context, path string) error {
	p, err := auth.RequireScope(ctx, auth.ScopeStorageWrite)
	if err != nil {
		return err
	}
	if err := s.backend.DeleteFile(ctx, path); err != nil {
		return err
	}

	summary := fmt.Sprintf("Deleted %q", path)
	s.recordAndPublish(ctx, p, "storage.deleted", "file", path, summary, map[string]any{
		"path": path,
	}, map[string]string{"path": path})
	return nil
}

func (s *StorageService) Stats(ctx context.Context) (*domain.StorageStats, error) {
	if _, err := auth.RequireScope(ctx, auth.ScopeStorageRead); err != nil {
		return nil, err
	}
	return s.backend.Stats(ctx)
}

func (s *StorageService) recordAndPublish(ctx context.Context, p auth.Principal, action, targetType, targetID, summary string, meta map[string]any, payload any) {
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
