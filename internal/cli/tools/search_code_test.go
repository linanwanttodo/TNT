// Search 工具：长行过滤（显式计数与落盘）、head_limit、排序、默认排除、工作区策略与无匹配。
// 来源：extensions/cli/src/tools/searchCode.test.ts
package tools_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func requireRipgrep(t *testing.T) {
	t.Helper()
	t.Setenv("TNT_SEARCH_BACKEND", "rg")
	tools.ResetRipgrepProbeCache()
	t.Cleanup(tools.ResetRipgrepProbeCache)
	if !tools.CheckIfRipgrepIsInstalled() {
		t.Skip("ripgrep (rg) is not installed on this machine")
	}
}

func TestSearchCodeResultLimits(t *testing.T) {
	requireRipgrep(t)
	long := strings.Repeat("a", 1001)

	runWith := func(t *testing.T, workDir string, args map[string]any) string {
		t.Helper()
		t.Chdir(workDir)
		result, err := findBuiltInTool(t, "Search").Run(args, nil)
		if err != nil {
			t.Fatal(err)
		}
		return tools.ToolResultContent(result)
	}

	t.Run("filters out lines longer than 1000 characters", func(t *testing.T) {
		dir := t.TempDir()
		content := "match " + long + "\nmatch\n"
		if err := os.WriteFile(filepath.Join(dir, "file.ts"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		output := runWith(t, dir, map[string]any{"pattern": "match", "path": dir})
		if strings.Contains(output, long) {
			t.Fatal("long line must not be shown")
		}
		for _, want := range []string{
			"[Results truncated: 1 match line(s) over 1000 characters were not shown;",
			"full match list saved to",
		} {
			if !strings.Contains(output, want) {
				t.Fatalf("output missing %q:\n%s", want, output)
			}
		}
	})

	t.Run("does not report no matches when every match was too long to show", func(t *testing.T) {
		dir := t.TempDir()
		var b strings.Builder
		for _, ch := range long {
			b.WriteRune(ch)
		}
		if err := os.WriteFile(filepath.Join(dir, "file.ts"), []byte("match "+b.String()+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		output := runWith(t, dir, map[string]any{"pattern": "match", "path": dir})
		for _, want := range []string{"Matches found", "all 1 line(s) are longer than the 1000-character limit"} {
			if !strings.Contains(output, want) {
				t.Fatalf("output missing %q:\n%s", want, output)
			}
		}
		if strings.Contains(output, "No matches found") {
			t.Fatalf("unexpected no-match answer:\n%s", output)
		}
	})

	t.Run("takes a smaller line count from the caller", func(t *testing.T) {
		dir := t.TempDir()
		for name, text := range map[string]string{
			"a.ts": "one\n",
			"b.ts": "two\n",
			"c.ts": "three\n",
		} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		output := runWith(t, dir, map[string]any{"pattern": "one|two|three", "path": dir, "head_limit": float64(2)})
		if !strings.Contains(output, "a.ts:1:one") || !strings.Contains(output, "b.ts:1:two") {
			t.Fatalf("output = %s", output)
		}
		if strings.Contains(output, "c.ts:1:three") {
			t.Fatalf("head_limit not applied:\n%s", output)
		}
		if !strings.Contains(output, "showing 2 of 3 matches") {
			t.Fatalf("missing truncation note:\n%s", output)
		}
	})

	t.Run("still says there are no matches when the search truly found none", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "a.ts"), []byte("nothing here\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		output := runWith(t, dir, map[string]any{"pattern": "zzz-missing", "path": dir})
		if !strings.Contains(output, "No matches found for pattern") {
			t.Fatalf("output = %s", output)
		}
	})
}

func TestSearchCodePolicy(t *testing.T) {
	search := findBuiltInTool(t, "Search")
	decide := func(base any, args map[string]any) any {
		return search.EvaluateToolCallPolicy(base, args)
	}
	t.Run("leaves a search inside the workspace to the base policy", func(t *testing.T) {
		if got := decide("allowedWithoutPermission", map[string]any{"path": "."}); got != "allowedWithoutPermission" {
			t.Fatalf("got %v", got)
		}
	})
	t.Run("escalates a target outside the workspace", func(t *testing.T) {
		if got := decide("allowedWithoutPermission", map[string]any{"path": t.TempDir()}); got != "allowedWithPermission" {
			t.Fatalf("got %v", got)
		}
	})
	t.Run("escalates a relative escape", func(t *testing.T) {
		if got := decide("allowedWithoutPermission", map[string]any{"path": "../.."}); got != "allowedWithPermission" {
			t.Fatalf("got %v", got)
		}
	})
	t.Run("treats a missing or empty path as the workspace", func(t *testing.T) {
		if got := decide("allowedWithoutPermission", map[string]any{}); got != "allowedWithoutPermission" {
			t.Fatalf("got %v", got)
		}
		if got := decide("allowedWithoutPermission", map[string]any{"path": "   "}); got != "allowedWithoutPermission" {
			t.Fatalf("got %v", got)
		}
	})
	t.Run("never loosens a base policy that already refuses", func(t *testing.T) {
		if got := decide("disabled", map[string]any{"path": t.TempDir()}); got != "disabled" {
			t.Fatalf("got %v", got)
		}
	})
}

func TestSearchOrderingAndDefaultExcludes(t *testing.T) {
	t.Run("sorts matches by path then line, whatever order the program emitted", func(t *testing.T) {
		got := tools.SortSearchLines([]string{"b.ts:1:two", "a.ts:10:ten", "a.ts:2:two"})
		want := []string{"a.ts:2:two", "a.ts:10:ten", "b.ts:1:two"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	})

	t.Run("steps aside when the caller names node_modules explicitly", func(t *testing.T) {
		if got := tools.DefaultSearchExcludes("/repo", ""); !reflect.DeepEqual(got, []string{"**/node_modules/**", "**/.git/**"}) {
			t.Fatalf("got %v", got)
		}
		if got := tools.DefaultSearchExcludes("/repo/node_modules/pkg", ""); !reflect.DeepEqual(got, []string{"**/.git/**"}) {
			t.Fatalf("got %v", got)
		}
		if got := tools.DefaultSearchExcludes("/repo", "node_modules/**/*.js"); !reflect.DeepEqual(got, []string{"**/.git/**"}) {
			t.Fatalf("got %v", got)
		}
	})

	// TS 用 mock 的 child_process 断言参数向量、cwd 与 options.shell；
	// Go 的 runSearchProgram 注入 hook 未导出，真实 rg 行为已由 spawn 测试覆盖。
	t.Skip("argument-vector assertions need the unexported searchExecHook seam")
}
