// 交互入口的 onboarding 路径传递：未指定 --config 时必须保持 nil，
// 否则首次运行的模型配置向导永远不会触发。
package commands

import "testing"

func TestOnboardingConfigPath(t *testing.T) {
	if got := onboardingConfigPath(""); got != nil {
		t.Fatalf("empty --config must map to nil, got pointer to %q", *got)
	}
	got := onboardingConfigPath("custom.yaml")
	if got == nil || *got != "custom.yaml" {
		t.Fatalf("explicit --config must be forwarded, got %v", got)
	}
}
