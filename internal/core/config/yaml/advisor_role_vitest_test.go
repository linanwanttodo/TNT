// configYamlToTntConfig 模型角色测试：只声明 advisor 角色的模型进入 advisor 桶。
//
// 来源：core/config/yaml/advisorRole.vitest.ts
package yaml

import (
	"context"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func TestAdvisorOnlyModelGoesIntoAdvisorBucket(t *testing.T) {
	originalClasses := LLMClasses
	defer func() { LLMClasses = originalClasses }()
	LLMClasses = []LLMClass{
		{
			ProviderName:   "openai",
			DefaultOptions: &BaseLLM{CompletionOptions: map[string]any{"maxTokens": 2048}},
			New: func(options *BaseLLM) *BaseLLM {
				return options
			},
		},
	}

	unrolled := AssistantUnrolled{
		Name:    "test-agent",
		Version: "1.0.0",
		Schema:  "v1",
		Models: []ModelConfig{
			{Name: "worker", Provider: "openai", Model: "gpt-4o", APIKey: "k"},
			{Name: "reviewer", Provider: "openai", Model: "o3", APIKey: "k", Roles: []string{"advisor"}},
		},
	}

	config, errorsList, err := ConfigYamlToTntConfig(context.Background(), unrolled, nil, core.IdeInfo{IdeType: "cli"}, "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(errorsList) != 0 {
		t.Fatalf("unexpected errors: %+v", errorsList)
	}
	chatModels := config.ModelsByRole["chat"]
	if len(chatModels) != 1 || chatModels[0].Title != "worker" {
		t.Fatalf("unexpected chat models: %+v", chatModels)
	}
	advisorModels := config.ModelsByRole["advisor"]
	if len(advisorModels) != 1 || advisorModels[0].Title != "reviewer" {
		t.Fatalf("unexpected advisor models: %+v", advisorModels)
	}
	if len(advisorModels[0].Roles) != 1 || advisorModels[0].Roles[0] != "advisor" {
		t.Fatalf("unexpected advisor roles: %+v", advisorModels[0].Roles)
	}
}
