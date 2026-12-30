// 最小堆栈信息提取的 parity 测试。
// 来源：core/util/extractMinimalStackTraceInfo.vitest.ts
package util

import "testing"

func TestExtractMinimalStackTraceInfoReturnsEmptyForNonString(t *testing.T) {
	inputs := []any{nil, 1234, map[string]any{}, []any{}, true, ""}
	for _, input := range inputs {
		if got := ExtractMinimalStackTraceInfo(input); got != "" {
			t.Errorf("ExtractMinimalStackTraceInfo(%#v) = %q, want empty", input, got)
		}
	}
}

func TestExtractMinimalStackTraceInfoCases(t *testing.T) {
	cases := []struct {
		name  string
		stack string
		want  string
	}{
		{
			name: "valid stack trace",
			stack: `Error: Something went wrong
    at FunctionOne (/Users/user/project/file1.ts:10:15)
    at FunctionTwo (/Users/user/project/file2.ts:20:25)
    at FunctionThree (/Users/user/project/file3.ts:30:35)
    at node_modules/some_module/index.js:40:45
    at FunctionFour (/Users/user/project/file4.ts:50:55)
    at processTicksAndRejections (node:internal/process/task_queues:96:5)
    `,
			want: "FunctionOne, FunctionTwo, FunctionThree, FunctionFour",
		},
		{
			name: "no matching lines",
			stack: `Error: Something went wrong
    at node_modules/some_module/index.js:40:45
    at processTicksAndRejections (node:internal/process/task_queues:96:5)
    `,
			want: "",
		},
		{
			name: "lines without at prefix",
			stack: `Error: Something went wrong
    in FunctionOne (/Users/user/project/file1.ts:10:15)
    in FunctionTwo (/Users/user/project/file2.ts:20:25)
    `,
			want: "",
		},
		{
			name: "varying whitespace",
			stack: `Error: Something went wrong
at    FunctionOne    (/Users/user/project/file1.ts:10:15)
    at FunctionTwo(/Users/user/project/file2.ts:20:25)
  at   FunctionThree (/Users/user/project/file3.ts:30:35)
  `,
			want: "FunctionOne, FunctionTwo(), FunctionThree",
		},
		{
			name: "spaces and special characters in names",
			stack: `Error: Something went wrong
    at Object.Function One (/Users/user/project/file1.ts:10:15)
    at Module.<anonymous> (/Users/user/project/file2.ts:20:25)
    at Function_Two (/Users/user/project/file3.ts:30:35)
    `,
			want: "Object.Function One, Module.<anonymous>, Function_Two",
		},
		{
			name: "anonymous functions",
			stack: `Error: Something went wrong
    at /Users/user/project/file1.ts:10:15
    at /Users/user/project/file2.ts:20:25
    at node_modules/some_module/index.js:40:45
    `,
			want: "",
		},
		{
			name: "lines without parentheses",
			stack: `Error: Something went wrong
    at FunctionOne
    at FunctionTwo
    at FunctionThree (/Users/user/project/file3.ts:30:35)
    `,
			want: "FunctionOne, FunctionTwo, FunctionThree",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ExtractMinimalStackTraceInfo(tc.stack); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
