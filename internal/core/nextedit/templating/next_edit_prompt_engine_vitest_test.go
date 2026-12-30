// 文件用途：next-edit 提示词模板注册表与渲染器的等价测试（翻译自 TS vitest）。
// 来源：core/nextEdit/templating/NextEditPromptEngine.vitest.ts
package templating

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/llm"
	"github.com/linanwanttodo/TNT/internal/core/nextedit"
)

func TestNextEditModelTemplates(t *testing.T) {
	t.Run("should contain templates for all supported models", func(t *testing.T) {
		if _, ok := NextEditModelTemplates[llm.NextEditModelMercuryCoder]; !ok {
			t.Fatal("missing mercury-coder template")
		}
		if _, ok := NextEditModelTemplates[llm.NextEditModelInstinct]; !ok {
			t.Fatal("missing instinct template")
		}
	})

	t.Run("mercury-coder template should contain expected tokens", func(t *testing.T) {
		template := NextEditModelTemplates[llm.NextEditModelMercuryCoder].Template
		for _, needle := range []string{
			nextedit.MercuryRecentlyViewedCodeSnippetsOpen,
			nextedit.MercuryRecentlyViewedCodeSnippetsClose,
			nextedit.MercuryCurrentFileContentOpen,
			nextedit.MercuryCurrentFileContentClose,
			nextedit.MercuryEditDiffHistoryOpen,
			nextedit.MercuryEditDiffHistoryClose,
			"{{{recentlyViewedCodeSnippets}}}",
			"{{{currentFileContent}}}",
			"{{{editDiffHistory}}}",
			"{{{currentFilePath}}}",
		} {
			if !strings.Contains(template, needle) {
				t.Fatalf("template missing %q", needle)
			}
		}
	})

	t.Run("instinct template should contain expected tokens", func(t *testing.T) {
		template := NextEditModelTemplates[llm.NextEditModelInstinct].Template
		for _, needle := range []string{
			nextedit.InstinctUserPromptPrefix,
			"### Context:",
			"### User Edits:",
			"### User Excerpt:",
			"{{{contextSnippets}}}",
			"{{{currentFileContent}}}",
			"{{{editDiffHistory}}}",
			"{{{currentFilePath}}}",
		} {
			if !strings.Contains(template, needle) {
				t.Fatalf("template missing %q", needle)
			}
		}
	})
}

func TestPromptTemplateRenderer(t *testing.T) {
	t.Run("should render a template with provided variables", func(t *testing.T) {
		renderer := NewPromptTemplateRenderer("Hello {{{name}}}, you have {{{count}}} messages")
		result := renderer.Render(map[string]string{"name": "Alice", "count": "5"})
		if result != "Hello Alice, you have 5 messages" {
			t.Fatalf("got %q", result)
		}
	})

	t.Run("should handle missing variables gracefully", func(t *testing.T) {
		renderer := NewPromptTemplateRenderer("Hello {{{name}}}")
		if result := renderer.Render(map[string]string{}); result != "Hello " {
			t.Fatalf("got %q", result)
		}
	})

	t.Run("should render complex templates correctly", func(t *testing.T) {
		renderer := NewPromptTemplateRenderer(NextEditModelTemplates[llm.NextEditModelMercuryCoder].Template)
		result := renderer.Render(map[string]string{
			"recentlyViewedCodeSnippets": "snippet1",
			"currentFileContent":         "file content",
			"editDiffHistory":            "diff history",
			"currentFilePath":            "file.py",
		})
		for _, needle := range []string{"snippet1", "file content", "diff history", "current_file_path: file.py"} {
			if !strings.Contains(result, needle) {
				t.Fatalf("rendered template missing %q: %q", needle, result)
			}
		}
	})
}

func TestGetTemplateForModel(t *testing.T) {
	t.Run("should return the correct template for a supported model", func(t *testing.T) {
		template, err := GetTemplateForModel(llm.NextEditModelMercuryCoder)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if template != NextEditModelTemplates[llm.NextEditModelMercuryCoder].Template {
			t.Fatalf("got template %q", template)
		}
	})

	t.Run("should throw an error for an unsupported model", func(t *testing.T) {
		_, err := GetTemplateForModel("unsupported")
		if err == nil || err.Error() != "Model unsupported is not supported for next edit." {
			t.Fatalf("got error %v", err)
		}
	})
}
