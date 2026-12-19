package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"fuda/internal/domain"
)

// LocalRootStorage implements domain.StorageBackend using Go 1.24+'s os.Root
// to enforce OS-level sandbox confinement and directory quota checks.
type LocalRootStorage struct {
	mu           sync.RWMutex
	baseDir      string
	root         *os.Root
	quotaBytes   int64
	maxReadBytes int64
}

func NewLocalRootStorage(baseDir string, quotaBytes, maxReadBytes int64) (*LocalRootStorage, error) {
	if err := os.MkdirAll(baseDir, 0o755); err != nil {
		return nil, fmt.Errorf("create storage dir: %w", err)
	}
	absDir, err := filepath.Abs(baseDir)
	if err != nil {
		return nil, fmt.Errorf("resolve storage dir: %w", err)
	}
	root, err := os.OpenRoot(absDir)
	if err != nil {
		return nil, fmt.Errorf("open os.Root: %w", err)
	}
	if quotaBytes <= 0 {
		quotaBytes = 100 * 1024 * 1024
	}
	if maxReadBytes <= 0 {
		maxReadBytes = 2 << 20
	}
	return &LocalRootStorage{
		baseDir:      absDir,
		root:         root,
		quotaBytes:   quotaBytes,
		maxReadBytes: maxReadBytes,
	}, nil
}

func (s *LocalRootStorage) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.root != nil {
		return s.root.Close()
	}
	return nil
}

// sanitizeRelPath converts a user-provided path into a clean relative slash path
// suitable for os.Root, rejecting traversal, null bytes, and absolute paths.
func sanitizeRelPath(raw string, allowRoot bool) (string, error) {
	if strings.ContainsRune(raw, '\x00') {
		return "", fmt.Errorf("%w: null byte in path", domain.ErrInvalidPath)
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "." || trimmed == "/" {
		if allowRoot {
			return ".", nil
		}
		return "", fmt.Errorf("%w: empty path", domain.ErrInvalidPath)
	}
	if filepath.IsAbs(trimmed) || filepath.VolumeName(trimmed) != "" {
		return "", fmt.Errorf("%w: absolute path not allowed", domain.ErrInvalidPath)
	}
	// Normalize backslashes before cleaning so Windows-style traversal is caught on all OSes.
	normalized := strings.ReplaceAll(trimmed, "\\", "/")
	if strings.HasPrefix(normalized, "/") {
		return "", fmt.Errorf("%w: leading slash not allowed", domain.ErrInvalidPath)
	}
	for _, seg := range strings.Split(normalized, "/") {
		if seg == ".." {
			return "", fmt.Errorf("%w: parent directory traversal not allowed", domain.ErrInvalidPath)
		}
	}
	cleaned := path.Clean(normalized)
	if cleaned == "." {
		if allowRoot {
			return ".", nil
		}
		return "", fmt.Errorf("%w: path resolves to root", domain.ErrInvalidPath)
	}
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", fmt.Errorf("%w: path escapes sandbox", domain.ErrInvalidPath)
	}
	return cleaned, nil
}

func (s *LocalRootStorage) ListFiles(ctx context.Context, dir string) ([]domain.FileEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	relDir, err := sanitizeRelPath(dir, true)
	if err != nil {
		return nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	if relDir != "." {
		info, err := s.root.Stat(relDir)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil, domain.ErrNotFound
			}
			return nil, mapRootErr(err)
		}
		if !info.IsDir() {
			return []domain.FileEntry{{
				Path:    relDir,
				Name:    info.Name(),
				IsDir:   false,
				Size:    info.Size(),
				ModTime: info.ModTime().UTC(),
			}}, nil
		}
	}

	entries := make([]domain.FileEntry, 0)
	rootFS := s.root.FS()
	err = fs.WalkDir(rootFS, relDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if p == "." || p == relDir {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		entries = append(entries, domain.FileEntry{
			Path:    p,
			Name:    d.Name(),
			IsDir:   d.IsDir(),
			Size:    info.Size(),
			ModTime: info.ModTime().UTC(),
		})
		return nil
	})
	if err != nil {
		return nil, mapRootErr(err)
	}

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return entries[i].Path < entries[j].Path
	})
	return entries, nil
}

