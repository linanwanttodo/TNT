// 工作区文件服务测试：符号链接逃逸拒绝、编辑器服务读写与回退、缺失文件返回 nil。
// 来源：core/tools/workspaceFiles.vitest.ts
package tools

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

type fakeWorkspaceFileService struct {
	read        func(string) (string, error)
	write       func(string, string) error
	writes      []struct{ path, content string }
	authoritive bool
}

func (f *fakeWorkspaceFileService) ReadTextFile(absolutePath string) (string, error) {
	return f.read(absolutePath)
}

func (f *fakeWorkspaceFileService) WriteTextFile(absolutePath, content string) error {
	if err := f.write(absolutePath, content); err != nil {
		return err
	}
	f.writes = append(f.writes, struct{ path, content string }{absolutePath, content})
	return nil
}

func (f *fakeWorkspaceFileService) Authoritative() bool { return f.authoritive }

func workspaceContext(root string) context.Context {
	return util.RunInWorkspaceScope(context.Background(), root, func(ctx context.Context) context.Context {
		return ctx
	})
}

func TestWorkspaceFileServiceRefusesSymlinkOutsideWorkspace(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secret, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(root, "link.txt")); err != nil {
		t.Fatal(err)
	}

	ctx := workspaceContext(root)
	_, err := WriteWorkspaceTextFile(ctx, "link.txt", "pwned", nil)
	if err == nil || !strings.Contains(err.Error(), "outside the workspace") {
		t.Fatalf("err = %v, want outside the workspace", err)
	}
	got, _ := os.ReadFile(secret)
	if string(got) != "original" {
		t.Fatalf("secret = %q, want original", got)
	}
}

func TestWorkspaceFileServiceReadsAndWritesThroughInstalledClient(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "virtual.ts")
	service := &fakeWorkspaceFileService{
		read: func(string) (string, error) { return "editor buffer", nil },
		write: func(string, string) error {
			return nil
		},
	}
	SetWorkspaceFileService(service)
	t.Cleanup(func() { SetWorkspaceFileService(nil) })

	read, err := ReadWorkspaceTextFile(context.Background(), file)
	if err != nil {
		t.Fatalf("ReadWorkspaceTextFile err = %v", err)
	}
	if read.Content != "editor buffer" || !read.Client {
		t.Fatalf("read = %+v", read)
	}
	written, err := WriteWorkspaceTextFile(context.Background(), file, "new text", nil)
	if err != nil {
		t.Fatalf("WriteWorkspaceTextFile err = %v", err)
	}
	if written.RealPath != file || !written.Client {
		t.Fatalf("written = %+v", written)
	}
	if len(service.writes) != 1 || service.writes[0].path != file || service.writes[0].content != "new text" {
		t.Fatalf("writes = %+v", service.writes)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("file should not exist on disk, stat err = %v", err)
	}
}

func TestWorkspaceFileServiceFallsBackToLocalFileWhenClientRefuses(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "local.txt")
	if err := os.WriteFile(file, []byte("on disk"), 0o644); err != nil {
		t.Fatal(err)
	}
	SetWorkspaceFileService(&fakeWorkspaceFileService{
		read:  func(string) (string, error) { return "", errors.New("not open in the editor") },
		write: func(string, string) error { return errors.New("read-only editor") },
	})
	t.Cleanup(func() { SetWorkspaceFileService(nil) })

	read, err := ReadWorkspaceTextFile(context.Background(), file)
	if err != nil {
		t.Fatalf("ReadWorkspaceTextFile err = %v", err)
	}
	if read.Content != "on disk" || read.Client {
		t.Fatalf("read = %+v", read)
	}
	if _, err := WriteWorkspaceTextFile(context.Background(), file, "written locally", nil); err != nil {
		t.Fatalf("WriteWorkspaceTextFile err = %v", err)
	}
	got, _ := os.ReadFile(file)
	if string(got) != "written locally" {
		t.Fatalf("file = %q", got)
	}
}

func TestWorkspaceFileServiceReturnsNilForMissingFile(t *testing.T) {
	root := t.TempDir()
	if got := ReadWorkspaceTextFileIfExists(context.Background(), filepath.Join(root, "missing.txt")); got != nil {
		t.Fatalf("got = %+v, want nil", got)
	}
}
