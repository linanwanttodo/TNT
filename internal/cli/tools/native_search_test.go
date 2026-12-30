// 文件用途：进程内 Search/Glob 行为测试：忽略规则、二进制跳过、file_pattern、排序、
// 非法正则错误、glob 排序与权限拒绝路径。
//
// 来源：extensions/cli/src/tools/nativeSearch.test.ts
package tools_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/tools/nativesearch"
)

func t247NativeWrite(t *testing.T, dir, relative, content string) {
	t.Helper()
	full := filepath.Join(dir, relative)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func t247NativeSetup(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		dir = t.TempDir()
	}
	t.Setenv("TNT_SEARCH_BACKEND", "")
	t.Chdir(dir)
	return dir
}

func t247NativeSearch(t *testing.T, args map[string]any) (string, error) {
	t.Helper()
	tool := t247FindTool(t, "Search")
	result, err := tool.Run(args, nil)
	if err != nil {
		return "", err
	}
	return tools.ToolResultContent(result), nil
}

func TestT247NativeSearch(t *testing.T) {
	t.Run("finds matches in files under the search root", func(t *testing.T) {
		dir := t247NativeSetup(t)
		t247NativeWrite(t, dir, "src/app.ts", "const needle = 1;\nconst other = 2;\n")
		t247NativeWrite(t, dir, "src/readme.md", "needle in markdown\n")
		result, err := t247NativeSearch(t, map[string]any{"pattern": "needle", "path": "."})
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{filepath.Join(dir, "src/app.ts") + ":1:", filepath.Join(dir, "src/readme.md") + ":1:"} {
			if !strings.Contains(result, want) {
				t.Fatalf("result %q missing %q", result, want)
			}
		}
	})

	t.Run("honours .gitignore in nested directories", func(t *testing.T) {
		dir := t247NativeSetup(t)
		t247NativeWrite(t, dir, ".gitignore", "generated/\n*.log\n")
		t247NativeWrite(t, dir, "src/.gitignore", "ignored.ts\n")
		t247NativeWrite(t, dir, "src/keep.ts", "needle keep\n")
		t247NativeWrite(t, dir, "src/ignored.ts", "needle ignored\n")
		t247NativeWrite(t, dir, "generated/out.ts", "needle generated\n")
		result, err := t247NativeSearch(t, map[string]any{"pattern": "needle", "path": "."})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(result, "keep.ts") {
			t.Fatalf("result %q missing keep.ts", result)
		}
		if strings.Contains(result, "ignored.ts") || strings.Contains(result, "generated") {
			t.Fatalf("result %q included ignored files", result)
		}
	})

	t.Run("applies ignore negation in order", func(t *testing.T) {
		dir := t247NativeSetup(t)
		t247NativeWrite(t, dir, ".gitignore", "generated/\n*.log\n!keep.log\n")
		t247NativeWrite(t, dir, "src/keep.log", "needle keep\n")
		t247NativeWrite(t, dir, "src/drop.log", "needle drop\n")
		result, err := t247NativeSearch(t, map[string]any{"pattern": "needle", "path": "."})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(result, "keep.log") {
			t.Fatalf("result %q missing keep.log", result)
		}
		if strings.Contains(result, "drop.log") {
			t.Fatalf("result %q included drop.log", result)
		}
	})

	t.Run("skips binary files", func(t *testing.T) {
		dir := t247NativeSetup(t)
		t247NativeWrite(t, dir, "src/app.ts", "needle text\n")
		if err := os.WriteFile(filepath.Join(dir, "src", "blob.bin"), []byte{0, 110, 101, 101, 100, 108, 101, 0}, 0o644); err != nil {
			t.Fatal(err)
		}
		result, err := t247NativeSearch(t, map[string]any{"pattern": "needle", "path": "."})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(result, "app.ts") || strings.Contains(result, "blob.bin") {
			t.Fatalf("result = %q", result)
		}
	})

	t.Run("filters files by file_pattern and keeps regex semantics", func(t *testing.T) {
		dir := t247NativeSetup(t)
		t247NativeWrite(t, dir, "src/a.ts", "const value = 42;\n")
		t247NativeWrite(t, dir, "src/a.js", "const value = 42;\n")
		result, err := t247NativeSearch(t, map[string]any{"pattern": `value = \d+`, "path": ".", "file_pattern": "*.ts"})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(result, "a.ts") || strings.Contains(result, "a.js") {
			t.Fatalf("result = %q", result)
		}
	})

	t.Run("reports an invalid pattern instead of answering no matches", func(t *testing.T) {
		dir := t247NativeSetup(t)
		t247NativeWrite(t, dir, "src/app.ts", "needle\n")
		_, err := t247NativeSearch(t, map[string]any{"pattern": "hello(", "path": "."})
		if err == nil {
			t.Fatal("expected an error for an invalid pattern")
		}
		if !strings.Contains(err.Error(), `Error: search for "hello(" could not run`) {
			t.Fatalf("err = %q", err.Error())
		}
		if strings.Contains(err.Error(), "No matches found") {
			t.Fatalf("err = %q", err.Error())
		}
	})

	t.Run("sorts matches by path then line", func(t *testing.T) {
		dir := t247NativeSetup(t)
		t247NativeWrite(t, dir, "src/b.ts", "hit two\n")
		t247NativeWrite(t, dir, "src/a.ts", "hit ten\nhit two\n")
		result, err := t247NativeSearch(t, map[string]any{"pattern": "hit", "path": "."})
		if err != nil {
			t.Fatal(err)
		}
		parts := strings.Split(result, "\n\n")
		if len(parts) < 2 {
			t.Fatalf("result = %q", result)
		}
		want := strings.Join([]string{
			filepath.Join(dir, "src/a.ts") + ":1:hit ten",
			filepath.Join(dir, "src/a.ts") + ":2:hit two",
			filepath.Join(dir, "src/b.ts") + ":1:hit two",
		}, "\n")
		if parts[1] != want {
			t.Fatalf("body = %q, want %q", parts[1], want)
		}
	})
}