func (s *LocalRootStorage) ReadFile(ctx context.Context, filePath string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	relPath, err := sanitizeRelPath(filePath, false)
	if err != nil {
		return nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	f, err := s.root.Open(relPath)
	if err != nil {
		return nil, mapRootErr(err)
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return nil, mapRootErr(err)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("%w: path is a directory", domain.ErrInvalidPath)
	}
	if info.Size() > s.maxReadBytes {
		return nil, fmt.Errorf("%w: file exceeds max read size (%d bytes)", domain.ErrInvalidInput, s.maxReadBytes)
	}

	data, err := io.ReadAll(io.LimitReader(f, s.maxReadBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read file: %w", err)
	}
	if int64(len(data)) > s.maxReadBytes {
		return nil, fmt.Errorf("%w: file exceeds max read size (%d bytes)", domain.ErrInvalidInput, s.maxReadBytes)
	}
	return data, nil
}

func (s *LocalRootStorage) WriteFile(ctx context.Context, filePath string, data []byte) (*domain.FileEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	relPath, err := sanitizeRelPath(filePath, false)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	var existingSize int64
	if info, err := s.root.Lstat(relPath); err == nil {
		if info.IsDir() {
			return nil, fmt.Errorf("%w: cannot overwrite directory with file", domain.ErrInvalidPath)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("%w: refusing to write through symlink", domain.ErrInvalidPath)
		}
		existingSize = info.Size()
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, mapRootErr(err)
	}

	usedBytes, _, err := s.calculateUsageLocked()
	if err != nil {
		return nil, fmt.Errorf("calculate storage usage: %w", err)
	}
	newTotal := usedBytes - existingSize + int64(len(data))
	if newTotal > s.quotaBytes {
		return nil, fmt.Errorf("%w: %d bytes required exceeds quota of %d bytes (currently %d bytes used)",
			domain.ErrQuotaExceeded, int64(len(data)), s.quotaBytes, usedBytes)
	}

	parent := path.Dir(relPath)
	if parent != "." && parent != "" {
		if err := mkdirAllInRoot(s.root, parent, 0o755); err != nil {
			return nil, mapRootErr(err)
		}
	}

	f, err := s.root.OpenFile(relPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return nil, mapRootErr(err)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("write file: %w", err)
	}
	if err := f.Close(); err != nil {
		return nil, fmt.Errorf("close file: %w", err)
	}

	info, err := s.root.Stat(relPath)
	if err != nil {
		return nil, mapRootErr(err)
	}
	return &domain.FileEntry{
		Path:    relPath,
		Name:    info.Name(),
		IsDir:   false,
		Size:    info.Size(),
		ModTime: info.ModTime().UTC(),
	}, nil
}

func (s *LocalRootStorage) DeleteFile(ctx context.Context, filePath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	relPath, err := sanitizeRelPath(filePath, false)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	info, err := s.root.Lstat(relPath)
	if err != nil {
		return mapRootErr(err)
	}
	if info.IsDir() {
		if err := removeAllInRoot(s.root, relPath); err != nil {
			return mapRootErr(err)
		}
		return nil
	}
	if err := s.root.Remove(relPath); err != nil {
		return mapRootErr(err)
	}
	return nil
}

func (s *LocalRootStorage) Stats(ctx context.Context) (*domain.StorageStats, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	usedBytes, fileCount, err := s.calculateUsageLocked()
	if err != nil {
		return nil, fmt.Errorf("calculate storage stats: %w", err)
	}
	return &domain.StorageStats{
		UsedBytes:  usedBytes,
		QuotaBytes: s.quotaBytes,
		FileCount:  fileCount,
	}, nil
}

func (s *LocalRootStorage) calculateUsageLocked() (int64, int, error) {
	var total int64
	var count int
	err := fs.WalkDir(s.root.FS(), ".", func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Mode().IsRegular() {
			total += info.Size()
			count++
		}
		return nil
	})
	return total, count, err
}

// mkdirAllInRoot creates nested directories inside os.Root using only Go 1.24 os.Root methods.
func mkdirAllInRoot(root *os.Root, relDir string, perm os.FileMode) error {
	parts := strings.Split(relDir, "/")
	cur := ""
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		if cur == "" {
			cur = part
		} else {
			cur = cur + "/" + part
		}
		info, err := root.Stat(cur)
		if err == nil {
			if !info.IsDir() {
				return fmt.Errorf("%w: %q exists and is not a directory", domain.ErrInvalidPath, cur)
			}
			continue
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err := root.Mkdir(cur, perm); err != nil {
			return err
		}
	}
	return nil
}

// removeAllInRoot removes a directory and its children strictly through os.Root (Go 1.24 compatible).
func removeAllInRoot(root *os.Root, relDir string) error {
	f, err := root.Open(relDir)
	if err != nil {
		return err
	}
	entries, readErr := f.ReadDir(-1)
	_ = f.Close()
	if readErr != nil {
		return readErr
	}
	for _, entry := range entries {
		child := relDir + "/" + entry.Name()
		if entry.IsDir() {
			if err := removeAllInRoot(root, child); err != nil {
				return err
			}
		} else {
			if err := root.Remove(child); err != nil {
				return err
			}
		}
	}
	return root.Remove(relDir)
}

func mapRootErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return domain.ErrNotFound
	}
	if errors.Is(err, domain.ErrInvalidPath) || errors.Is(err, domain.ErrQuotaExceeded) || errors.Is(err, domain.ErrInvalidInput) {
		return err
	}
	if strings.Contains(err.Error(), "escapes from parent") || strings.Contains(err.Error(), "invalid path") {
		return fmt.Errorf("%w: %v", domain.ErrInvalidPath, err)
	}
	return err
}
