// 文件用途：getAdjustedTokenCount 的等价测试（模型族系数与边界情况）。
// 来源：core/llm/getAdjustedTokenCount.vitest.ts
package llm

import "testing"

func TestGetAdjustedTokenCountFromModel(t *testing.T) {
	cases := []struct {
		name      string
		base      int
		modelName string
		want      int
	}{
		{"non-special gpt-4", 100, "gpt-4", 100},
		{"non-special llama2", 100, "llama2", 100},
		{"non-special random-model", 100, "random-model", 100},
		{"claude-3-opus", 100, "claude-3-opus", 123},
		{"claude-3.5-sonnet", 100, "claude-3.5-sonnet", 123},
		{"CLAUDE-2 case insensitive", 100, "CLAUDE-2", 123},
		{"claude 50 ceils to 62", 50, "claude", 62},
		{"gemini-pro", 100, "gemini-pro", 118},
		{"gemini-1.5-pro", 100, "gemini-1.5-pro", 118},
		{"GEMINI-flash", 100, "GEMINI-flash", 118},
		{"gemini 50 ceils to 59", 50, "gemini", 59},
		{"mistral-large", 100, "mistral-large", 126},
		{"mixtral-8x7b", 100, "mixtral-8x7b", 126},
		{"devstral", 100, "devstral", 126},
		{"CODESTRAL", 100, "CODESTRAL", 126},
		{"mistral 50 ceils to 63", 50, "mistral", 63},
		{"zero tokens", 0, "claude", 0},
		{"gemini 1 ceils to 2", 1, "gemini", 2},
		{"mixtral 1000", 1000, "mixtral", 1260},
		{"empty model name", 100, "", 100},
		{"mixed case claude", 100, "ClAuDe-3-OpUs", 123},
		{"mixed case gemini", 100, "GeMiNi-PrO", 118},
		{"mixed case mixtral", 100, "MiXtRaL", 126},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := GetAdjustedTokenCountFromModel(tc.base, tc.modelName); got != tc.want {
				t.Fatalf("GetAdjustedTokenCountFromModel(%d, %q) = %d, want %d", tc.base, tc.modelName, got, tc.want)
			}
		})
	}
}
