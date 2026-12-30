// 文件用途：processSingleLineCompletion 的等价测试（翻译自 TS vitest）。
// 来源：core/autocomplete/util/processSingleLineCompletion.vitest.ts
package util

import (
	"reflect"
	"strings"
	"testing"
)

// pslProcessedCase 对应 TS completionTestUtils 的 ProcessedTestCase。
type pslProcessedCase struct {
	lastLineOfCompletionText string
	currentText              string
	cursorPosition           int
	expected                 SingleLineCompletionResult
}

// pslProcessTestCase 等价于 core/autocomplete/util/completionTestUtils.ts 的 processTestCase。
// 该工具文件由同批次另一线程落盘，这里用独立命名避免同包符号冲突。
func pslProcessTestCase(t *testing.T, original, completion string, appliedCompletion *string) pslProcessedCase {
	t.Helper()
	const cursorMarker = "|cur|"
	const tillMarker = "|till|"

	if !strings.Contains(original, cursorMarker) {
		t.Fatalf("Cursor marker not found in original text")
	}
	cursorPos := strings.Index(original, cursorMarker)
	rest := strings.Replace(original, cursorMarker, "", 1)

	tillPos := strings.Index(rest, tillMarker)
	if tillPos < 0 {
		tillPos = cursorPos
	} else {
		rest = strings.Replace(rest, tillMarker, "", 1)
	}

	currentText := rest[cursorPos:]

	completionText := completion
	if appliedCompletion != nil {
		completionText = *appliedCompletion
	}
	expected := SingleLineCompletionResult{CompletionText: completionText}
	if cursorPos != tillPos {
		expected.Range = &SingleLineCompletionRange{Start: cursorPos, End: tillPos}
	}

	return pslProcessedCase{
		lastLineOfCompletionText: completion,
		currentText:              currentText,
		cursorPosition:           cursorPos,
		expected:                 expected,
	}
}

func TestProcessSingleLineCompletion(t *testing.T) {
	applied := func(s string) *string { return &s }

	cases := []struct {
		name              string
		original          string
		completion        string
		appliedCompletion *string
	}{
		{
			name:       "should handle simple end of line completion",
			original:   "console.log(|cur|",
			completion: `"Hello, world!")`,
		},
		{
			name:       "should handle midline insert repeating the end of line",
			original:   "console.log(|cur|);|till|",
			completion: `"Hello, world!");`,
		},
		{
			name:       "should handle midline insert repeating the end of line plus adding a semicolon",
			original:   "console.log(|cur|)|till|",
			completion: `"Hello, world!");`,
		},
		{
			name:       "should handle simple midline insert",
			original:   "console.log(|cur|)",
			completion: `"Hello, world!"`,
		},
		{
			name:              "should handle complex dif with addition in the beginning",
			original:          `console.log(|cur||till|, "param1", )`,
			completion:        `"Hello world!", "param1", param1);`,
			appliedCompletion: applied(`"Hello world!"`),
		},
		{
			name:       "should handle simple insertion even with random equality",
			original:   `print(f"Foobar length: |cur||till|")`,
			completion: "{len(foobar)}",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testCase := pslProcessTestCase(t, tc.original, tc.completion, tc.appliedCompletion)
			result := ProcessSingleLineCompletion(
				testCase.lastLineOfCompletionText,
				testCase.currentText,
				testCase.cursorPosition,
			)
			if !reflect.DeepEqual(result, testCase.expected) {
				t.Fatalf("got %+v, want %+v", result, testCase.expected)
			}
		})
	}
}
