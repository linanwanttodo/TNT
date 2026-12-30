// detectToolCallStart 的起始标记检测行为测试（逐例对齐 TS vitest）。
// 来源：core/tools/systemMessageTools/toolCodeblocks/detectToolCallStart.vitest.ts
package toolcodeblocks

import (
	"testing"

	smt "github.com/linanwanttodo/TNT/internal/core/tools/systemmessagetools"
)

func TestDetectToolCallStart(t *testing.T) {
	framework := NewSystemMessageToolCodeblocksFramework()

	cases := []struct {
		name               string
		buffer             string
		wantInToolCall     bool
		wantInPartialStart bool
		wantModified       string
	}{
		{
			name:           "detects standard tool call start",
			buffer:         "```tool\nTOOL_NAME: example_tool",
			wantInToolCall: true,
			wantModified:   "```tool\nTOOL_NAME: example_tool",
		},
		{
			name:           "detects tool_name start without codeblock",
			buffer:         "tool_name: example_tool",
			wantInToolCall: true,
			wantModified:   "```tool\nTOOL_NAME: example_tool",
		},
		{
			name:           "detects case-insensitive tool call start",
			buffer:         "```ToOl\nTOOL_NAME: example_tool",
			wantInToolCall: true,
			wantModified:   "```ToOl\nTOOL_NAME: example_tool",
		},
		{
			name:           "detects case-insensitive tool_name start",
			buffer:         "ToOl_NaMe: example_tool",
			wantInToolCall: true,
			wantModified:   "```tool\nTOOL_NAME: example_tool",
		},
		{
			name:               "identifies partial tool call start",
			buffer:             "```to",
			wantInPartialStart: true,
			wantModified:       "```to",
		},
		{
			name:               "identifies partial tool_name start",
			buffer:             "tool_na",
			wantInPartialStart: true,
			wantModified:       "tool_na",
		},
		{
			name:         "does not detect tool call in unrelated text",
			buffer:       "This is some regular text.",
			wantModified: "This is some regular text.",
		},
		{
			name:         "does not detect tool call in similar but different markdown block",
			buffer:       "```javascript\nconst x = 10;",
			wantModified: "```javascript\nconst x = 10;",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := smt.DetectToolCallStart(tc.buffer, framework)
			if result.IsInToolCall != tc.wantInToolCall {
				t.Errorf("IsInToolCall = %v, want %v", result.IsInToolCall, tc.wantInToolCall)
			}
			if result.IsInPartialStart != tc.wantInPartialStart {
				t.Errorf("IsInPartialStart = %v, want %v", result.IsInPartialStart, tc.wantInPartialStart)
			}
			if result.ModifiedBuffer != tc.wantModified {
				t.Errorf("ModifiedBuffer = %q, want %q", result.ModifiedBuffer, tc.wantModified)
			}
		})
	}
}
