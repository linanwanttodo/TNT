// edit 模板与 OsModels 动态模板的基本行为测试。
// 来源：core/llm/templates/edit.ts（无对应 TS 测试，补最小自检）
package templates

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func asMessages(t *testing.T, value any) []core.ChatMessage {
	t.Helper()
	messages, ok := value.([]core.ChatMessage)
	if !ok {
		t.Fatalf("expected []core.ChatMessage, got %T", value)
	}
	return messages
}

func TestOsModelsEditPromptFallsBackToGPT(t *testing.T) {
	data := map[string]string{"language": "go", "codeToEdit": "x", "userInput": "fix"}
	got := OsModelsEditPrompt(nil, data)
	want := GptEditPrompt(nil, data)
	if got != want {
		t.Fatalf("fallback mismatch:\n got %#v\nwant %#v", got, want)
	}
}

func TestOsModelsEditPromptFullRewriteAndSuffix(t *testing.T) {
	messages := asMessages(t, OsModelsEditPrompt(nil, map[string]string{
		"language":        "go",
		"codeToEdit":      "package main",
		"userInput":       "add main",
		"supportsPrefill": "true",
		"prefix":          "",
		"suffix":          "",
	}))
	if len(messages) != 2 {
		t.Fatalf("messages = %d", len(messages))
	}
	content, _ := messages[0].Content.(string)
	if !strings.HasPrefix(content, "```go\npackage main\n\n```\n\nPlease rewrite the entire code block above") {
		t.Fatalf("content = %q", content)
	}
	if strings.Contains(content, "<STOP EDITING HERE>") {
		t.Fatal("empty suffix must not add stop tag")
	}

	messages = asMessages(t, OsModelsEditPrompt(nil, map[string]string{
		"language":        "go",
		"codeToEdit":      "body",
		"userInput":       "fix",
		"supportsPrefill": "true",
		"prefix":          "head",
		"suffix":          " tail",
	}))
	content, _ = messages[0].Content.(string)
	if !strings.Contains(content, "<START EDITING HERE>") || !strings.Contains(content, "<STOP EDITING HERE>") {
		t.Fatalf("content = %q", content)
	}
	if !strings.Contains(content, `When you get to "<STOP EDITING HERE>", end your response.`) {
		t.Fatalf("missing suffix explanation: %q", content)
	}
	assistant, _ := messages[1].Content.(string)
	if !strings.HasSuffix(assistant, "```go\nhead<START EDITING HERE>\n") {
		t.Fatalf("assistant = %q", assistant)
	}

	// 后缀首行首字符非空白视为干净断点，不插入停机标记。
	messages = asMessages(t, OsModelsEditPrompt(nil, map[string]string{
		"language":        "go",
		"codeToEdit":      "body",
		"userInput":       "fix",
		"supportsPrefill": "true",
		"prefix":          "head",
		"suffix":          "tail",
	}))
	content, _ = messages[0].Content.(string)
	if strings.Contains(content, "<STOP EDITING HERE>") {
		t.Fatalf("clean break must not add stop tag: %q", content)
	}
}
