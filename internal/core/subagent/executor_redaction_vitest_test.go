// ChildChatHistory 工具结果脱敏的翻译测试（对应 TS core/subagent/executor.redaction.vitest.ts）。
//
// 来源：core/subagent/executor.redaction.vitest.ts
package subagent

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func TestChildChatHistoryRedactsSecretsBeforeStoringSubagentToolResult(t *testing.T) {
	util.ClearSecretRedactionVault()
	secret := "sk-" + "1234567890abcdef"
	history := NewChildChatHistory([]core.ChatHistoryItem{})
	history.AddAssistantMessage("", []map[string]any{
		{"id": "call-1", "name": "Bash", "arguments": map[string]any{}},
	}, nil, "")
	history.AddToolResult("call-1", "OPENAI_API_KEY="+secret)

	items := history.GetHistory()
	content := ""
	if len(items) > 0 && len(items[0].ToolCallStates) > 0 && len(items[0].ToolCallStates[0].Output) > 0 {
		content = items[0].ToolCallStates[0].Output[0].Content
	}
	if strings.Contains(content, secret) {
		t.Fatalf("content should not contain secret: %q", content)
	}
	if !strings.Contains(content, "[REDACTED:") {
		t.Fatalf("content should contain redaction placeholder: %q", content)
	}
	util.ClearSecretRedactionVault()
}
