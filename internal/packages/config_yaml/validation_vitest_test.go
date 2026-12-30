// isLikelyNonAutocompleteModel 测试：通用 instruct 模型告警、补全专用模型豁免。
//
// 来源：packages/config-yaml/src/validation.vitest.ts
package config_yaml

import "testing"

func TestIsLikelyNonAutocompleteModel(t *testing.T) {
	t.Run("flags general instruct models", func(t *testing.T) {
		for _, name := range []string{"mistral-large", "llama-3-instruct", "Mistral-Small"} {
			if !IsLikelyNonAutocompleteModel(name) {
				t.Errorf("IsLikelyNonAutocompleteModel(%q) = false, want true", name)
			}
		}
	})

	t.Run("exempts completion-trained variants", func(t *testing.T) {
		for _, name := range []string{"codestral-latest", "deepseek-coder", "mistral-coder-instruct", "qwen2.5-coder"} {
			if IsLikelyNonAutocompleteModel(name) {
				t.Errorf("IsLikelyNonAutocompleteModel(%q) = true, want false", name)
			}
		}
	})
}
