// `/info` 用量块的测试：无价格但有用量时仍显示 token。
//
// 来源：extensions/cli/src/startup/infoUsage.test.ts
package startup

import (
	"strings"
	"testing"
)

func TestInfoUsageBlock(t *testing.T) {
	t.Run("shows tokens when a provider reports no price", func(t *testing.T) {
		lines := strings.Join(FormatUsageLines(InfoUsage{
			PromptTokens:     1200,
			CompletionTokens: 340,
		}), "\n")

		for _, want := range []string{"1,200", "340", "1,540"} {
			if !strings.Contains(lines, want) {
				t.Fatalf("output %q missing %q", lines, want)
			}
		}
		if strings.Contains(lines, "No usage data yet") {
			t.Fatalf("output %q unexpectedly has empty marker", lines)
		}
		if strings.Contains(lines, "Total Cost") {
			t.Fatalf("output %q unexpectedly has cost line", lines)
		}
	})

	t.Run("shows the cost when there is one, and nothing when there is none", func(t *testing.T) {
		withCost := strings.Join(FormatUsageLines(InfoUsage{
			TotalCost:    0.031,
			PromptTokens: 10,
		}), "\n")
		if !strings.Contains(withCost, "$0.031000") {
			t.Fatalf("output %q missing cost", withCost)
		}
		empty := strings.Join(FormatUsageLines(InfoUsage{}), "\n")
		if !strings.Contains(empty, "No usage data yet") {
			t.Fatalf("output %q missing empty marker", empty)
		}
	})
}
