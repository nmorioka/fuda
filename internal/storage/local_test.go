package storage_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"fuda/internal/domain"
	"fuda/internal/storage"
)

func TestLocalRootStorageCRUDAndQuota(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "default", "storage")

	st, err := storage.NewLocalRootStorage(dir, 100, 1024)
	if err != nil {
		t.Fatalf("NewLocalRootStorage failed: %v", err)
	}
	defer st.Close()

	// Write nested file
	entry, err := st.WriteFile(ctx, "notes/plan.md", []byte("hello world"))
	if err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	if entry.Path != "notes/plan.md" || entry.Size != 11 {
		t.Fatalf("unexpected file entry: %+v", entry)
	}

	// Read back
	data, err := st.ReadFile(ctx, "notes/plan.md")
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	if string(data) != "hello world" {
		t.Fatalf("unexpected content: %q", string(data))
	}

	// List files
	files, err := st.ListFiles(ctx, "")
	if err != nil {
		t.Fatalf("ListFiles failed: %v", err)
	}
	if len(files) < 2 {
		t.Fatalf("expected dir + file in listing, got %+v", files)
	}

	// Quota exceeded check (100 byte quota)
	big := make([]byte, 95)
	if _, err := st.WriteFile(ctx, "too-big.bin", big); !errors.Is(err, domain.ErrQuotaExceeded) {
		t.Fatalf("expected ErrQuotaExceeded, got %v", err)
	}

	// Overwriting existing file should credit old size against quota
	replacement := make([]byte, 95)
	if _, err := st.WriteFile(ctx, "notes/plan.md", replacement); err != nil {
		t.Fatalf("expected overwrite within quota to succeed, got %v", err)
	}

	stats, err := st.Stats(ctx)
	if err != nil {
		t.Fatalf("Stats failed: %v", err)
	}
	if stats.UsedBytes != 95 || stats.FileCount != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}

	// Delete file
	if err := st.DeleteFile(ctx, "notes/plan.md"); err != nil {
		t.Fatalf("DeleteFile failed: %v", err)
	}
	if _, err := st.ReadFile(ctx, "notes/plan.md"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}

func TestLocalRootStoragePathTraversalAndSymlinkEscape(t *testing.T) {
	ctx := context.Background()
	parentDir := t.TempDir()
	outsideFile := filepath.Join(parentDir, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("top-secret"), 0o600); err != nil {
		t.Fatalf("write outside file: %v", err)
	}

	sandboxDir := filepath.Join(parentDir, "sandbox")
	st, err := storage.NewLocalRootStorage(sandboxDir, 1024*1024, 1024*1024)
	if err != nil {
		t.Fatalf("NewLocalRootStorage failed: %v", err)
	}
	defer st.Close()

	badPaths := []string{
		"../secret.txt",
		"sub/../../secret.txt",
		"..\\secret.txt",
		"/etc/passwd",
		"bad\x00name.txt",
		"",
	}
	for _, p := range badPaths {
		if _, err := st.ReadFile(ctx, p); !errors.Is(err, domain.ErrInvalidPath) {
			t.Errorf("ReadFile(%q): expected ErrInvalidPath, got %v", p, err)
		}
		if _, err := st.WriteFile(ctx, p, []byte("x")); !errors.Is(err, domain.ErrInvalidPath) {
			t.Errorf("WriteFile(%q): expected ErrInvalidPath, got %v", p, err)
		}
		if err := st.DeleteFile(ctx, p); !errors.Is(err, domain.ErrInvalidPath) {
			t.Errorf("DeleteFile(%q): expected ErrInvalidPath, got %v", p, err)
		}
	}

	// Verify os.Root blocks symlinks pointing outside the sandbox.
	if runtime.GOOS != "windows" {
		linkPath := filepath.Join(sandboxDir, "escape.txt")
		if err := os.Symlink(outsideFile, linkPath); err != nil {
			t.Fatalf("create symlink: %v", err)
		}
		if _, err := st.ReadFile(ctx, "escape.txt"); err == nil {
			t.Fatalf("expected os.Root to reject symlink escaping sandbox on ReadFile")
		}
		if _, err := st.WriteFile(ctx, "escape.txt", []byte("pwn")); err == nil {
			t.Fatalf("expected symlink write to be rejected")
		}
	}
}
