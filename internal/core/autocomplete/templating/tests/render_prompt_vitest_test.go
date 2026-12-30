// renderPrompt 行为测试（翻译自 core/autocomplete/templating/__tests__/renderPrompt.vitest.ts）。
//
// 来源：core/autocomplete/templating/__tests__/renderPrompt.vitest.ts
package tests

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/autocomplete/snippets"
	"github.com/linanwanttodo/TNT/internal/core/autocomplete/templating"
	autocompleteutil "github.com/linanwanttodo/TNT/internal/core/autocomplete/util"
	"github.com/linanwanttodo/TNT/internal/core/llm"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

const defaultTemplate = "{{prefix}}|{{suffix}}"

func makeHelper() *autocompleteutil.HelperVars {
	return &autocompleteutil.HelperVars{
		Input: autocompleteutil.AutocompleteInput{
			Filepath: "file:///test.ts",
			Pos:      core.Position{Line: 0, Character: 0},
		},
		Options: core.TabAutocompleteOptions{
			Template:                                 defaultTemplate,
			MaxPromptTokens:                          2048,
			PrefixPercentage:                         0.5,
			MaxSuffixPercentage:                      0.5,
			ExperimentalIncludeClipboard:             false,
			UseRecentlyOpened:                        false,
			ExperimentalIncludeRecentlyVisitedRanges: false,
			ExperimentalIncludeRecentlyEditedRanges:  false,
			ExperimentalIncludeDiff:                  false,
			OnlyMyCode:                               false,
		},
		ModelName:         "test-model",
		Lang:              coreutil.Typescript,
		PrunedPrefix:      "PRUNED_PREFIX",
		PrunedSuffix:      "PRUNED_SUFFIX",
		PrunedCaretWindow: "PRUNED_PREFIXPRUNED_SUFFIX",
		Filepath:          "file:///test.ts",
		WorkspaceUris:     []string{},
	}
}

func renderPromptArgs(helper *autocompleteutil.HelperVars) templating.RenderPromptParams {
	return templating.RenderPromptParams{
		SnippetPayload: &snippets.SnippetPayload{},
		WorkspaceDirs:  []string{"file:///workspace"},
		Helper:         helper,
	}
}

func withTemplateForModel(t *testing.T, fn func(string) templating.AutocompleteTemplate) {
	t.Helper()
	previous := templating.TemplateForModelFn
	templating.TemplateForModelFn = fn
	t.Cleanup(func() { templating.TemplateForModelFn = previous })
}

func TestRenderPromptPrefixSuffixSelection(t *testing.T) {
	t.Run("uses manuallyPassPrefix when provided", func(t *testing.T) {
		helper := makeHelper()
		manual := "MANUAL"
		helper.Input.ManuallyPassPrefix = &manual

		result, err := templating.RenderPrompt(context.Background(), renderPromptArgs(helper))
		if err != nil {
			t.Fatalf("RenderPrompt error: %v", err)
		}
		if result.Suffix != "\n" {
			t.Fatalf("suffix = %q, want newline", result.Suffix)
		}
		if !strings.HasSuffix(result.Prefix, "MANUAL") {
			t.Fatalf("prefix = %q, want suffix MANUAL", result.Prefix)
		}
	})

	t.Run("falls back to prunedPrefix when no manual prefix", func(t *testing.T) {
		helper := makeHelper()
		result, err := templating.RenderPrompt(context.Background(), renderPromptArgs(helper))
		if err != nil {
			t.Fatalf("RenderPrompt error: %v", err)
		}
		if !strings.Contains(result.Prefix, "PRUNED_PREFIX") {
			t.Fatalf("prefix = %q, want to contain PRUNED_PREFIX", result.Prefix)
		}
	})
}

func TestRenderPromptTemplateRenderingPaths(t *testing.T) {
	t.Run("handles function template", func(t *testing.T) {
		withTemplateForModel(t, func(string) templating.AutocompleteTemplate {
			return templating.AutocompleteTemplate{
				Template: templating.TemplateFunc(func(p, s, _filepath, _reponame, _language string, _snips []snippets.AutocompleteSnippet, _uris []string) string {
					return "FUNC:" + p + "|" + s
				}),
				CompletionOptions: &core.BaseCompletionOptions{},
			}
		})

		helper := makeHelper()
		helper.Options.Template = ""

		result, err := templating.RenderPrompt(context.Background(), renderPromptArgs(helper))
		if err != nil {
			t.Fatalf("RenderPrompt error: %v", err)
		}
		if !strings.HasPrefix(result.Prompt, "FUNC:") {
			t.Fatalf("prompt = %q, want FUNC: prefix", result.Prompt)
		}
		if !strings.Contains(result.Prompt, "PRUNED_PREFIX") {
			t.Fatalf("prompt = %q, want to contain PRUNED_PREFIX", result.Prompt)
		}
	})
}

