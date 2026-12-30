// 文件用途：advisorModels 的等价测试（FindAdvisorModel / IsSameModel）。
// 来源：core/advisor/advisorModels.vitest.ts
package advisor

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/config"
)

func testModel(name, model string, roles ...string) *config.ModelConfig {
	return &config.ModelConfig{Name: name, Provider: "openai", Model: model, Roles: roles}
}

func TestFindAdvisorModel(t *testing.T) {
	reviewer := testModel("reviewer", "gpt-4o", AdvisorModelRole)
	found := FindAdvisorModel([]*config.ModelConfig{
		nil,
		testModel("chat", "gpt-4o", "chat"),
		reviewer,
	}, "")
	if found != reviewer {
		t.Fatalf("expected reviewer model, got %+v", found)
	}

	if got := FindAdvisorModel([]*config.ModelConfig{testModel("model", "gpt-4o", "chat"), nil}, ""); got != nil {
		t.Fatalf("expected nil when no model takes the role, got %+v", got)
	}
	if got := FindAdvisorModel(nil, ""); got != nil {
		t.Fatalf("expected nil for nil models, got %+v", got)
	}
}

func TestIsSameModel(t *testing.T) {
	cases := []struct {
		name     string
		first    *config.ModelConfig
		second   *config.ModelConfig
		expected bool
	}{
		{"matches on the name an operator gave the entry", testModel("strong", "gpt-4o"), testModel("strong", "gpt-4o"), true},
		{"different names are different models", testModel("strong", "gpt-4o"), testModel("cheap", "gpt-4o"), false},
		{"falls back to model id when there is no name", testModel("", "gpt-4o"), testModel("", "gpt-4o"), true},
		{"different model ids are different models", testModel("", "gpt-4o"), testModel("", "gpt-4o-mini"), false},
		{"a missing model counts as different", nil, testModel("strong", "gpt-4o"), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsSameModel(tc.first, tc.second); got != tc.expected {
				t.Fatalf("IsSameModel = %v, want %v", got, tc.expected)
			}
		})
	}
}
