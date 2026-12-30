// UpdatePlan 输入限制测试，逐条对应 TS 的 planMode.vitest.ts。
// 来源：core/tools/planMode.vitest.ts
package tools

import (
	"strings"
	"testing"
)

func TestUpdatePlanInputLimits(t *testing.T) {
	t.Run("refuses plan content with control characters", func(t *testing.T) {
		result, err := UpdatePlanTool.Run(map[string]any{
			"action":  "write",
			"content": "plan\x00with nul",
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(ToolResultContent(result), "control characters") {
			t.Fatalf("got %q", ToolResultContent(result))
		}
	})

	t.Run("refuses oversized plan content", func(t *testing.T) {
		result, err := UpdatePlanTool.Run(map[string]any{
			"action":  "write",
			"content": strings.Repeat("a", 300*1024),
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(ToolResultContent(result), "larger than") {
			t.Fatalf("got %q", ToolResultContent(result))
		}
	})
}
