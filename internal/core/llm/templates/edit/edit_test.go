// GPT/Codestral/Claude 编辑模板的输出自检。
// 来源：core/llm/templates/edit/*.ts（无对应 TS 测试，补最小自检）
package edit

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func TestGptEditPromptInsertion(t *testing.T) {
	got, ok := GptEditPrompt(nil, map[string]string{
		"language":   "go",
		"prefix":     "pre",
		"codeToEdit": "",
		"suffix":     "suf",
		"userInput":  "fix",
	}).(string)
	if !ok {
		t.Fatal("expected string")
	}
	want := "```go\npre[BLANK]suf\n```\n\n" +
		"Above is the file of code that the user is currently editing in. Their cursor is located at the \"[BLANK]\". They have requested that you fill in the \"[BLANK]\" with code that satisfies the following request:\n\n" +
		"\"fix\"\n\n" +
		"Please generate this code. Your output will be only the code that should replace the \"[BLANK]\", without repeating any of the prefix or suffix, without any natural language explanation, and without messing up indentation. Here is the code that will replace the \"[BLANK]\":"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestGptEditPromptFullFile(t *testing.T) {
	got, _ := GptEditPrompt(nil, map[string]string{
		"language":   "go",
		"codeToEdit": "package main",
		"userInput":  "fix",
	}).(string)
	want := "```go\npackage main\n```\n\n" +
		"Please rewrite the above file to address the following request:\n\n" +
		"fix\n\n" +
		"You should rewrite the entire file without any natural language explanation. DO NOT surround the code in a code block and DO NOT explain yourself."
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestGptEditPromptSectionRewrite(t *testing.T) {
	got, _ := GptEditPrompt(nil, map[string]string{
		"language":   "go",
		"codeToEdit": "old",
		"userInput":  "fix",
		"prefix":     "pre",
		"suffix":     "suf",
	}).(string)
	if !strings.Contains(got, "This is the prefix of the file:\n```go\npre\n```") ||
		!strings.Contains(got, "This is the suffix of the file:\n```go\nsuf\n```") ||
		!strings.HasSuffix(got, "Here is the rewritten code:") {
		t.Fatalf("unexpected section rewrite:\n%s", got)
	}
	if strings.Contains(got, "DO NOT output any natural language") == false {
		t.Fatalf("missing gpt section instruction:\n%s", got)
	}
}

func TestCodestralEditPrompt(t *testing.T) {
	insertion, _ := CodestralEditPrompt(nil, map[string]string{
		"language": "go", "prefix": "pre", "codeToEdit": "", "suffix": "suf", "userInput": "fix",
	}).(string)
	if !strings.Contains(insertion, "Above is the file of code that the user is currently editing in") {
		t.Fatalf("insertion = %q", insertion)
	}
	full, _ := CodestralEditPrompt(nil, map[string]string{
		"language": "go", "codeToEdit": "package main", "userInput": "fix",
	}).(string)
	if !strings.Contains(full, "Please rewrite the above file to address the following request:") {
		t.Fatalf("full = %q", full)
	}
	section, _ := CodestralEditPrompt(nil, map[string]string{
		"language": "go", "prefix": "pre", "codeToEdit": "old", "suffix": "suf", "userInput": "fix",
	}).(string)
	if !strings.Contains(section, `This is the "code to rewrite":`) ||
		!strings.HasSuffix(section, `Make sure not to rewrite any of the prefix or suffix:`) {
		t.Fatalf("section = %q", section)
	}
}

func TestClaudeEditPrompt(t *testing.T) {
	insertion, _ := ClaudeEditPrompt(nil, map[string]string{
		"language": "go", "prefix": "pre", "codeToEdit": "", "suffix": "suf", "userInput": "fix",
	}).(string)
	if !strings.HasPrefix(insertion, "```go\npre[BLANK]suf\n```") {
		t.Fatalf("insertion = %q", insertion)
	}
	rewrite, _ := ClaudeEditPrompt(nil, map[string]string{
		"language": "go", "prefix": "pre", "codeToEdit": "old", "suffix": "suf", "userInput": "fix",
	}).(string)
	if !strings.HasPrefix(rewrite, "The user has requested a section of code in a file to be rewritten.\n\n") ||
		!strings.HasSuffix(rewrite, "Here is the rewritten code:") {
		t.Fatalf("rewrite = %q", rewrite)
	}
}

func TestDefaultApplyPrompt(t *testing.T) {
	messages, ok := DefaultApplyPrompt(nil, map[string]string{
		"original_code": "old",
		"new_code":      "new",
	}).([]core.ChatMessage)
	if !ok || len(messages) != 2 {
		t.Fatalf("messages = %#v", messages)
	}
	content, _ := messages[0].Content.(string)
	if !strings.HasPrefix(content, "ORIGINAL CODE:\n```\nold\n```") ||
		!strings.HasSuffix(content, "- Preserve all unchanged code exactly as-is.") {
		t.Fatalf("content = %q", content)
	}
	assistant, _ := messages[1].Content.(string)
	if assistant != "```\n" {
		t.Fatalf("assistant = %q", assistant)
	}
}
