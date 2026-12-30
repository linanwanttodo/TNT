// 文件用途：autodetect 的等价测试（模板类型推断、优先级与 next-edit 能力判断）。
// 来源：core/llm/autodetect.vitest.ts
package llm

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func TestAutodetectTemplateType(t *testing.T) {
	cases := []struct {
		model string
		want  string
	}{
		// CodeLlama 70B
		{"codellama-70b", "codellama-70b"},
		{"CodeLlama-70B", "codellama-70b"},
		{"codellama-70b-instruct", "codellama-70b"},
		{"CodeLlama-70B-Python", "codellama-70b"},
		// 无需模板
		{"gpt-4", ""},
		{"gpt-3.5-turbo", ""},
		{"GPT-4", ""},
		{"command-r", ""},
		{"aya-23", ""},
		{"chat-bison", ""},
		{"pplx-70b", ""},
		{"gemini-pro", ""},
		{"grok-beta", ""},
		{"moonshot-v1", ""},
		{"mercury-chat", ""},
		{"o3-mini", ""},
		{"o4", ""},
		{"claude-sonnet-4-20250514", "none"},
		{"claude-3-7-sonnet-latest", "none"},
		// llama3
		{"llama3", "llama3"},
		{"llama-3", "llama3"},
		{"Llama3-8B", "llama3"},
		{"llama-3:70b", "llama3"},
		// llava
		{"llava", "llava"},
		{"LLaVA", "llava"},
		{"llava-1.5", "llava"},
		{"llava-v1.6", "llava"},
		// tinyllama -> zephyr
		{"tinyllama", "zephyr"},
		{"TinyLlama", "zephyr"},
		{"tinyllama-1.1b", "zephyr"},
		// xwin
		{"xwin", "xwin-coder"},
		{"XWin", "xwin-coder"},
		{"xwin-coder", "xwin-coder"},
		// dolphin -> chatml
		{"dolphin", "chatml"},
		{"Dolphin", "chatml"},
		{"dolphin-2.1", "chatml"},
		// gemma
		{"gemma", "gemma"},
		{"Gemma", "gemma"},
		{"gemma-7b", "gemma"},
		// phi2
		{"phi2", "phi2"},
		{"Phi2", "phi2"},
		{"microsoft-phi2", "phi2"},
		// phind
		{"phind", "phind"},
		{"Phind", "phind"},
		{"phind-codellama", "phind"},
		// llama2
		{"llama", "llama2"},
		{"Llama", "llama2"},
		{"llama2", "llama2"},
		{"llama-2", "llama2"},
		{"codellama", "llama2"},
		// zephyr
		{"zephyr", "zephyr"},
		{"Zephyr", "zephyr"},
		{"zephyr-7b", "zephyr"},
		// claude
		{"claude", "none"},
		{"Claude", "none"},
		{"claude-3", "none"},
		{"claude-3-opus", "none"},
		// codestral
		{"codestral", "none"},
		{"Codestral", "none"},
		{"codestral-22b", "none"},
		// nova
		{"nova", "none"},
		{"Nova", "none"},
		{"nova-pro", "none"},
		{"nova-lite", "none"},
		{"nova-micro", "none"},
		{"nova-premier", "none"},
		{"amazon-nova-pro", "none"},
		{"amazon-nova-lite", "none"},
		{"amazon-nova-micro", "none"},
		{"amazon-nova-premier", "none"},
		// alpaca / wizard
		{"alpaca", "alpaca"},
		{"Alpaca", "alpaca"},
		{"wizard", "alpaca"},
		{"Wizard", "alpaca"},
		{"wizardlm", "alpaca"},
		// mistral / mixtral
		{"mistral", "llama2"},
		{"Mistral", "llama2"},
		{"mixtral", "llama2"},
		{"Mixtral", "llama2"},
		{"mistral-7b", "llama2"},
		// deepseek
		{"deepseek", "deepseek"},
		{"DeepSeek", "deepseek"},
		{"deepseek-coder", "deepseek"},
		// openchat / ninja
		{"ninja", "openchat"},
		{"Ninja", "openchat"},
		{"openchat", "openchat"},
		{"OpenChat", "openchat"},
		// neural-chat
		{"neural-chat", "neural-chat"},
		{"Neural-Chat", "neural-chat"},
		{"intel-neural-chat", "neural-chat"},
		// granite
		{"granite", "granite"},
		{"granite2:8b", "granite"},
		{"Granite", "granite"},
		{"granite-code", "granite"},
		// 其他 -> chatml
		{"unknown-model", "chatml"},
		{"random-ai", "chatml"},
		{"", "chatml"},
		// 大小写与优先级
		{"LLAMA3", "llama3"},
		{"CLAUDE", "none"},
		{"llama-3-8b-instruct", "llama3"},
		{"gpt-4-turbo-preview", ""},
		{"claude-3-opus-20240229", "none"},
		{"mistral-7b-instruct-v0.1", "llama2"},
		{"llama3-chat", "llama3"},
		{"gpt-llama", ""},
		{"claude-llama", "llama2"},
	}
	for _, tc := range cases {
		if got := AutodetectTemplateType(tc.model); got != tc.want {
			t.Errorf("AutodetectTemplateType(%q) = %q, want %q", tc.model, got, tc.want)
		}
	}
}

