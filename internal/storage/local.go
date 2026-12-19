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

// LocalRootStorage implements domain.StorageBackend using per-board Go 1.24+ os.Root handles
// to enforce OS-level sandbox confinement per board and workspace-wide quota checks.
type LocalRootStorage struct {
	mu           sync.RWMutex
	baseDir      string
	roots        map[string]*os.Root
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
	if quotaBytes <= 0 {
		quotaBytes = 100 * 1024 * 1024
	}
	if maxReadBytes <= 0 {
		maxReadBytes = 2 << 20
	}
	st := &LocalRootStorage{
		baseDir:      absDir,
		roots:        make(map[string]*os.Root),
		quotaBytes:   quotaBytes,
		maxReadBytes: maxReadBytes,
	}
	// Pre-open the default board sandbox root so it exists on startup.
	if _, err := st.getOrOpenRootLocked(domain.DefaultBoardID); err != nil {
		return nil, err
	}
	return st, nil
}

func (s *LocalRootStorage) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var firstErr error
	for id, root := range s.roots {
		if err := root.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
		delete(s.roots, id)
	}
	return firstErr
}

func normalizeBoardID(boardID string) (string, error) {
	id := strings.TrimSpace(boardID)
	if id == "" {
		return domain.DefaultBoardID, nil
	}
	if !domain.ValidBoardID(id) {
		return "", fmt.Errorf("%w: invalid board id %q", domain.ErrInvalidPath, id)
	}
	return id, nil
}

func (s *LocalRootStorage) getOrOpenRootLocked(boardID string) (*os.Root, error) {
	if root, ok := s.roots[boardID]; ok {
		return root, nil
	}
	boardDir := filepath.Join(s.baseDir, boardID)
	if err := os.MkdirAll(boardDir, 0o755); err != nil {
		return nil, fmt.Errorf("create board storage dir: %w", err)
	}
	root, err := os.OpenRoot(boardDir)
	if err != nil {
		return nil, fmt.Errorf("open board os.Root: %w", err)
	}
	s.roots[boardID] = root
	return root, nil
}

