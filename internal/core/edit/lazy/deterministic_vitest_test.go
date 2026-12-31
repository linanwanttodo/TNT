// 确定性 lazy apply 测试（翻译自 core/edit/lazy/deterministic.vitest.ts）。
//
// 来源：core/edit/lazy/deterministic.vitest.ts
//
// 原用例依赖 web-tree-sitter 解析语法树；当前 Go 侧 tree-sitter 后端尚未接入，
// 因此每个用例先检查解析器可用性，不可用时按相同原因跳过。
package lazy

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

var deterministicSymbols = map[string]string{"same": "", "new": "+", "old": "-"}

func requireTreeSitter(t *testing.T) {
	t.Helper()
	parser, err := util.GetParserForFile("test.js")
	if err != nil || parser == nil {
		t.Skip("tree-sitter 解析后端尚未接入")
	}
	if _, err := parser.Parse("const x = 1;\n"); err != nil {
		t.Skip("tree-sitter 解析后端尚未接入: " + err.Error())
	}
}

func deterministicDisplayDiff(d []core.DiffLine) string {
	lines := make([]string, 0, len(d))
	for _, line := range d {
		if line.Type == "same" {
			lines = append(lines, line.Line)
		} else {
			lines = append(lines, deterministicSymbols[line.Type]+" "+line.Line)
		}
	}
	return strings.Join(lines, "\n")
}

func normalizeDisplayedDiff(d string) string {
	lines := strings.Split(d, "\n")
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			lines[i] = ""
		}
	}
	return strings.Join(lines, "\n")
}

func expectDeterministicFixture(t *testing.T, file string) {
	t.Helper()
	testFilePath := filepath.Join("testdata", "test-examples", file+".diff")
	raw, err := os.ReadFile(testFilePath)
	if err != nil {
		t.Fatal(err)
	}
	// Windows 检出可能把夹具转成 CRLF，这里先统一换行再按分隔符拆分。
	normalized := strings.ReplaceAll(string(raw), "\r\n", "\n")
	parts := strings.Split(normalized, "\n---\n")
	if len(parts) < 3 {
		t.Fatalf("bad fixture %s", file)
	}
	cleaned := make([]string, len(parts))
	for i, part := range parts {
		part = strings.TrimLeft(part, "\n")
		cleaned[i] = strings.TrimRightFunc(part, unicode.IsSpace)
	}
	oldFile, newFile, expectedDiff := cleaned[0], cleaned[1], cleaned[2]
	ourDiffs, err := DeterministicApplyLazyEdit(context.Background(), DeterministicApplyLazyEditOptions{
		OldFile:     oldFile,
		NewLazyFile: newFile,
		Filename:    file,
	})
	if err != nil {
		t.Fatal(err)
	}
	displayedDiff := deterministicDisplayDiff(ourDiffs)
	if strings.TrimSpace(expectedDiff) == "" {
		t.Fatalf("Expected diff is empty in %s", testFilePath)
	}
	if normalizeDisplayedDiff(displayedDiff) != normalizeDisplayedDiff(expectedDiff) {
		t.Fatalf("diff mismatch for %s:\n--- got ---\n%s\n--- want ---\n%s", file, displayedDiff, expectedDiff)
	}
}

func TestDeterministicApplyLazyEdit(t *testing.T) {
	t.Run("no changes", func(t *testing.T) {
		requireTreeSitter(t)
		file := util.Dedent("function test() {\n    return 1;\n}\n\nfunction test2(a) {\n    return a * 2;\n}")
		got, err := DeterministicApplyLazyEdit(context.Background(), DeterministicApplyLazyEditOptions{
			OldFile: file, NewLazyFile: file, Filename: "test.js",
		})
		if err != nil {
			t.Fatal(err)
		}
		want := make([]core.DiffLine, 0)
		for _, line := range strings.Split(file, "\n") {
			want = append(want, core.DiffLine{DiffObject: core.DiffObject{Type: "same"}, Line: line})
		}
		assertUnifiedDiff(t, got, want)
	})

	fixtures := []struct {
		name string
		file string
		skip bool
	}{
		{"fastapi", "fastapi.py", false},
		{"calculator exp", "calculator-exp.js", false},
		{"calculator exp2", "calculator-exp2.js", false},
		{"calculator comments", "calculator-comments.js", false},
		{"calculator docstrings", "calculator-docstrings.js", true},
		{"calculator stateless", "calculator-stateless.js", true},
		{"top level same blocks", "top-level-same.js", false},
		{"gui add toggle", "gui.js", true},
		{"rust calculator", "rust-calc-exp.rs", false},
		{"no lazy blocks", "no-lazy.js", false},
		{"no lazy blocks in single top level class", "no-lazy-single-class.js", true},
		{"should acknowledge jsx_expression lazy comments", "migration-page.tsx", false},
		{"should handle case where surrounding class is neglected, with lazy block surrounding", "calculator-class-neglected.js", true},
		{"should handle case where surrounding class is neglected, without lazy block surrounding", "calculator-only-method.js", false},
	}
	for _, tc := range fixtures {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			if tc.skip {
				t.Skip("TS 侧 test.skip，保持同样跳过")
			}
			requireTreeSitter(t)
			expectDeterministicFixture(t, tc.file)
		})
	}
}

func TestDeterministicApplyLazyEditWithoutTreeSitterFallsBack(t *testing.T) {
	parser, err := util.GetParserForFile("test.js")
	if err == nil && parser != nil {
		if _, parseErr := parser.Parse("const x = 1;"); parseErr == nil {
			t.Skip("tree-sitter 后端已可用")
		}
	}
	got, err := DeterministicApplyLazyEdit(context.Background(), DeterministicApplyLazyEditOptions{
		OldFile: "const x = 1;", NewLazyFile: "const x = 2;", Filename: "test.js",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got != nil {
		t.Fatalf("expected nil fallback, got %#v", got)
	}
}
