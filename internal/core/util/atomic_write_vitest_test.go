// 原子写测试：内容完整替换、新建文件、跟随符号链接、保留权限、最后一步失败不丢旧内容。
// 来源：core/util/atomicWrite.vitest.ts
package util

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func leftoverAtomicTempFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	var leftovers []string
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			leftovers = append(leftovers, entry.Name())
		}
	}
	return leftovers
}

func TestWriteFileAtomically(t *testing.T) {
	t.Run("replaces the contents and leaves no temporary file behind", func(t *testing.T) {
		dir := t.TempDir()
		file := filepath.Join(dir, "state.json")
		if err := os.WriteFile(file, []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}

		if err := WriteFileAtomically(file, "new"); err != nil {
			t.Fatalf("WriteFileAtomically: %v", err)
		}

		got, _ := os.ReadFile(file)
		if string(got) != "new" {
			t.Errorf("contents = %q, want %q", got, "new")
		}
		if leftovers := leftoverAtomicTempFiles(t, dir); len(leftovers) != 0 {
			t.Errorf("leftover temp files: %v", leftovers)
		}
	})

	t.Run("creates a file that does not exist yet", func(t *testing.T) {
		dir := t.TempDir()
		file := filepath.Join(dir, "fresh.json")

		if err := WriteFileAtomically(file, "content"); err != nil {
			t.Fatalf("WriteFileAtomically: %v", err)
		}

		got, _ := os.ReadFile(file)
		if string(got) != "content" {
			t.Errorf("contents = %q, want %q", got, "content")
		}
		if leftovers := leftoverAtomicTempFiles(t, dir); len(leftovers) != 0 {
			t.Errorf("leftover temp files: %v", leftovers)
		}
	})

	t.Run("writes through a symlink instead of replacing it", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "real.json")
		link := filepath.Join(dir, "link.json")
		if err := os.WriteFile(target, []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, link); err != nil {
			t.Skipf("symlink unsupported: %v", err)
		}

		if err := WriteFileAtomically(link, "new"); err != nil {
			t.Fatalf("WriteFileAtomically: %v", err)
		}

		info, err := os.Lstat(link)
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Errorf("link is no longer a symlink: mode=%v err=%v", info.Mode(), err)
		}
		got, _ := os.ReadFile(target)
		if string(got) != "new" {
			t.Errorf("target contents = %q, want %q", got, "new")
		}
	})

	t.Run("keeps the mode of the file it replaces", func(t *testing.T) {
		dir := t.TempDir()
		file := filepath.Join(dir, "private.json")
		if err := os.WriteFile(file, []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(file, 0o600); err != nil {
			t.Fatal(err)
		}

		if err := WriteFileAtomically(file, "new"); err != nil {
			t.Fatalf("WriteFileAtomically: %v", err)
		}

		info, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		// Windows 没有 POSIX 权限位，只校验 Unix 上的模式保留。
		if runtime.GOOS != "windows" {
			if mode := info.Mode().Perm(); mode != 0o600 {
				t.Errorf("mode = %04o, want 0600", mode)
			}
		}
	})

	t.Run("keeps the previous contents and cleans up when the final step fails", func(t *testing.T) {
		dir := t.TempDir()
		file := filepath.Join(dir, "state.json")
		if err := os.WriteFile(file, []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
		original := renameFile
		renameFile = func(oldpath, newpath string) error {
			return errors.New("no space left on device")
		}
		defer func() { renameFile = original }()

		if err := WriteFileAtomically(file, "new"); err == nil {
			t.Fatal("expected error from failed rename")
		}
		got, _ := os.ReadFile(file)
		if string(got) != "old" {
			t.Errorf("contents = %q, want %q", got, "old")
		}
		if leftovers := leftoverAtomicTempFiles(t, dir); len(leftovers) != 0 {
			t.Errorf("leftover temp files: %v", leftovers)
		}
	})
}
