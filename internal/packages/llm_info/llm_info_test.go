// 本文件：llm_info 的模型查找、能力解析与默认值测试。
// 来源：packages/llm-info/src/index.ts（配套 core/llm/contextWindow.vitest.ts 的语义）
package llm_info

import "testing"

func TestFindLlmInfo(t *testing.T) {
	cases := []struct {
		name       string
		model      string
		prefer     string
		wantFound  bool
		wantProv   string
		wantCtx    int
		wantMaxOut int
	}{
		{"精确模型名", "gpt-4o", "", true, "openai", 128000, 0},
		{"正则匹配 Claude 4.5", "claude-sonnet-4-5", "", true, "anthropic", 200000, 64000},
		{"优先提供商命中", "claude-sonnet-4-5", "anthropic", true, "anthropic", 200000, 64000},
		{"优先提供商未命中回退全局（CometAPI 在 DeepSeek 前，TS 同样先命中）", "deepseek-chat", "openai", true, "cometapi", 128000, 4096},
		{"正则大小写不敏感", "MiniMax-M2.7", "", true, "minimax", 204800, 192000},
		{"未知模型返回 nil", "no-such-model-xyz", "", false, "", 0, 0},
		{"本地 Ollama 模型", "starcoder2:3b", "", true, "ollama", 8192, 0},
	}
	for _, tc := range cases {
		var info *LlmInfoWithProvider
		if tc.prefer != "" {
			info = FindLlmInfo(tc.model, tc.prefer)
		} else {
			info = FindLlmInfo(tc.model)
		}
		if (info != nil) != tc.wantFound {
			t.Fatalf("%s: 找到=%v 期望=%v", tc.name, info != nil, tc.wantFound)
		}
		if !tc.wantFound {
			continue
		}
		if info.Provider != tc.wantProv {
			t.Errorf("%s: provider=%q 期望 %q", tc.name, info.Provider, tc.wantProv)
		}
		if info.ContextLength != tc.wantCtx {
			t.Errorf("%s: contextLength=%d 期望 %d", tc.name, info.ContextLength, tc.wantCtx)
		}
		if info.MaxCompletionTokens != tc.wantMaxOut {
			t.Errorf("%s: maxCompletionTokens=%d 期望 %d", tc.name, info.MaxCompletionTokens, tc.wantMaxOut)
		}
	}
}

func TestAllModelProvidersOrderAndLlms(t *testing.T) {
	ids := make([]string, len(AllModelProviders))
	for i, p := range AllModelProviders {
		ids[i] = p.ID
	}
	want := []string{"openai", "gemini", "anthropic", "mistral", "voyage", "azure", "ollama", "vllm",
		"bedrock", "cohere", "cometapi", "inception", "minimax", "deepseek", "moonshot", "xAI", "zAI"}
	if len(ids) != len(want) {
		t.Fatalf("提供商数量=%d 期望 %d", len(ids), len(want))
	}
	for i := range want {
		if ids[i] != want[i] {
			t.Fatalf("第 %d 个提供商=%q 期望 %q", i, ids[i], want[i])
		}
	}
	total := 0
	for _, p := range AllModelProviders {
		total += len(p.Models)
	}
	if len(AllLlms) != total {
		t.Fatalf("AllLlms 数量=%d 期望 %d", len(AllLlms), total)
	}
	for _, llm := range AllLlms {
		if llm.Provider == "" {
			t.Fatalf("模型 %q 缺少 provider", llm.Model)
		}
	}
	chat := GetAllRecommendedFor(UseCaseChat)
	if len(chat) == 0 {
		t.Fatal("应存在推荐 chat 的模型")
	}
	for _, llm := range chat {
		found := false
		for _, rec := range llm.RecommendedFor {
			if rec == UseCaseChat {
				found = true
			}
		}
		if !found {
			t.Fatalf("GetAllRecommendedFor 返回了非 chat 模型 %q", llm.Model)
		}
	}
}

func TestLlmsHelper(t *testing.T) {
	infos := Llms("custom", []LlmInfo{{Model: "m1", ContextLength: 100}})
	if len(infos) != 1 || infos[0].Provider != "custom" || infos[0].ContextLength != 100 {
		t.Fatalf("Llms 结果不符：%#v", infos)
	}
}

func TestDefaultMaxOutputTokens(t *testing.T) {
	cases := []struct {
		contextLength int
		want          int
	}{
		{0, DEFAULT_MAX_OUTPUT_TOKENS},
		{-100, DEFAULT_MAX_OUTPUT_TOKENS},
		{1024, 1024},
		{1000, 1024},
		{8000, 4000},
		{1_000_000, DEFAULT_MAX_OUTPUT_TOKENS},
	}
	for _, tc := range cases {
		if got := DefaultMaxOutputTokens(tc.contextLength); got != tc.want {
			t.Errorf("DefaultMaxOutputTokens(%d)=%d 期望 %d", tc.contextLength, got, tc.want)
		}
	}
}

func TestResolveModelCapabilities(t *testing.T) {
	// 目录声明
	got := ResolveModelCapabilities(ModelCapabilityInput{Provider: "anthropic", Model: "claude-sonnet-4-5"})
	if got.ContextLength != 200000 || got.MaxOutputTokens != 64000 || !got.ContextLengthKnown || !got.MaxOutputTokensKnown {
		t.Fatalf("目录模型能力不符：%#v", got)
	}
	// 用户配置优先
	got = ResolveModelCapabilities(ModelCapabilityInput{
		Provider: "anthropic", Model: "claude-sonnet-4-5", ContextLength: 64000, MaxTokens: 4000,
	})
	if got.ContextLength != 64000 || got.MaxOutputTokens != 4000 || !got.ContextLengthKnown || !got.MaxOutputTokensKnown {
		t.Fatalf("用户配置未优先：%#v", got)
	}
	// 未知模型走共享默认
	got = ResolveModelCapabilities(ModelCapabilityInput{Model: "unknown-model", DefaultContextLength: 32000})
	if got.ContextLength != 32000 || got.MaxOutputTokens != 16000 || got.ContextLengthKnown || got.MaxOutputTokensKnown {
		t.Fatalf("未知模型默认不符：%#v", got)
	}
	got = ResolveModelCapabilities(ModelCapabilityInput{Model: "unknown-model"})
	if got.ContextLength != DEFAULT_CONTEXT_LENGTH || got.MaxOutputTokens != 100000 {
		t.Fatalf("共享默认不符：%#v", got)
	}
	// ollama 无配置走 8192
	got = ResolveModelCapabilities(ModelCapabilityInput{Provider: "ollama", Model: "unknown-local"})
	if got.ContextLength != DEFAULT_OLLAMA_CONTEXT_LENGTH || got.MaxOutputTokens != 4096 {
		t.Fatalf("Ollama 默认不符：%#v", got)
	}
	got = ResolveModelCapabilities(ModelCapabilityInput{Provider: "ollama", Model: "unknown-local", OllamaContextLength: 16384})
	if got.ContextLength != 16384 || got.MaxOutputTokens != 8192 {
		t.Fatalf("Ollama 显式配置不符：%#v", got)
	}
	// gpt-4o 无目录输出上限 → 窗口一半
	got = ResolveModelCapabilities(ModelCapabilityInput{Model: "gpt-4o"})
	if got.ContextLength != 128000 || got.MaxOutputTokens != 64000 || !got.ContextLengthKnown || got.MaxOutputTokensKnown {
		t.Fatalf("gpt-4o 能力不符：%#v", got)
	}
}
