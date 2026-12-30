// 目录列举实现测试：路径归一与输出截断提示。
// 来源：core/tools/implementations/lsTool.vitest.ts
package implementations

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

type lsTestIDE struct {
	core.IDE
	workspaceDirs []string
}

func (f *lsTestIDE) FileExists(context.Context, string) (bool, error) { return true, nil }
func (f *lsTestIDE) GetWorkspaceDirs(context.Context) ([]string, error) {
	return f.workspaceDirs, nil
}

func TestResolveLsToolDirPath(t *testing.T) {
	cases := []struct {
		input string
		want  string
	}{
		{"", "."},
		{".", "."},
		{"./hi", "./hi"},
		{`path\to\dir`, "path/to/dir"},
		{"path/to/dir", "path/to/dir"},
		{".tnt/rules", ".tnt/rules"},
		{".git", ".git"},
		{"..", ".."},
		{"../foo", "../foo"},
	}
	for _, tc := range cases {
		if got := ResolveLsToolDirPath(tc.input); got != tc.want {
			t.Fatalf("ResolveLsToolDirPath(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func withLsWalkDir(t *testing.T, fn func(ctx context.Context, ide core.IDE, dirURI string, recursive bool) ([]string, error)) {
	t.Helper()
	original := lsWalkDirFn
	lsWalkDirFn = fn
	t.Cleanup(func() { lsWalkDirFn = original })
}

func TestLSToolImpl(t *testing.T) {
	mockExtras := core.ToolExtras{IDE: &lsTestIDE{workspaceDirs: []string{"dir1"}}}

	t.Run("truncates output when entries exceed MAX_LS_TOOL_LINES", func(t *testing.T) {
		mockEntries := make([]string, 250)
		for i := range mockEntries {
			mockEntries[i] = fmt.Sprintf("file%d.txt", i)
		}
		withLsWalkDir(t, func(context.Context, core.IDE, string, bool) ([]string, error) {
			return mockEntries, nil
		})
		result, err := LSToolImpl(context.Background(), map[string]any{"dirPath": "testDir", "recursive": true}, mockExtras)
		if err != nil {
			t.Fatal(err)
		}
		if len(result) != 2 {
			t.Fatalf("len = %d, want 2", len(result))
		}
		if !strings.Contains(result[0].Content, "file1.txt") || !strings.Contains(result[0].Content, "file199.txt") {
			t.Fatalf("content missing expected entries")
		}
		if !strings.Contains(result[1].Content, "Try using a non-recursive search") {
			t.Fatalf("warning = %q", result[1].Content)
		}
		if !strings.Contains(result[1].Content, "50 ls entries were truncated") {
			t.Fatalf("warning = %q", result[1].Content)
		}
		if lines := strings.Split(result[0].Content, "\n"); len(lines) != 200 {
			t.Fatalf("line count = %d, want 200", len(lines))
		}
	})

	t.Run("shows truncation message without suggestion for non-recursive search", func(t *testing.T) {
		mockEntries := make([]string, 250)
		for i := range mockEntries {
			mockEntries[i] = fmt.Sprintf("file%d.txt", i)
		}
		withLsWalkDir(t, func(context.Context, core.IDE, string, bool) ([]string, error) {
			return mockEntries, nil
		})
		result, err := LSToolImpl(context.Background(), map[string]any{"dirPath": "testDir", "recursive": false}, mockExtras)
		if err != nil {
			t.Fatal(err)
		}
		if len(result) != 2 {
			t.Fatalf("len = %d, want 2", len(result))
		}
		if !strings.Contains(result[1].Content, "50 ls entries were truncated") {
			t.Fatalf("warning = %q", result[1].Content)
		}
		if strings.Contains(result[1].Content, "Try using a non-recursive search") {
			t.Fatalf("unexpected non-recursive suggestion in %q", result[1].Content)
		}
	})

	t.Run("shows message when no files are found", func(t *testing.T) {
		withLsWalkDir(t, func(context.Context, core.IDE, string, bool) ([]string, error) {
			return []string{}, nil
		})
		result, err := LSToolImpl(context.Background(), map[string]any{"dirPath": "emptyDir"}, mockExtras)
		if err != nil {
			t.Fatal(err)
		}
		if len(result) != 1 {
			t.Fatalf("len = %d, want 1", len(result))
		}
		if result[0].Content != "No files/folders found in emptyDir" {
			t.Fatalf("content = %q", result[0].Content)
		}
	})
}
