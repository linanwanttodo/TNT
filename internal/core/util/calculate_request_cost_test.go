package util

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)


func TestModelsDevPricingCoversOfficialModels(t *testing.T) {
	usage := core.Usage{PromptTokens: 1_000_000, CompletionTokens: 1_000_000}
	cost := CalculateRequestCost("anthropic", "deepseek-flash", usage)
	if cost == nil || cost.Cost <= 0 {
		t.Fatalf("deepseek-flash cost = %+v, want built-in models.dev price", cost)
	}
	want := 0.15 + 0.6
	if diff := cost.Cost - want; diff < -0.001 || diff > 0.001 {
		t.Fatalf("deepseek-flash cost = %v, want %v", cost.Cost, want)
	}
}

func TestConfiguredPricingOverridesModelsDev(t *testing.T) {
	prev := ModelPricingProvider
	ModelPricingProvider = func(model string) *TokenPrices {
		if model == "deepseek-flash" {
			return &TokenPrices{Input: 1, Output: 2, CacheRead: 0.5, CacheWrite: 1}
		}
		return nil
	}
	t.Cleanup(func() { ModelPricingProvider = prev })
	cost := CalculateRequestCost("anthropic", "deepseek-flash", core.Usage{PromptTokens: 1_000_000, CompletionTokens: 1_000_000})
	if cost == nil || cost.Cost != 3 {
		t.Fatalf("configured price cost = %+v, want 3", cost)
	}
}

