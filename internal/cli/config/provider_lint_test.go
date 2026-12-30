// 模型名与 provider 不匹配的配置期检查测试。
//
// 来源：extensions/cli/src/config/providerLint.test.ts
package config

import (
	"strings"
	"testing"

	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
)

func TestLintModelChoiceAndProvider(t *testing.T) {
	t.Run("names a Claude model sent to an OpenAI-shaped provider", func(t *testing.T) {
		mismatch := coreconfig.LintModelChoice("openai", "claude-sonnet-4-5")
		if mismatch == nil {
			t.Fatal("expected mismatch")
		}
		for _, expected := range []string{
			`Model "claude-sonnet-4-5"`, "provider: openai",
			"Anthropic Messages API", "refused by the provider",
		} {
			if !strings.Contains(mismatch.Message, expected) {
				t.Fatalf("message missing %q: %s", expected, mismatch.Message)
			}
		}
	})

	t.Run("names an OpenAI-shaped model sent to Anthropic", func(t *testing.T) {
		mismatch := coreconfig.LintModelChoice("anthropic", "gpt-4o")
		if mismatch == nil {
			t.Fatal("expected mismatch")
		}
		if !strings.Contains(mismatch.Message, "provider: anthropic") ||
			!strings.Contains(mismatch.Message, "answers only Claude models") {
			t.Fatalf("unexpected message: %s", mismatch.Message)
		}
	})

	t.Run("accepts the pairs that belong together", func(t *testing.T) {
		for _, pair := range [][2]string{
			{"anthropic", "claude-sonnet-4-5"},
			{"openai", "gpt-4o"},
			{"openai", "o3-mini"},
			{"deepseek", "deepseek-chat"},
			{"my-gateway", "claude-sonnet-4-5"},
			{"my-gateway", "gpt-4o"},
		} {
			if mismatch := coreconfig.LintModelChoice(pair[0], pair[1]); mismatch != nil {
				t.Fatalf("%v should pass, got %s", pair, mismatch.Message)
			}
		}
	})

	t.Run("fires on single-family providers and stays quiet on gateways", func(t *testing.T) {
		if coreconfig.LintModelChoice("deepseek", "claude-3-5-sonnet") == nil ||
			coreconfig.LintModelChoice("groq", "claude-sonnet-4-5") == nil {
			t.Fatal("single-family provider mismatch should fire")
		}
		for _, pair := range [][2]string{
			{"openrouter", "claude-sonnet-4-5"},
			{"azure", "claude-opus-4-5"},
			{"ollama", "claude-3-5-sonnet"},
			{"bedrock-anthropic", "gpt-4o-mini"},
		} {
			if mismatch := coreconfig.LintModelChoice(pair[0], pair[1]); mismatch != nil {
				t.Fatalf("gateway %v should stay quiet, got %s", pair, mismatch.Message)
			}
		}
	})

	t.Run("says nothing about entries that name neither a provider nor a model", func(t *testing.T) {
		if coreconfig.LintModelChoice("", "claude-sonnet-4-5") != nil ||
			coreconfig.LintModelChoice("openai", "") != nil {
			t.Fatal("incomplete pair should pass")
		}
		if got := coreconfig.LintConfiguredModels(nil); len(got) != 0 {
			t.Fatalf("expected no mismatches, got %v", got)
		}
	})

	t.Run("reports every offending pair at once, because a config is fixed in one edit", func(t *testing.T) {
		mismatches := coreconfig.LintConfiguredModels([]coreconfig.ModelEntry{
			{Provider: "openai", Model: "claude-sonnet-4-5"},
			{Provider: "openai", Model: "gpt-4o"},
			{Provider: "anthropic", Model: "gpt-4o"},
		})
		if len(mismatches) != 2 {
			t.Fatalf("expected 2 mismatches, got %d", len(mismatches))
		}
		err := coreconfig.AssertModelChoices([]coreconfig.ModelEntry{
			{Provider: "openai", Model: "claude-sonnet-4-5"},
			{Provider: "anthropic", Model: "gpt-4o"},
		})
		if err == nil {
			t.Fatal("expected error")
		}
		if lines := strings.Split(err.Error(), "\n"); len(lines) != 2 {
			t.Fatalf("expected 2 lines, got %d: %s", len(lines), err.Error())
		}
	})

	t.Run("lets a healthy config through", func(t *testing.T) {
		if err := coreconfig.AssertModelChoices([]coreconfig.ModelEntry{
			{Provider: "openai", Model: "gpt-4o"},
			{Provider: "anthropic", Model: "claude-sonnet-4-5"},
		}); err != nil {
			t.Fatalf("healthy config refused: %v", err)
		}
	})
}
