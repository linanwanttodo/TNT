// 单行补全测试辅助：把带 |cur| / |till| 标记的人类可读用例转换为 processSingleLineCompletion 的输入与期望。
// 来源：core/autocomplete/util/completionTestUtils.ts
package util

import (
	"errors"
	"strings"
)

// CompletionTestCase 是带 |cur| 与 |till| 标记的原始文本、模型补全与实际应用片段的组合。
type CompletionTestCase struct {
	Original          string
	Completion        string
	AppliedCompletion *string
	CursorMarker      string
	TillMarker        string
}

// ProcessedTestCaseInput 是 processSingleLineCompletion 的输入。
type ProcessedTestCaseInput struct {
	LastLineOfCompletionText string
	CurrentText              string
	CursorPosition           int
}

// ProcessedTestCaseExpectedResult 是期望的单行补全结果。
type ProcessedTestCaseExpectedResult struct {
	CompletionText string
	Range          *SingleLineCompletionRange
}

// ProcessedTestCase 是转换后的输入与期望结果。
type ProcessedTestCase struct {
	Input          ProcessedTestCaseInput
	ExpectedResult ProcessedTestCaseExpectedResult
}

// ProcessTestCase 把人类可读用例转成输入与期望结果：
//   - original：带 |cur| 标记补全前光标位置、|till| 标记接受补全后光标位置的原始文本
//   - completion：LLM 补全输出
//   - appliedCompletion（可选）：completion 中实际被应用的部分
func ProcessTestCase(tc CompletionTestCase) (ProcessedTestCase, error) {
	cursorMarker := tc.CursorMarker
	if cursorMarker == "" {
		cursorMarker = "|cur|"
	}
	tillMarker := tc.TillMarker
	if tillMarker == "" {
		tillMarker = "|till|"
	}

	original := tc.Original
	if !strings.Contains(original, cursorMarker) {
		return ProcessedTestCase{}, errors.New("Cursor marker not found in original text")
	}

	cursorPos := strings.Index(original, cursorMarker)
	original = strings.Replace(original, cursorMarker, "", 1)

	tillPos := strings.Index(original, tillMarker)
	if tillPos < 0 {
		tillPos = cursorPos
	} else {
		original = strings.Replace(original, tillMarker, "", 1)
	}

	currentText := original[cursorPos:]

	completionText := tc.Completion
	if tc.AppliedCompletion != nil && *tc.AppliedCompletion != "" {
		completionText = *tc.AppliedCompletion
	}

	var resultRange *SingleLineCompletionRange
	if cursorPos != tillPos {
		resultRange = &SingleLineCompletionRange{Start: cursorPos, End: tillPos}
	}

	return ProcessedTestCase{
		Input: ProcessedTestCaseInput{
			LastLineOfCompletionText: tc.Completion,
			CurrentText:              currentText,
			CursorPosition:           cursorPos,
		},
		ExpectedResult: ProcessedTestCaseExpectedResult{
			CompletionText: completionText,
			Range:          resultRange,
		},
	}, nil
}
