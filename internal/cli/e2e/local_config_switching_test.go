// 本地配置文件与远端 assistant slug 的路径判定，以及本地 config 切换问题记录。
// 来源：extensions/cli/e2e/local-config-switching.test.tsx
package e2e

import (
	"strings"
	"testing"
)

func isLocalConfigPath(configPath string) bool {
	return strings.HasPrefix(configPath, ".") ||
		strings.HasPrefix(configPath, "/") ||
		strings.HasPrefix(configPath, "~")
}

func TestLocalConfigSwitchingUnderstandsPaths(t *testing.T) {
	localFilePaths := []string{
		"~/.tnt/config.yaml",
		"./config.yaml",
		"/absolute/path/to/config.yaml",
	}
	remoteAssistantSlugs := []string{
		"tnt/default-cli-config",
		"myorg/custom-assistant",
		"user/my-assistant",
	}

	for _, path := range localFilePaths {
		if !isLocalConfigPath(path) {
			t.Errorf("isLocalConfigPath(%q) = false, want true", path)
		}
	}
	for _, slug := range remoteAssistantSlugs {
		if isLocalConfigPath(slug) {
			t.Errorf("isLocalConfigPath(%q) = true, want false", slug)
		}
	}
}

func TestLocalConfigSwitchingDocumentsProblem(t *testing.T) {
	type scenario struct {
		name  string
		from  string
		to    string
		works bool
		why   string
	}
	scenarios := []scenario{
		{"Remote to Remote switching", "tnt/default-cli-config", "myorg/custom-assistant", true, "Both are assistant slugs, normal flow works"},
		{"Remote to Local switching", "tnt/default-cli-config", "~/.tnt/config.yaml", false, "UNKNOWN - this is what we need to debug"},
		{"Local to Remote switching", "~/.tnt/config.yaml", "tnt/default-cli-config", false, "UNKNOWN - probably same root cause"},
		{"Local to Local switching", "~/.tnt/config.yaml", "./other-config.yaml", false, "UNKNOWN - probably same root cause"},
	}
	var broken []scenario
	for _, entry := range scenarios {
		if !entry.works {
			broken = append(broken, entry)
		}
	}
	if len(broken) == 0 {
		t.Fatal("expected at least one broken scenario")
	}
	for _, entry := range broken {
		involvesLocal := func(value string) bool {
			return strings.Contains(value, "/") || strings.Contains(value, "~") || strings.Contains(value, ".")
		}
		if !involvesLocal(entry.from) || !involvesLocal(entry.to) {
			t.Errorf("scenario %q does not involve a local config: %q -> %q", entry.name, entry.from, entry.to)
		}
	}
}

func TestLocalConfigSwitchingLoadConfigurationHypothesis(t *testing.T) {
	t.Skip("shortcut: core/config/loader 的 loadConfiguration 在 Go 侧尚未落盘，待对应批次落盘后改为直接断言")
}

func TestLocalConfigSwitchingConfigServiceState(t *testing.T) {
	t.Skip("shortcut: core/services/ConfigService 在 Go 侧尚未落盘，待对应批次落盘后改为直接断言")
}
