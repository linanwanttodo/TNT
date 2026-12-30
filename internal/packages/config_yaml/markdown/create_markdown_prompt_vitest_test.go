// 来源：packages/config-yaml/src/markdown/createMarkdownPrompt.vitest.ts
package markdown

import "testing"

func TestCreateMarkdownWithPromptFrontmatter(t *testing.T) {
	t.Run("creates formatted markdown", func(t *testing.T) {
		frontmatter := PromptFrontmatter{
			Name:        stringPtr("Test Prompt"),
			Description: stringPtr("A test prompt"),
			Invokable:   boolPtr(true),
		}
		result := CreateMarkdownWithPromptFrontmatter(frontmatter, "This is the prompt content")
		want := "---\nname: Test Prompt\ndescription: A test prompt\ninvokable: true\n---\n\nThis is the prompt content"
		if result != want {
			t.Fatalf("result =\n%s\nwant =\n%s", result, want)
		}
	})

	t.Run("empty frontmatter", func(t *testing.T) {
		result := CreateMarkdownWithPromptFrontmatter(PromptFrontmatter{}, "Simple prompt content")
		want := "---\n{}\n---\n\nSimple prompt content"
		if result != want {
			t.Fatalf("result =\n%s\nwant =\n%s", result, want)
		}
	})
}

func TestCreatePromptMarkdown(t *testing.T) {
	t.Run("all options", func(t *testing.T) {
		result := CreatePromptMarkdown("Test Prompt", "This is the prompt content", PromptMarkdownOptions{
			Description: stringPtr("A test prompt"),
			Invokable:   boolPtr(true),
		})
		want := "---\nname: Test Prompt\ndescription: A test prompt\ninvokable: true\n---\n\nThis is the prompt content"
		if result != want {
			t.Fatalf("result =\n%s\nwant =\n%s", result, want)
		}
	})

	t.Run("minimal configuration", func(t *testing.T) {
		result := CreatePromptMarkdown("Simple Prompt", "Simple content")
		want := "---\nname: Simple Prompt\n---\n\nSimple content"
		if result != want {
			t.Fatalf("result =\n%s\nwant =\n%s", result, want)
		}
	})

	t.Run("description only", func(t *testing.T) {
		result := CreatePromptMarkdown("Prompt with Description", "Content", PromptMarkdownOptions{
			Description: stringPtr("Test description"),
		})
		want := "---\nname: Prompt with Description\ndescription: Test description\n---\n\nContent"
		if result != want {
			t.Fatalf("result =\n%s\nwant =\n%s", result, want)
		}
	})

	t.Run("trims name and description", func(t *testing.T) {
		result := CreatePromptMarkdown("  Trim Test  ", "Content", PromptMarkdownOptions{
			Description: stringPtr("  Trimmed Description  "),
		})
		want := "---\nname: Trim Test\ndescription: Trimmed Description\n---\n\nContent"
		if result != want {
			t.Fatalf("result =\n%s\nwant =\n%s", result, want)
		}
	})

	t.Run("invokable false", func(t *testing.T) {
		result := CreatePromptMarkdown("Invokable False", "Content", PromptMarkdownOptions{
			Invokable: boolPtr(false),
		})
		want := "---\nname: Invokable False\ninvokable: false\n---\n\nContent"
		if result != want {
			t.Fatalf("result =\n%s\nwant =\n%s", result, want)
		}
	})
}
