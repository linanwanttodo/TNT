// 文件用途：各 provider supportsFim 能力测试。
// 来源：core/llm/llms/test/supportsFim.vitest.ts
package test

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm/llms"
)

func TestSupportsFim(t *testing.T) {
	cases := []struct {
		name   string
		newLLM func(core.LLMOptions) interface{ SupportsFim() bool }
		model  string
		want   bool
	}{
		{"Vllm", func(o core.LLMOptions) interface{ SupportsFim() bool } { return llms.NewVllm(o) }, "any-model", false},
		{"Anthropic", func(o core.LLMOptions) interface{ SupportsFim() bool } { return llms.NewAnthropic(o) }, "claude-3-5-sonnet-latest", false},
		{"FunctionNetwork", func(o core.LLMOptions) interface{ SupportsFim() bool } { return llms.NewFunctionNetwork(o) }, "any-model", false},
		{"OpenAI", func(o core.LLMOptions) interface{ SupportsFim() bool } { return llms.NewOpenAI(o) }, "codestral", false},
		{"Mistral", func(o core.LLMOptions) interface{ SupportsFim() bool } { return llms.NewMistral(o) }, "codestral", true},
		{"Deepseek", func(o core.LLMOptions) interface{ SupportsFim() bool } { return llms.NewDeepseek(o) }, "deepseek-chat", true},
	}

	for _, tc := range cases {
		t.Run("supportsFim returns "+map[bool]string{true: "true", false: "false"}[tc.want]+" for "+tc.name, func(t *testing.T) {
			instance := tc.newLLM(core.LLMOptions{Model: tc.model, APIKey: "test-key"})
			if got := instance.SupportsFim(); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}