func TestRenderPromptCompilePrefixSuffixVsFormatting(t *testing.T) {
	t.Run("applies compilePrefixSuffix when provided", func(t *testing.T) {
		withTemplateForModel(t, func(string) templating.AutocompleteTemplate {
			return templating.AutocompleteTemplate{
				Template: defaultTemplate,
				CompilePrefixSuffix: func(p, s, _filepath, _reponame string, _snips []snippets.AutocompleteSnippet, _uris []string) (string, string) {
					return "COMP_" + p, "COMP_" + s
				},
				CompletionOptions: &core.BaseCompletionOptions{},
			}
		})

		helper := makeHelper()
		helper.Options.Template = ""

		result, err := templating.RenderPrompt(context.Background(), renderPromptArgs(helper))
		if err != nil {
			t.Fatalf("RenderPrompt error: %v", err)
		}
		if !strings.HasPrefix(result.Prefix, "COMP_PRUNED_PREFIX") {
			t.Fatalf("prefix = %q, want COMP_PRUNED_PREFIX", result.Prefix)
		}
	})

	t.Run("prepends formatted snippets when no compiler present", func(t *testing.T) {
		withTemplateForModel(t, func(string) templating.AutocompleteTemplate {
			return templating.AutocompleteTemplate{
				Template:          defaultTemplate,
				CompletionOptions: &core.BaseCompletionOptions{},
			}
		})

		helper := makeHelper()
		helper.Options.Template = ""
		workspaceDirs := []string{"file:///workspace"}
		formatted := templating.FormatSnippets(helper, nil, workspaceDirs)

		result, err := templating.RenderPrompt(context.Background(), renderPromptArgs(helper))
		if err != nil {
			t.Fatalf("RenderPrompt error: %v", err)
		}
		if !strings.HasPrefix(result.Prefix, formatted+"\n") {
			t.Fatalf("prefix = %q, want prefix %q", result.Prefix, formatted+"\n")
		}
	})
}

func TestRenderPromptWithTokenLimitParityAndPruning(t *testing.T) {
	t.Run("matches renderPrompt when llm is undefined", func(t *testing.T) {
		helper := makeHelper()

		res1, err := templating.RenderPrompt(context.Background(), renderPromptArgs(helper))
		if err != nil {
			t.Fatalf("RenderPrompt error: %v", err)
		}
		res2, err := templating.RenderPromptWithTokenLimit(context.Background(), templating.RenderPromptWithTokenLimitParams{
			SnippetPayload: &snippets.SnippetPayload{},
			WorkspaceDirs:  []string{"file:///workspace"},
			Helper:         helper,
			LLM:            nil,
		})
		if err != nil {
			t.Fatalf("RenderPromptWithTokenLimit error: %v", err)
		}
		if !reflect.DeepEqual(res2, res1) {
			t.Fatalf("result = %+v, want %+v", res2, res1)
		}
	})

	t.Run("prunes prefix/suffix to respect small context length", func(t *testing.T) {
		helper := makeHelper()
		// 用足够长的内容让真实分词计数超过小窗口预算
		helper.PrunedPrefix = strings.Repeat("A", 3000)
		maxTokens := 10
		llmStub := &templating.TokenLimitLLM{
			ContextLength: 120,
			ModelName:     "test-model",
			MaxTokens:     &maxTokens,
		}

		result, err := templating.RenderPromptWithTokenLimit(context.Background(), templating.RenderPromptWithTokenLimitParams{
			SnippetPayload: &snippets.SnippetPayload{},
			WorkspaceDirs:  []string{"file:///workspace"},
			Helper:         helper,
			LLM:            llmStub,
		})
		if err != nil {
			t.Fatalf("RenderPromptWithTokenLimit error: %v", err)
		}
		if len(result.Prefix) >= len(strings.Repeat("A", 3000)) {
			t.Fatalf("prefix length = %d, want < 3000", len(result.Prefix))
		}
		if tokens := llm.CountTokens(result.Prompt, "test-model"); tokens >= 120 {
			t.Fatalf("prompt tokens = %d, want < 120", tokens)
		}
	})
}

func TestRenderPromptStopTokenMerging(t *testing.T) {
	t.Run("returns stop tokens from getStopTokens", func(t *testing.T) {
		withTemplateForModel(t, func(string) templating.AutocompleteTemplate {
			return templating.AutocompleteTemplate{
				Template:          defaultTemplate,
				CompletionOptions: &core.BaseCompletionOptions{Stop: []string{"TEMPLATE_STOP"}},
			}
		})

		helper := makeHelper()
		helper.Options.Template = ""

		result, err := templating.RenderPrompt(context.Background(), renderPromptArgs(helper))
		if err != nil {
			t.Fatalf("RenderPrompt error: %v", err)
		}
		expected := templating.GetStopTokens(
			&core.BaseCompletionOptions{Stop: []string{"TEMPLATE_STOP"}},
			coreutil.Typescript,
			"test-model",
		)
		if !reflect.DeepEqual(result.CompletionOptions.Stop, expected) {
			t.Fatalf("stop tokens = %v, want %v", result.CompletionOptions.Stop, expected)
		}
	})
}
