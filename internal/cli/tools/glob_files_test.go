// 文件用途：Glob 工具行为测试：按名称匹配、忽略规则、最新优先、结果上限与 head_limit、
// 缺路径/空模式错误、无 ripgrep 时的进程内列举。
//
// 来源：extensions/cli/src/tools/globFiles.test.ts
package tools_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func t247GlobWrite(t *testing.T, dir, relative, content string) {
	t.Helper()
	full := filepath.Join(dir, relative)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func t247GlobRun(t *testing.T, args map[string]any) string {
	t.Helper()
	result, err := tools.GlobFilesTool.Run(args, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return tools.ToolResultContent(result)
}

func TestT247Glob(t *testing.T) {
	setup := func(t *testing.T) string {
		t.Helper()
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			dir = t.TempDir()
		}
		// ripgrep 只在仓库内读取 .gitignore；夹具做成仓库以匹配该行为。
		if git, lookErr := exec.LookPath("git"); lookErr == nil {
			_ = exec.Command(git, "init", "-b", "main").Run()
		}
		t.Chdir(dir)
		return dir
	}

	t.Run("finds a file by name at any depth", func(t *testing.T) {
		dir := setup(t)
		t247GlobWrite(t, dir, "src/deep/nested/widget.ts", "x")
		t247GlobWrite(t, dir, "README.md", "x")
		output := t247GlobRun(t, map[string]any{"pattern": "**/*.ts"})
		if !strings.Contains(output, filepath.Join("src", "deep", "nested", "widget.ts")) {
			t.Fatalf("output %q missing widget.ts", output)
		}
		if strings.Contains(output, "README.md") {
			t.Fatalf("output %q unexpectedly listed README.md", output)
		}
	})

	t.Run("skips what the repository ignores", func(t *testing.T) {
		dir := setup(t)
		t247GlobWrite(t, dir, ".gitignore", "generated/\n")
		t247GlobWrite(t, dir, "src/keep.ts", "x")
		t247GlobWrite(t, dir, "generated/skip.ts", "x")
		output := t247GlobRun(t, map[string]any{"pattern": "**/*.ts"})
		if !strings.Contains(output, "keep.ts") {
			t.Fatalf("output %q missing keep.ts", output)
		}
		if strings.Contains(output, "skip.ts") {
			t.Fatalf("output %q unexpectedly listed skip.ts", output)
		}
	})

	t.Run("puts the newest file first", func(t *testing.T) {
		dir := setup(t)
		t247GlobWrite(t, dir, "a_older.ts", "x")
		t247GlobWrite(t, dir, "z_newest.ts", "x")
		future := time.Now().Add(time.Minute)
		if err := os.Chtimes(filepath.Join(dir, "z_newest.ts"), future, future); err != nil {
			t.Fatal(err)
		}
		output := t247GlobRun(t, map[string]any{"pattern": "**/*.ts"})
		lines := []string{}
		for _, line := range strings.Split(output, "\n") {
			if line != "" {
				lines = append(lines, line)
			}
		}
		if len(lines) == 0 || !strings.Contains(lines[0], "z_newest.ts") {
			t.Fatalf("first line = %q, want z_newest.ts", lines)
		}
	})

	t.Run("says when it stopped listing", func(t *testing.T) {
		dir := setup(t)
		t247GlobWrite(t, dir, "a.ts", "x")
		t247GlobWrite(t, dir, "b.ts", "x")
		t247GlobWrite(t, dir, "c.ts", "x")
		t.Setenv("TNT_GLOB_MAX_RESULTS", "2")
		output := t247GlobRun(t, map[string]any{"pattern": "**/*.ts"})
		listed := 0
		for _, line := range strings.Split(output, "\n") {
			if strings.HasSuffix(line, ".ts") {
				listed++
			}
		}
		if listed != 2 {
			t.Fatalf("listed %d .ts lines, want 2 (output %q)", listed, output)
		}
		if !strings.Contains(strings.ToLower(output), "more") {
			t.Fatalf("output %q does not say more results were left out", output)
		}
	})

	t.Run("excludes node_modules even without a .gitignore naming it", func(t *testing.T) {
		dir := setup(t)
		t247GlobWrite(t, dir, "src/keep.ts", "x")
		t247GlobWrite(t, dir, "node_modules/pkg/index.ts", "x")
		output := t247GlobRun(t, map[string]any{"pattern": "**/*.ts"})
		if !strings.Contains(output, "keep.ts") {
			t.Fatalf("output %q missing keep.ts", output)
		}
		if strings.Contains(output, filepath.Join("node_modules", "pkg", "index.ts")) {
			t.Fatalf("output %q listed the node_modules file", output)
		}
	})

	t.Run("finds node_modules files when the pattern names them", func(t *testing.T) {
		dir := setup(t)
		t247GlobWrite(t, dir, "node_modules/pkg/index.ts", "x")
		output := t247GlobRun(t, map[string]any{"pattern": "node_modules/**/*.ts"})
		if !strings.Contains(output, "index.ts") {
			t.Fatalf("output %q missing index.ts", output)
		}
	})

	t.Run("honours a smaller head_limit from the caller", func(t *testing.T) {
		dir := setup(t)
		t247GlobWrite(t, dir, "a.ts", "x")
		t247GlobWrite(t, dir, "b.ts", "x")
		t247GlobWrite(t, dir, "c.ts", "x")
		output := t247GlobRun(t, map[string]any{"pattern": "**/*.ts", "head_limit": float64(1)})
		listed := 0
		for _, line := range strings.Split(output, "\n") {
			if strings.HasSuffix(line, ".ts") {
				listed++
			}
		}
		if listed != 1 {
			t.Fatalf("listed %d .ts lines, want 1 (output %q)", listed, output)
		}
		if !strings.Contains(output, "2 more files not listed") {
			t.Fatalf("output %q missing the 2-more note", output)
		}
	})

	t.Run("structures a missing search root instead of surfacing ripgrep raw", func(t *testing.T) {
		setup(t)
		_, err := tools.GlobFilesTool.Run(map[string]any{"pattern": "**/*.ts", "path": "no-such-dir"}, nil)
		if err == nil {
			t.Fatal("expected an error for a missing search root")
		}
		message := err.Error()
		if !strings.Contains(message, "Error: path does not exist:") || !strings.Contains(message, "Next step:") {
			t.Fatalf("error = %q, want structured missing path", message)
		}
	})

	t.Run("refuses an empty pattern instead of walking the tree", func(t *testing.T) {
		setup(t)
		_, err := tools.GlobFilesTool.Run(map[string]any{"pattern": "   "}, nil)
		if err == nil || !strings.Contains(err.Error(), "pattern") {
			t.Fatalf("err = %v, want it to mention pattern", err)
		}
	})

	t.Run("lists files in-process even when ripgrep is not installed", func(t *testing.T) {
		dir := setup(t)
		t.Setenv("TNT_SEARCH_BACKEND", "")
		t247GlobWrite(t, dir, "src/keep.ts", "x")
		output := t247GlobRun(t, map[string]any{"pattern": "**/*.ts"})
		if !strings.Contains(output, "keep.ts") {
			t.Fatalf("output %q missing keep.ts", output)
		}
	})
}
