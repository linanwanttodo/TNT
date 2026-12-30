// 系统提示词变更策略测试：保留、重写、追加与方言能力约束。
//
// 来源：extensions/cli/src/stream/systemPromptPolicy.test.ts
package stream_test

import (
	"testing"

	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
)

func spBoolPtr(value bool) *bool { return &value }

func decideSystemPrompt(input corestream.SystemPromptDecisionInput) corestream.SystemPromptDecision {
	return corestream.DecideSystemPrompt(input)
}

func TestDecideSystemPrompt(t *testing.T) {
	t.Run("rewrites on the first request in a series", func(t *testing.T) {
		decision := decideSystemPrompt(corestream.SystemPromptDecisionInput{
			Previous:                nil,
			Next:                    "instructions",
			SupportsInHistoryUpdate: spBoolPtr(true),
			StartsSeries:            true,
		})
		if decision.Action != corestream.SystemPromptActionRewrite {
			t.Fatalf("decision = %+v", decision)
		}
	})

	t.Run("keeps an unchanged prompt", func(t *testing.T) {
		previous := "same"
		decision := decideSystemPrompt(corestream.SystemPromptDecisionInput{
			Previous:                &previous,
			Next:                    "same",
			SupportsInHistoryUpdate: spBoolPtr(true),
			StartsSeries:            false,
		})
		if decision.Action != corestream.SystemPromptActionKeep {
			t.Fatalf("decision = %+v", decision)
		}
	})

	t.Run("rewrites when the prompt is cleared", func(t *testing.T) {
		previous := "old"
		decision := decideSystemPrompt(corestream.SystemPromptDecisionInput{
			Previous:                &previous,
			Next:                    "",
			SupportsInHistoryUpdate: spBoolPtr(true),
			StartsSeries:            false,
		})
		if decision.Action != corestream.SystemPromptActionRewrite {
			t.Fatalf("decision = %+v", decision)
		}
	})

	t.Run("rewrites when the route cannot place a system message in history", func(t *testing.T) {
		previous := "old"
		decision := decideSystemPrompt(corestream.SystemPromptDecisionInput{
			Previous:                &previous,
			Next:                    "new",
			SupportsInHistoryUpdate: spBoolPtr(false),
			StartsSeries:            false,
		})
		if decision.Action != corestream.SystemPromptActionRewrite {
			t.Fatalf("decision = %+v", decision)
		}
	})

	t.Run("appends a changed prompt on a supporting route", func(t *testing.T) {
		previous := "old"
		decision := decideSystemPrompt(corestream.SystemPromptDecisionInput{
			Previous:                &previous,
			Next:                    "new",
			SupportsInHistoryUpdate: spBoolPtr(true),
			CarriesInHistory:        spBoolPtr(true),
			StartsSeries:            false,
		})
		if decision.Action != corestream.SystemPromptActionAppend || decision.AppendedPrompt != "new" {
			t.Fatalf("decision = %+v", decision)
		}
	})

	t.Run("who says the dialect can carry it", func(t *testing.T) {
		t.Run("appends when the adapter declares it and nothing was configured", func(t *testing.T) {
			previous := "A"
			decision := decideSystemPrompt(corestream.SystemPromptDecisionInput{
				Previous:         &previous,
				Next:             "B",
				CarriesInHistory: spBoolPtr(true),
				StartsSeries:     false,
			})
			if decision.Action != corestream.SystemPromptActionAppend || decision.AppendedPrompt != "B" {
				t.Fatalf("decision = %+v", decision)
			}
		})

		t.Run("rewrites when the adapter does not declare it and nothing was configured", func(t *testing.T) {
			previous := "A"
			decision := decideSystemPrompt(corestream.SystemPromptDecisionInput{
				Previous:         &previous,
				Next:             "B",
				CarriesInHistory: spBoolPtr(false),
				StartsSeries:     false,
			})
			if decision.Action != corestream.SystemPromptActionRewrite {
				t.Fatalf("decision = %+v", decision)
			}
			nothing := decideSystemPrompt(corestream.SystemPromptDecisionInput{
				Previous:     &previous,
				Next:         "B",
				StartsSeries: false,
			})
			if nothing.Action != corestream.SystemPromptActionRewrite {
				t.Fatalf("decision = %+v", nothing)
			}
		})

		t.Run("appends on a declared false when the configuration insists, and says so", func(t *testing.T) {
			previous := "A"
			decision := decideSystemPrompt(corestream.SystemPromptDecisionInput{
				Previous:                &previous,
				Next:                    "B",
				SupportsInHistoryUpdate: spBoolPtr(true),
				CarriesInHistory:        spBoolPtr(false),
				StartsSeries:            false,
			})
			if decision.Action != corestream.SystemPromptActionAppend {
				t.Fatalf("decision = %+v", decision)
			}
			if !decision.ForcesUnsupportedDialect {
				t.Fatalf("forcesUnsupportedDialect = false, want true")
			}
		})

		t.Run("lets the configuration refuse even a willing dialect", func(t *testing.T) {
			previous := "A"
			decision := decideSystemPrompt(corestream.SystemPromptDecisionInput{
				Previous:                &previous,
				Next:                    "B",
				SupportsInHistoryUpdate: spBoolPtr(false),
				CarriesInHistory:        spBoolPtr(true),
				StartsSeries:            false,
			})
			if decision.Action != corestream.SystemPromptActionRewrite {
				t.Fatalf("decision = %+v", decision)
			}
		})
	})
}
