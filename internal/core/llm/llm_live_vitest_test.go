// 文件用途：LLM live 测试占位（需要真实 API key 与网络；未设置环境变量时整组跳过）。
// 来源：core/llm/llm.live.vitest.ts
package llm_test

import (
	"os"
	"testing"
)

// TestLiveLLM 与 TS 的 llm.live.vitest.ts 对应：只有设置 TNT_TEST_API_KEY 时才真实调用 provider；
// 默认（CI / 本地无密钥）跳过，保证测试不依赖网络。
func TestLiveLLM(t *testing.T) {
	if os.Getenv("TNT_TEST_API_KEY") == "" {
		t.Skip("Skipping API key tests")
	}
	t.Skip("live provider matrix requires network access and is not run in the Go test suite")
}
