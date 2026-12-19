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

	// Write nested file in default board
	entry, err := st.WriteFile(ctx, domain.DefaultBoardID, "notes/plan.md", []byte("hello world"))
	if err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	if entry.Path != "notes/plan.md" || entry.Size != 11 {
		t.Fatalf("unexpected file entry: %+v", entry)
	}

	// Read back
	data, err := st.ReadFile(ctx, domain.DefaultBoardID, "notes/plan.md")
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	if string(data) != "hello world" {
		t.Fatalf("unexpected content: %q", string(data))
	}

	// Board isolation: project-a cannot see default's files
	otherFiles, err := st.ListFiles(ctx, "project-a", "")
	if err != nil || len(otherFiles) != 0 {
		t.Fatalf("expected empty storage for project-a, got %+v (err=%v)", otherFiles, err)
	}

	// List files
	files, err := st.ListFiles(ctx, domain.DefaultBoardID, "")
	if err != nil {
		t.Fatalf("ListFiles failed: %v", err)
	}
	if len(files) < 2 {
		t.Fatalf("expected dir + file in listing, got %+v", files)
	}

	// Workspace quota check across boards (100 byte quota, 11 bytes used in default)
	big := make([]byte, 95)
	if _, err := st.WriteFile(ctx, "project-a", "too-big.bin", big); !errors.Is(err, domain.ErrQuotaExceeded) {
		t.Fatalf("expected ErrQuotaExceeded across boards, got %v", err)
	}

	// Overwriting existing file should credit old size against quota
	replacement := make([]byte, 95)
	if _, err := st.WriteFile(ctx, domain.DefaultBoardID, "notes/plan.md", replacement); err != nil {
		t.Fatalf("expected overwrite within quota to succeed, got %v", err)
	}

	stats, err := st.Stats(ctx, domain.DefaultBoardID)
	if err != nil {
		t.Fatalf("Stats failed: %v", err)
	}
	if stats.UsedBytes != 95 || stats.TotalUsedBytes != 95 || stats.FileCount != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}

	// Delete file
	if err := st.DeleteFile(ctx, domain.DefaultBoardID, "notes/plan.md"); err != nil {
		t.Fatalf("DeleteFile failed: %v", err)
	}
	if _, err := st.ReadFile(ctx, domain.DefaultBoardID, "notes/plan.md"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}

	// Write in project-a then delete board storage
	if _, err := st.WriteFile(ctx, "project-a", "a.txt", []byte("abc")); err != nil {
		t.Fatalf("write project-a: %v", err)
	}
	if err := st.DeleteBoard(ctx, "project-a"); err != nil {
		t.Fatalf("DeleteBoard failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "project-a")); !os.IsNotExist(err) {
		t.Fatalf("expected project-a dir to be removed, got err=%v", err)
	}
}

func TestLocalRootStoragePathTraversalAndCrossBoardSymlinkEscape(t *testing.T) {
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

	// Write a secret file in board-b
	if _, err := st.WriteFile(ctx, "board-b", "private.txt", []byte("board-b-secret")); err != nil {
		t.Fatalf("write board-b: %v", err)
	}
	// Ensure board-a exists
	if _, err := st.Stats(ctx, "board-a"); err != nil {
		t.Fatalf("stats board-a: %v", err)
	}

	badPaths := []string{
		"../secret.txt",
		"../board-b/private.txt",
		"sub/../../secret.txt",
		"..\\secret.txt",
		"/etc/passwd",
		"bad\x00name.txt",
		"",
	}
	for _, p := range badPaths {
		if _, err := st.ReadFile(ctx, "board-a", p); !errors.Is(err, domain.ErrInvalidPath) {
			t.Errorf("ReadFile(%q): expected ErrInvalidPath, got %v", p, err)
		}
		if _, err := st.WriteFile(ctx, "board-a", p, []byte("x")); !errors.Is(err, domain.ErrInvalidPath) {
			t.Errorf("WriteFile(%q): expected ErrInvalidPath, got %v", p, err)
		}
		if err := st.DeleteFile(ctx, "board-a", p); !errors.Is(err, domain.ErrInvalidPath) {
			t.Errorf("DeleteFile(%q): expected ErrInvalidPath, got %v", p, err)
		}
	}

	// Verify os.Root blocks symlinks pointing outside the board's sandbox (including into another board).
	if runtime.GOOS != "windows" {
		linkOutside := filepath.Join(sandboxDir, "board-a", "escape.txt")
		if err := os.Symlink(outsideFile, linkOutside); err != nil {
			t.Fatalf("create symlink: %v", err)
		}
		if _, err := st.ReadFile(ctx, "board-a", "escape.txt"); err == nil {
			t.Fatalf("expected os.Root to reject symlink escaping sandbox on ReadFile")
		}

		linkOtherBoard := filepath.Join(sandboxDir, "board-a", "cross.txt")
		if err := os.Symlink(filepath.Join(sandboxDir, "board-b", "private.txt"), linkOtherBoard); err != nil {
			t.Fatalf("create cross-board symlink: %v", err)
		}
		if _, err := st.ReadFile(ctx, "board-a", "cross.txt"); err == nil {
			t.Fatalf("expected os.Root to reject cross-board symlink")
		}
	}
}
