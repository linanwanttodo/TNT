// 工作区路径解析测试：相对路径逃逸、兄弟目录前缀、符号链接逃逸与绝对路径。
// 来源：core/util/pathResolver.vitest.ts
package util

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

type fakePathIDE struct {
	core.IDE
	workspaceDirs []string
}

func (f fakePathIDE) GetWorkspaceDirs(context.Context) ([]string, error) {
	return f.workspaceDirs, nil
}

func (f fakePathIDE) FileExists(context.Context, string) (bool, error) {
	// 所有路径都被视为存在，模拟真实文件系统里存在 /etc/passwd 的情况。
	return true, nil
}

func fileURLForPath(t *testing.T, path string) string {
	t.Helper()
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(path)}
	return u.String()
}

func TestResolveInputPath(t *testing.T) {
	ctx := context.Background()

	t.Run("does not resolve a relative path that escapes the workspace", func(t *testing.T) {
		ide := fakePathIDE{workspaceDirs: []string{"file:///workspace/proj"}}
		resolved, err := ResolveRelativePathInDir(ctx, "../../etc/passwd", ide)
		if err != nil {
			t.Fatal(err)
		}
		if resolved != "" {
			t.Errorf("resolveRelativePathInDir = %q, want empty", resolved)
		}
		got, err := ResolveInputPath(ctx, ide, "../../etc/passwd")
		if err != nil {
			t.Fatal(err)
		}
		if got != nil {
			t.Errorf("resolveInputPath = %#v, want nil", got)
		}
	})

	t.Run("does not treat a sibling directory sharing the workspace prefix as inside", func(t *testing.T) {
		ide := fakePathIDE{workspaceDirs: []string{"file:///workspace/proj"}}
		resolved, err := ResolveRelativePathInDir(ctx, "../project2/secret.txt", ide)
		if err != nil {
			t.Fatal(err)
		}
		if resolved != "" {
			t.Errorf("resolveRelativePathInDir = %q, want empty", resolved)
		}
		got, err := ResolveInputPath(ctx, ide, "../project2/secret.txt")
		if err != nil {
			t.Fatal(err)
		}
		if got != nil {
			t.Errorf("resolveInputPath = %#v, want nil", got)
		}
	})

	t.Run("still resolves a relative path inside the workspace", func(t *testing.T) {
		ide := fakePathIDE{workspaceDirs: []string{"file:///workspace/proj"}}
		got, err := ResolveInputPath(ctx, ide, "src/index.ts")
		if err != nil {
			t.Fatal(err)
		}
		want := &ResolvedPath{
			URI:               "file:///workspace/proj/src/index.ts",
			DisplayPath:       "src/index.ts",
			IsAbsolute:        false,
			IsWithinWorkspace: true,
		}
		if got == nil || *got != *want {
			t.Errorf("got %#v, want %#v", got, want)
		}
	})

	t.Run("marks a symlink that escapes the workspace as outside", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("symlink creation needs privileges on Windows")
		}
		root := t.TempDir()
		workspace := filepath.Join(root, "workspace")
		if err := os.Mkdir(workspace, 0o755); err != nil {
			t.Fatal(err)
		}
		outside := filepath.Join(root, "outside.txt")
		if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(workspace, "link.txt")
		if err := os.Symlink(outside, link); err != nil {
			t.Skipf("symlink unsupported: %v", err)
		}
		ide := fakePathIDE{workspaceDirs: []string{fileURLForPath(t, workspace)}}

		absolute, err := ResolveInputPath(ctx, ide, link)
		if err != nil {
			t.Fatal(err)
		}
		if absolute == nil || absolute.IsWithinWorkspace {
			t.Errorf("absolute = %#v, want isWithinWorkspace false", absolute)
		}
		relative, err := ResolveInputPath(ctx, ide, "link.txt")
		if err != nil {
			t.Fatal(err)
		}
		if relative == nil || relative.IsWithinWorkspace {
			t.Errorf("relative = %#v, want isWithinWorkspace false", relative)
		}
	})

	t.Run("marks an absolute path outside the workspace as outside", func(t *testing.T) {
		ide := fakePathIDE{workspaceDirs: []string{"file:///workspace/proj"}}
		got, err := ResolveInputPath(ctx, ide, "/etc/passwd")
		if err != nil {
			t.Fatal(err)
		}
		wantURI := "file:///etc/passwd"
		if runtime.GOOS == "windows" {
			// Windows 上 "/etc/passwd" 会解析到当前盘根路径（如 D:/etc/passwd）。
			if abs, absErr := filepath.Abs(filepath.FromSlash("/etc/passwd")); absErr == nil {
				wantURI = LocalPathToUri(abs)
			}
		}
		want := &ResolvedPath{
			URI:               wantURI,
			DisplayPath:       "/etc/passwd",
			IsAbsolute:        true,
			IsWithinWorkspace: false,
		}
		if got == nil || *got != *want {
			t.Errorf("got %#v, want %#v", got, want)
		}
	})
}