func TestModelSupportsNextEdit(t *testing.T) {
	yes, no := true, false
	cases := []struct {
		name  string
		cap   *core.ModelCapability
		model string
		title string
		want  bool
	}{
		{"capabilities nextEdit true", &core.ModelCapability{NextEdit: &yes}, "any-model", "", true},
		{"capabilities nextEdit false", &core.ModelCapability{NextEdit: &no}, "mercury-coder", "", false},
		{"capabilities override model name", &core.ModelCapability{NextEdit: &no}, "instinct", "", false},
		{"mercury-coder case insensitive", nil, "Mercury-Coder", "", true},
		{"instinct", nil, "instinct", "", true},
		{"substring", nil, "my-mercury-coder-v2", "", true},
		{"title contains supported name", nil, "some-model", "mercury-coder deployment", true},
		{"title contains instinct", nil, "some-model", "instinct deployment", true},
		{"unsupported model", nil, "gpt-4", "GPT-4 Model", false},
		{"empty model and title", nil, "", "", false},
		{"no supported names", nil, "claude-3", "Claude 3 Sonnet", false},
		{"case insensitive", nil, "MERCURY-CODER", "instinct", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ModelSupportsNextEdit(tc.cap, tc.model, tc.title); got != tc.want {
				t.Fatalf("ModelSupportsNextEdit = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestModelSupportsImages(t *testing.T) {
	yes := true
	if !ModelSupportsImages("unknown", "any-model", "", &core.ModelCapability{UploadImage: &yes}) {
		t.Fatalf("capabilities.uploadImage should win")
	}
	if ModelSupportsImages("unknown", "gpt-4o", "", nil) {
		t.Fatalf("provider outside the whitelist should be false")
	}
	if !ModelSupportsImages("openai", "gpt-4o", "", nil) {
		t.Fatalf("gpt-4o supports images")
	}
	if !ModelSupportsImages("openai", "fancy-vision-model", "", nil) {
		t.Fatalf("vision keyword supports images")
	}
	if !ModelSupportsImages("openai", "gemma3:4b", "", nil) || !ModelSupportsImages("openai", "gemma4:31b", "", nil) {
		t.Fatalf("gemma3/gemma4 support vision")
	}
	if ModelSupportsImages("openai", "gemma3n", "", nil) {
		t.Fatalf("gemma3n does not support vision")
	}
	if !ModelSupportsImages("openai", "foo/paligemma-custom-100", "", nil) || !ModelSupportsImages("openai", "qwen2.5vl", "", nil) {
		t.Fatalf("paligemma / qwen vl support vision")
	}
}

func TestLLMCanGenerateInParallel(t *testing.T) {
	if !LLMCanGenerateInParallel("openai", "gpt-4o") {
		t.Fatalf("openai gpt models can generate in parallel")
	}
	if LLMCanGenerateInParallel("openai", "o1") {
		t.Fatalf("openai non-gpt models are not parallel")
	}
	if !LLMCanGenerateInParallel("anthropic", "claude") || LLMCanGenerateInParallel("ollama", "llama3") {
		t.Fatalf("parallel provider list mismatch")
	}
}
