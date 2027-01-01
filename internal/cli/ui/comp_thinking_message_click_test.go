// 折叠思考块点击展开测试。
// 来源：extensions/cli/src/ui/components/ThinkingMessage.click.test.tsx
package ui

import (
	"strings"
	"testing"
)

func TestFoldedThinkingExpandsOnClick(t *testing.T) {
	ResetReasoningFold()
	message := NewThinkingMessage(ThinkingMessageProps{Thought: "consider the cache line"})
	folded := strings.Join(message.Render(), "\n")
	if strings.Contains(folded, "consider the cache line") {
		t.Fatalf("folded block should hide thought: %q", folded)
	}
	message.Click()
	expanded := strings.Join(message.Render(), "\n")
	if !strings.Contains(expanded, "consider the cache line") {
		t.Fatalf("click should expand thought: %q", expanded)
	}
}
