// processTestCase 测试辅助测试（翻译自 core/autocomplete/util/completionTestUtils.vitest.ts）。
//
// 来源：core/autocomplete/util/completionTestUtils.vitest.ts
package util

import "testing"

func strPtr(s string) *string { return &s }

func TestProcessTestCaseUtility(t *testing.T) {
	consoleLogLen := len("console.log(")
	consoleLogParenLen := len("console.log()")

	cases := []struct {
		name     string
		testCase CompletionTestCase
		want     ProcessedTestCase
	}{
		{
			name: "processes simple console.log completion",
			testCase: CompletionTestCase{
				Original:   "console.log(|cur||till|)",
				Completion: `"foo,", bar`,
			},
			want: ProcessedTestCase{
				Input: ProcessedTestCaseInput{
					LastLineOfCompletionText: `"foo,", bar`,
					CurrentText:              ")",
					CursorPosition:           consoleLogLen,
				},
				ExpectedResult: ProcessedTestCaseExpectedResult{
					CompletionText: `"foo,", bar`,
				},
			},
		},
		{
			name: "processes simple console.log completion with overwriting",
			testCase: CompletionTestCase{
				Original:   "console.log(|cur|)|till|",
				Completion: `"foo,", bar);`,
			},
			want: ProcessedTestCase{
				Input: ProcessedTestCaseInput{
					LastLineOfCompletionText: `"foo,", bar);`,
					CurrentText:              ")",
					CursorPosition:           consoleLogLen,
				},
				ExpectedResult: ProcessedTestCaseExpectedResult{
					CompletionText: `"foo,", bar);`,
					Range: &SingleLineCompletionRange{
						Start: consoleLogLen,
						End:   consoleLogParenLen,
					},
				},
			},
		},
		{
			name: "partially applying completion",
			testCase: CompletionTestCase{
				Original:          `|cur||till|fetch("https://example.com");`,
				Completion:        `await fetch("https://example.com");`,
				AppliedCompletion: strPtr("await "),
			},
			want: ProcessedTestCase{
				Input: ProcessedTestCaseInput{
					LastLineOfCompletionText: `await fetch("https://example.com");`,
					CurrentText:              `fetch("https://example.com");`,
					CursorPosition:           0,
				},
				ExpectedResult: ProcessedTestCaseExpectedResult{
					CompletionText: "await ",
				},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ProcessTestCase(tc.testCase)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.Input != tc.want.Input {
				t.Fatalf("input = %+v, want %+v", got.Input, tc.want.Input)
			}
			if got.ExpectedResult.CompletionText != tc.want.ExpectedResult.CompletionText {
				t.Fatalf("completionText = %q, want %q", got.ExpectedResult.CompletionText, tc.want.ExpectedResult.CompletionText)
			}
			if (got.ExpectedResult.Range == nil) != (tc.want.ExpectedResult.Range == nil) {
				t.Fatalf("range = %+v, want %+v", got.ExpectedResult.Range, tc.want.ExpectedResult.Range)
			}
			if got.ExpectedResult.Range != nil && *got.ExpectedResult.Range != *tc.want.ExpectedResult.Range {
				t.Fatalf("range = %+v, want %+v", *got.ExpectedResult.Range, *tc.want.ExpectedResult.Range)
			}
		})
	}
}
