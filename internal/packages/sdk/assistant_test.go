// 文件说明：Assistant 配置包装的自检测试（模型查找与 system message 拼接）。
// 来源：packages/sdk/typescript/src/Assistant.ts（TS 侧无对应测试）
package sdk

import (
	"testing"
)

func TestAssistantGetModel(t *testing.T) {
	a := NewAssistant(map[string]any{
		"models": []any{
			map[string]any{"model": "gpt-4o"},
			map[string]any{"model": "anthropic/claude-3"},
			map[string]any{"model": "ollama/llama3"},
		},
	})
	if got, err := a.GetModel(""); err != nil || got != "gpt-4o" {
		t.Fatalf("GetModel(\"\") = %q, %v", got, err)
	}
	if got, err := a.GetModel("claude-3"); err != nil || got != "anthropic/claude-3" {
		t.Fatalf("contains match = %q, %v", got, err)
	}
	if got, err := a.GetModel("llama3"); err != nil || got != "ollama/llama3" {
		t.Fatalf("suffix match = %q, %v", got, err)
	}
	if got, err := a.GetModel("gpt-4o"); err != nil || got != "gpt-4o" {
		t.Fatalf("exact match = %q, %v", got, err)
	}
	if _, err := a.GetModel("unknown"); err == nil {
		t.Fatal("expected error for unknown model")
	}
}

func TestAssistantNoModels(t *testing.T) {
	if _, err := NewAssistant(nil).GetModel(""); err == nil {
		t.Fatal("expected error for empty config")
	}
	if _, err := NewAssistant(map[string]any{"models": []any{}}).GetModel("x"); err == nil {
		t.Fatal("expected error for empty models")
	}
}

func TestAssistantSystemMessage(t *testing.T) {
	a := NewAssistant(map[string]any{
		"rules": []any{
			"first rule",
			nil,
			map[string]any{"rule": "second rule"},
			"",
		},
	})
	if got := a.SystemMessage(); got != "first rule\nsecond rule" {
		t.Fatalf("SystemMessage = %q", got)
	}
	if got := NewAssistant(nil).SystemMessage(); got != "" {
		t.Fatalf("empty config SystemMessage = %q", got)
	}
	if got := NewAssistant(map[string]any{"rules": "not-an-array"}).SystemMessage(); got != "" {
		t.Fatalf("non-array rules SystemMessage = %q", got)
	}
}
