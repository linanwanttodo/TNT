// Lazy apply 流式测试（翻译自 core/edit/lazy/streamLazyApply.vitest.ts）。
//
// 来源：core/edit/lazy/streamLazyApply.vitest.ts
package lazy

import (
	"context"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

// mockLLM 按 TS 测试里的 mock 行为逐条产出片段。
type mockLLM struct {
	chunks []string
}

func (m *mockLLM) ModelName() string    { return "claude-3-5-sonnet-20241022" }
func (m *mockLLM) ProviderName() string { return "anthropic" }

func (m *mockLLM) StreamChat(
	ctx context.Context,
	messages []core.ChatMessage,
	options *core.LLMFullCompletionOptions,
	messageOptions *core.MessageOption,
	emit func(core.ChatMessage) error,
) (core.PromptLog, error) {
	for _, chunk := range m.chunks {
		if err := emit(core.ChatMessage{Role: "assistant", Content: chunk}); err != nil {
			return core.PromptLog{}, err
		}
	}
	return core.PromptLog{}, nil
}

func runStreamLazyApply(t *testing.T, oldCode, filename, newCode string, llm LazyLLM) []core.DiffLine {
	t.Helper()
	seq, err := StreamLazyApply(context.Background(), oldCode, filename, newCode, llm)
	if err != nil {
		t.Fatal(err)
	}
	var diffLines []core.DiffLine
	for line := range seq {
		diffLines = append(diffLines, line)
	}
	return diffLines
}

func joinedDiff(diffLines []core.DiffLine) string {
	lines := make([]string, 0, len(diffLines))
	for _, d := range diffLines {
		lines = append(lines, d.Line)
	}
	return strings.Join(lines, "\n")
}

func TestStreamLazyApply(t *testing.T) {
	t.Run("should handle markdown files with nested blocks without stopping early", func(t *testing.T) {
		oldCode := "# Project\n\nBasic readme content."
		newCode := "# Project Structure\n\n```markdown README.md\n# Project Structure\n\n```\n.\n├── src/\n│   └── main.js\n└── package.json\n```\n```"
		llm := &mockLLM{chunks: []string{
			"# Project Structure", "", "```markdown README.md", "# Project Structure", "",
			"```", ".", "├── src/", "│   └── main.js", "└── package.json", "```", "```",
		}}
		diffLines := runStreamLazyApply(t, oldCode, "README.md", newCode, llm)
		if len(diffLines) == 0 {
			t.Fatal("expected non-empty diff")
		}
		allContent := joinedDiff(diffLines)
		if !strings.Contains(allContent, "```markdown README.md") {
			t.Fatalf("missing nested markdown: %q", allContent)
		}
		if !strings.Contains(allContent, "└── package.json") {
			t.Fatalf("missing footer: %q", allContent)
		}
		if !strings.Contains(allContent, "src/") {
			t.Fatalf("truncated early: %q", allContent)
		}
	})

	t.Run("should handle JavaScript files correctly", func(t *testing.T) {
		oldCode := "function calculateSum(a, b) {\n  return a + b;\n}"
		newCode := "function calculateSum(a, b) {\n  return a + b;\n}\n\nfunction calculateProduct(a, b) {\n  return a * b;\n}"
		llm := &mockLLM{chunks: []string{
			"function calculateSum(a, b) {", "  return a + b;", "}",
			"", "function calculateProduct(a, b) {", "  return a * b;", "}",
		}}
		diffLines := runStreamLazyApply(t, oldCode, "calculator.js", newCode, llm)
		if len(diffLines) == 0 {
			t.Fatal("expected non-empty diff")
		}
		allContent := joinedDiff(diffLines)
		if !strings.Contains(allContent, "calculateSum") || !strings.Contains(allContent, "calculateProduct") {
			t.Fatalf("missing functions: %q", allContent)
		}
	})

	t.Run("should handle Python files correctly", func(t *testing.T) {
		oldCode := "def calculate_sum(a, b):\n    return a + b"
		newCode := "def calculate_sum(a, b):\n    return a + b\n\ndef calculate_product(a, b):\n    return a * b"
		llm := &mockLLM{chunks: []string{
			"def calculate_sum(a, b):", "    return a + b", "",
			"def calculate_product(a, b):", "    return a * b",
		}}
		diffLines := runStreamLazyApply(t, oldCode, "calculator.py", newCode, llm)
		if len(diffLines) == 0 {
			t.Fatal("expected non-empty diff")
		}
		allContent := joinedDiff(diffLines)
		if !strings.Contains(allContent, "calculate_sum") || !strings.Contains(allContent, "calculate_product") {
			t.Fatalf("missing functions: %q", allContent)
		}
	})

	t.Run("should handle UNCHANGED_CODE markers in responses", func(t *testing.T) {
		oldCode := "function oldFunction() {\n  return 'old';\n}\n\nfunction existingFunction() {\n  return 'existing';\n}"
		newCode := "function newFunction() {\n  return 'new';\n}\n\nfunction existingFunction() {\n  return 'existing';\n}\n\nfunction anotherFunction() {\n  return 'updated';\n}"
		llm := &mockLLM{chunks: []string{
			"function newFunction() {", "  return 'new';", "}", "", "// ... unchanged code ...", "",
			"function anotherFunction() {", "  return 'updated';", "}",
		}}
		diffLines := runStreamLazyApply(t, oldCode, "example.js", newCode, llm)
		if len(diffLines) == 0 {
			t.Fatal("expected non-empty diff")
		}
		allContent := joinedDiff(diffLines)
		if !strings.Contains(allContent, "newFunction") || !strings.Contains(allContent, "anotherFunction") {
			t.Fatalf("missing functions: %q", allContent)
		}
	})

	t.Run("should handle TypeScript files correctly", func(t *testing.T) {
		oldCode := "interface User {\n  id: number;\n}"
		newCode := "interface User {\n  id: number;\n  name: string;\n}\n\nfunction getUser(id: number): User {\n  return { id, name: 'Test User' };\n}"
		llm := &mockLLM{chunks: []string{
			"interface User {", "  id: number;", "  name: string;", "}",
			"", "function getUser(id: number): User {", "  return { id, name: 'Test User' };", "}",
		}}
		diffLines := runStreamLazyApply(t, oldCode, "user.ts", newCode, llm)
		if len(diffLines) == 0 {
			t.Fatal("expected non-empty diff")
		}
		allContent := joinedDiff(diffLines)
		for _, expected := range []string{"interface User", "getUser", "name: string"} {
			if !strings.Contains(allContent, expected) {
				t.Fatalf("missing %q in %q", expected, allContent)
			}
		}
	})

	t.Run("should work with empty LLM responses", func(t *testing.T) {
		llm := &mockLLM{}
		seq, err := StreamLazyApply(context.Background(),
			"function test() { return 1; }", "test.js",
			"function test() { return 2; }", llm)
		if err != nil {
			t.Fatal(err)
		}
		_ = seq
	})

	t.Run("should correctly identify markdown vs non-markdown files", func(t *testing.T) {
		markdownFiles := []string{"README.md", "docs.markdown", "example.gfm"}
		nonMarkdownFiles := []string{"script.js", "code.py", "style.css", "component.tsx"}
		llm := &mockLLM{chunks: []string{"function test() {", "  return true;", "}"}}
		allFiles := append(append([]string(nil), markdownFiles...), nonMarkdownFiles...)
		for _, filename := range allFiles {
			diffLines := runStreamLazyApply(t, "function test() { return false; }", filename,
				"function test() { return true; }", llm)
			if len(diffLines) == 0 {
				t.Fatalf("%s: expected non-empty diff", filename)
			}
			if !strings.Contains(joinedDiff(diffLines), "test") {
				t.Fatalf("%s: missing test content", filename)
			}
		}
	})

	t.Run("should handle regular markdown files with simple code blocks", func(t *testing.T) {
		oldCode := "# Old Content"
		newCode := "# Debug Test Folder\nThe sole purpose of this folder is to open it when debugging.\n\n## File Structure\n```\ndebug-test-folder/\n├── AdvancedPage.tsx\n├── Calculator.java\n├── Dockerfile\n└── test.ts\n```"
		llm := &mockLLM{chunks: []string{
			"# Debug Test Folder",
			"The sole purpose of this folder is to open it when debugging.",
			"",
			"## File Structure",
			"```",
			"debug-test-folder/",
			"├── AdvancedPage.tsx",
			"├── Calculator.java",
			"├── Dockerfile",
			"└── test.ts",
			"```",
		}}
		diffLines := runStreamLazyApply(t, oldCode, "README.md", newCode, llm)
		if len(diffLines) == 0 {
			t.Fatal("expected non-empty diff")
		}
		allContent := joinedDiff(diffLines)
		for _, expected := range []string{
			"Debug Test Folder", "File Structure", "debug-test-folder/",
			"├── AdvancedPage.tsx", "└── test.ts", "Calculator.java", "Dockerfile",
		} {
			if !strings.Contains(allContent, expected) {
				t.Fatalf("missing %q in %q", expected, allContent)
			}
		}
	})
}
