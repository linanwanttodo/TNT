// hub 加载已移除的集成测试：--mcp 的 hub 加载调用必须被拒绝。
//
// 来源：extensions/cli/src/config/hubLoader.integration.test.ts
package config

import (
	"strings"
	"testing"

	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
)

func TestMcpFlagHubLoadingRejected(t *testing.T) {
	for _, slug := range []string{"invalid-slug", "valid/slug"} {
		if _, err := coreconfig.LoadMcpFromHub(slug); err == nil ||
			!strings.Contains(err.Error(), "Hub package loading has been removed.") {
			t.Fatalf("slug %q: unexpected error: %v", slug, err)
		}
	}
}
