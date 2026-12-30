// 文件用途：CheckFim 的等价测试（翻译自 TS vitest）。
// 来源：core/nextEdit/diff/diff.vitest.ts
package diff

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func TestCheckFim(t *testing.T) {
	strPtr := func(s string) *string { return &s }

	testCases := []struct {
		name           string
		oldEditRange   string
		newEditRange   string
		cursorPosition core.Position
		wantIsFim      bool
		wantFimText    *string
	}{
		{
			name:           "simple insertion at cursor",
			oldEditRange:   strings.Join([]string{"function test() {", "  ", "}"}, "\n"),
			newEditRange:   strings.Join([]string{"function test() {", "  console.log('hello');", "}"}, "\n"),
			cursorPosition: core.Position{Line: 1, Character: 2},
			wantIsFim:      true,
			wantFimText:    strPtr("console.log('hello');"),
		},
		{
			name:           "not a FIM because insertion starts before { and new suffix is different from {}",
			oldEditRange:   "function test() {}",
			newEditRange:   "function test() {console.log('test');}",
			cursorPosition: core.Position{Line: 0, Character: 16},
			wantIsFim:      false,
			wantFimText:    nil,
		},
		{
			name:           "insertion with cursor at beginning",
			oldEditRange:   "function test() {}",
			newEditRange:   "function test() {console.log('test');}",
			cursorPosition: core.Position{Line: 0, Character: 17},
			wantIsFim:      true,
			wantFimText:    strPtr("console.log('test');"),
		},
		{
			name:           "not a FIM because text was deleted",
			oldEditRange:   strings.Join([]string{"function test() {", "  return 42;", "}"}, "\n"),
			newEditRange:   strings.Join([]string{"function test() {", "  console.log('hello');", "}"}, "\n"),
			cursorPosition: core.Position{Line: 1, Character: 2},
			wantIsFim:      false,
			wantFimText:    nil,
		},
		{
			name:           "not a FIM because text was changed before cursor",
			oldEditRange:   "let x = 1;",
			newEditRange:   "const x = 1; // initialized x",
			cursorPosition: core.Position{Line: 0, Character: 8},
			wantIsFim:      false,
			wantFimText:    nil,
		},
		{
			name:           "multi-line insertion at cursor",
			oldEditRange:   strings.Join([]string{"function process() {", "  ", "  return result;", "}"}, "\n"),
			newEditRange:   strings.Join([]string{"function process() {", "  const data = fetchData();", "  const result = processData(data);", "  return result;", "}"}, "\n"),
			cursorPosition: core.Position{Line: 1, Character: 2},
			wantIsFim:      true,
			wantFimText:    strPtr("const data = fetchData();\n  const result = processData(data);"),
		},
		{
			name:           "interesting case",
			oldEditRange:   strings.Join([]string{"  }", "}", ""}, "\n"),
			newEditRange:   strings.Join([]string{"  }", "}", "", "module.exports = Calculator;"}, "\n"),
			cursorPosition: core.Position{Line: 0, Character: 0},
			wantIsFim:      false,
			wantFimText:    nil,
		},
		{
			name: "calculator.js divide",
			oldEditRange: strings.Join([]string{
				"    ",
				"    if (number === 0) {",
				`      throw new Error("Cannot divide by zero");`,
				"    }",
				"    this.result /= number;",
				"    return this;",
			}, "\n"),
			newEditRange: strings.Join([]string{
				"    if (typeof number !== 'number') {",
				`      throw new Error("Invalid input: must be a number");`,
				"    }",
				"    if (number === 0) {",
				`      throw new Error("Cannot divide by zero");`,
				"    }",
				"    this.result /= number;",
				"    return this;",
			}, "\n"),
			cursorPosition: core.Position{Line: 0, Character: 4},
			wantIsFim:      true,
			wantFimText: strPtr(strings.Join([]string{
				"if (typeof number !== 'number') {",
				`      throw new Error("Invalid input: must be a number");`,
				"    }",
			}, "\n")),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := CheckFim(tc.oldEditRange, tc.newEditRange, tc.cursorPosition)
			if got.IsFim != tc.wantIsFim {
				t.Fatalf("IsFim = %v, want %v", got.IsFim, tc.wantIsFim)
			}
			if tc.wantFimText == nil {
				if got.FimText != nil {
					t.Fatalf("FimText = %q, want nil", *got.FimText)
				}
				return
			}
			if got.FimText == nil || *got.FimText != *tc.wantFimText {
				t.Fatalf("FimText = %v, want %q", got.FimText, *tc.wantFimText)
			}
		})
	}
}
