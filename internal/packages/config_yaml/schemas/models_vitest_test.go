// models schema 的移植测试：reasoningEffort 任意非空值、模型角色、模型级 contextLength/maxTokens。
//
// 来源：packages/config-yaml/src/schemas/models.vitest.ts
package schemas

import (
	"reflect"
	"testing"
)

func TestReasoningEffortSchemaAcceptsKnownAndUnknownEffortLevels(t *testing.T) {
	for _, effort := range []string{"minimal", "low", "medium", "high", "xhigh", "max", "off", "ultra-deep"} {
		parsed, err := CompletionOptionsSchema.Parse(map[string]any{"reasoningEffort": effort})
		if err != nil {
			t.Fatalf("effort %q rejected: %v", effort, err)
		}
		if parsed["reasoningEffort"] != effort {
			t.Fatalf("effort %q parsed as %v", effort, parsed["reasoningEffort"])
		}
	}
}

func TestReasoningEffortSchemaRejectsEmptyEffortLevel(t *testing.T) {
	if _, err := CompletionOptionsSchema.Parse(map[string]any{"reasoningEffort": "  "}); err == nil {
		t.Fatal("expected whitespace-only reasoningEffort to be rejected")
	}
	if _, err := ParseCompletionOptions(map[string]any{"reasoningEffort": "   "}); err == nil {
		t.Fatal("expected whitespace-only reasoningEffort to be rejected by typed parse")
	}
}

func TestModelRolesAcceptsTitleAndClassifyRoutingRoles(t *testing.T) {
	model, err := ParseModelConfig(map[string]any{
		"name":     "Cheap model",
		"provider": "openai",
		"model":    "cheap-1",
		"roles":    []any{"summarize", "title", "classify"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []string{"summarize", "title", "classify"}
	if !reflect.DeepEqual(model.Roles, want) {
		t.Fatalf("roles=%v want %v", model.Roles, want)
	}
}

func TestModelCapabilityFieldsAcceptModelLevelContextAndTokens(t *testing.T) {
	model, err := ParseModelConfig(map[string]any{
		"name":                     "Acme Ultra",
		"provider":                 "openai",
		"model":                    "acme-ultra-1",
		"contextLength":            500_000,
		"maxTokens":                64_000,
		"defaultCompletionOptions": map[string]any{"reasoningEffort": "ultra-deep"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if model.ContextLength == nil || *model.ContextLength != 500_000 {
		t.Fatalf("contextLength=%v", model.ContextLength)
	}
	if model.MaxTokens == nil || *model.MaxTokens != 64_000 {
		t.Fatalf("maxTokens=%v", model.MaxTokens)
	}
	if model.DefaultCompletionOptions == nil || model.DefaultCompletionOptions.ReasoningEffort == nil ||
		*model.DefaultCompletionOptions.ReasoningEffort != "ultra-deep" {
		t.Fatalf("defaultCompletionOptions=%+v", model.DefaultCompletionOptions)
	}
}