func TestT247NativeGlob(t *testing.T) {
	t.Run("lists matching files honouring ignore files and sorted by mtime", func(t *testing.T) {
		dir := t247NativeSetup(t)
		t247NativeWrite(t, dir, ".gitignore", "generated/\n*.log\n")
		t247NativeWrite(t, dir, "src/older.ts", "x")
		t247NativeWrite(t, dir, "src/newer.ts", "x")
		t247NativeWrite(t, dir, "generated/skip.ts", "x")
		future := time.Now().Add(time.Minute)
		if err := os.Chtimes(filepath.Join(dir, "src", "newer.ts"), future, future); err != nil {
			t.Fatal(err)
		}
		result, err := tools.GlobFilesTool.Run(map[string]any{"pattern": "**/*.ts"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		output := tools.ToolResultContent(result)
		lines := []string{}
		for _, line := range strings.Split(output, "\n") {
			if line != "" {
				lines = append(lines, line)
			}
		}
		if len(lines) == 0 || !strings.Contains(lines[0], "newer.ts") {
			t.Fatalf("first line = %v", lines)
		}
		if !strings.Contains(output, "older.ts") || strings.Contains(output, "generated") {
			t.Fatalf("output = %q", output)
		}
	})
}

func TestT247NativeSearchPolicyRefusals(t *testing.T) {
	t.Run("never returns paths the permission policy denies", func(t *testing.T) {
		dir := t247NativeSetup(t)
		t247NativeWrite(t, dir, ".secrets/key.txt", "needle secret\n")
		t247NativeWrite(t, dir, "src/keep.ts", "needle keep\n")
		respect := true
		files := nativesearch.WalkFiles(nativesearch.WalkOptions{
			Root:               dir,
			WorkspaceRoot:      dir,
			DeniedGlobs:        []string{".secrets/*"},
			RespectIgnoreFiles: &respect,
		})
		relatives := []string{}
		for _, file := range files {
			relatives = append(relatives, file.Relative)
		}
		foundKeep := false
		for _, relative := range relatives {
			if relative == "src/keep.ts" {
				foundKeep = true
			}
			if relative == ".secrets/key.txt" {
				t.Fatalf("denied path returned: %v", relatives)
			}
		}
		if !foundKeep {
			t.Fatalf("keep.ts missing from %v", relatives)
		}
	})
}