func (s *LocalRootStorage) getOrOpenRoot(boardID string) (*os.Root, error) {
	s.mu.RLock()
	if root, ok := s.roots[boardID]; ok {
		s.mu.RUnlock()
		return root, nil
	}
	s.mu.RUnlock()

	s.mu.Lock()
	defer s.mu.Unlock()
	return s.getOrOpenRootLocked(boardID)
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

func (s *LocalRootStorage) ListFiles(ctx context.Context, boardID, dir string) ([]domain.FileEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	bid, err := normalizeBoardID(boardID)
	if err != nil {
		return nil, err
	}
	relDir, err := sanitizeRelPath(dir, true)
	if err != nil {
		return nil, err
	}

	root, err := s.getOrOpenRoot(bid)
	if err != nil {
		return nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	if relDir != "." {
		info, err := root.Stat(relDir)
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
	rootFS := root.FS()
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

func (s *LocalRootStorage) ReadFile(ctx context.Context, boardID, filePath string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	bid, err := normalizeBoardID(boardID)
	if err != nil {
		return nil, err
	}
	relPath, err := sanitizeRelPath(filePath, false)
	if err != nil {
		return nil, err
	}

	root, err := s.getOrOpenRoot(bid)
	if err != nil {
		return nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	f, err := root.Open(relPath)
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

// OpenFile opens a file inside the board's os.Root sandbox for streaming reads (downloads / previews).
func (s *LocalRootStorage) OpenFile(ctx context.Context, boardID, filePath string) (io.ReadCloser, *domain.FileEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	bid, err := normalizeBoardID(boardID)
	if err != nil {
		return nil, nil, err
	}
	relPath, err := sanitizeRelPath(filePath, false)
	if err != nil {
		return nil, nil, err
	}

	root, err := s.getOrOpenRoot(bid)
	if err != nil {
		return nil, nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	f, err := root.Open(relPath)
	if err != nil {
		return nil, nil, mapRootErr(err)
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, nil, mapRootErr(err)
	}
	if info.IsDir() {
		_ = f.Close()
		return nil, nil, fmt.Errorf("%w: path is a directory", domain.ErrInvalidPath)
	}
	return f, &domain.FileEntry{
		Path:    relPath,
		Name:    info.Name(),
		IsDir:   false,
		Size:    info.Size(),
		ModTime: info.ModTime().UTC(),
	}, nil
}

func (s *LocalRootStorage) WriteFile(ctx context.Context, boardID, filePath string, data []byte) (*domain.FileEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	bid, err := normalizeBoardID(boardID)
	if err != nil {
		return nil, err
	}
	relPath, err := sanitizeRelPath(filePath, false)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	root, err := s.getOrOpenRootLocked(bid)
	if err != nil {
		return nil, err
	}

	var existingSize int64
	if info, err := root.Lstat(relPath); err == nil {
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

	totalUsed, err := s.calculateWorkspaceUsageLocked()
	if err != nil {
		return nil, fmt.Errorf("calculate workspace storage usage: %w", err)
	}
	newTotal := totalUsed - existingSize + int64(len(data))
	if newTotal > s.quotaBytes {
		return nil, fmt.Errorf("%w: %d bytes required exceeds quota of %d bytes (currently %d bytes used)",
			domain.ErrQuotaExceeded, int64(len(data)), s.quotaBytes, totalUsed)
	}

	parent := path.Dir(relPath)
	if parent != "." && parent != "" {
		if err := mkdirAllInRoot(root, parent, 0o755); err != nil {
			return nil, mapRootErr(err)
		}
	}

	f, err := root.OpenFile(relPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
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

	info, err := root.Stat(relPath)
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

func (s *LocalRootStorage) DeleteFile(ctx context.Context, boardID, filePath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	bid, err := normalizeBoardID(boardID)
	if err != nil {
		return err
	}
	relPath, err := sanitizeRelPath(filePath, false)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	root, err := s.getOrOpenRootLocked(bid)
	if err != nil {
		return err
	}

	info, err := root.Lstat(relPath)
	if err != nil {
		return mapRootErr(err)
	}
	if info.IsDir() {
		if err := removeAllInRoot(root, relPath); err != nil {
			return mapRootErr(err)
		}
		return nil
	}
	if err := root.Remove(relPath); err != nil {
		return mapRootErr(err)
	}
	return nil
}

func (s *LocalRootStorage) DeleteBoard(ctx context.Context, boardID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	bid, err := normalizeBoardID(boardID)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if root, ok := s.roots[bid]; ok {
		_ = root.Close()
		delete(s.roots, bid)
	}
	boardDir := filepath.Join(s.baseDir, bid)
	if err := os.RemoveAll(boardDir); err != nil {
		return fmt.Errorf("remove board storage dir: %w", err)
	}
	return nil
}

func (s *LocalRootStorage) Stats(ctx context.Context, boardID string) (*domain.StorageStats, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	bid, err := normalizeBoardID(boardID)
	if err != nil {
		return nil, err
	}

	root, err := s.getOrOpenRoot(bid)
	if err != nil {
		return nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	boardBytes, fileCount, err := calculateRootUsage(root)
	if err != nil {
		return nil, fmt.Errorf("calculate board storage stats: %w", err)
	}
	totalBytes, err := s.calculateWorkspaceUsageLocked()
	if err != nil {
		return nil, fmt.Errorf("calculate workspace storage stats: %w", err)
	}
	return &domain.StorageStats{
		BoardID:        bid,
		UsedBytes:      boardBytes,
		TotalUsedBytes: totalBytes,
		QuotaBytes:     s.quotaBytes,
		FileCount:      fileCount,
	}, nil
}

func calculateRootUsage(root *os.Root) (int64, int, error) {
	var total int64
	var count int
	err := fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, walkErr error) error {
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

func (s *LocalRootStorage) calculateWorkspaceUsageLocked() (int64, error) {
	var total int64
	err := filepath.WalkDir(s.baseDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if errors.Is(walkErr, fs.ErrNotExist) {
				return nil
			}
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if info.Mode().IsRegular() {
			total += info.Size()
		}
		return nil
	})
	return total, err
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
