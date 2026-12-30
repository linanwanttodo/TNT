package wire

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli/commands"
	"github.com/linanwanttodo/TNT/internal/core/plugins"
)

func setupPluginEnv(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("TNT_PLUGINS_DIR", filepath.Join(root, "plugins"))
	t.Setenv("TNT_GLOBAL_DIR", filepath.Join(root, "global"))
	t.Setenv("TNT_CLAUDE_PLUGINS_DIR", filepath.Join(root, "claude-plugins"))
	plugins.InvalidatePluginCache()
	t.Cleanup(plugins.InvalidatePluginCache)
	return root
}

func writeLocalMarketplace(t *testing.T, dir, version string) {
	t.Helper()
	manifestDir := filepath.Join(dir, ".claude-plugin")
	pluginDir := filepath.Join(dir, "plugins", "formatter")
	if err := os.MkdirAll(manifestDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest, _ := json.Marshal(map[string]any{
		"name":    "local-market",
		"owner":   map[string]any{"name": "Ops"},
		"plugins": []map[string]any{{"name": "formatter", "source": "./plugins/formatter", "version": version}},
	})
	if err := os.WriteFile(filepath.Join(manifestDir, "marketplace.json"), manifest, 0o644); err != nil {
		t.Fatal(err)
	}
	plugin, _ := json.Marshal(map[string]any{"name": "formatter", "version": version})
	if err := os.WriteFile(filepath.Join(pluginDir, "plugin.json"), plugin, 0o644); err != nil {
		t.Fatal(err)
	}
}

func runPlugin(t *testing.T, args ...string) (int, string) {
	t.Helper()
	var lines []string
	code := commands.PluginCommand(args, commands.PluginCommandIO{Print: func(text string) { lines = append(lines, text) }})
	return code, strings.Join(lines, "\n")
}

func TestPluginCommandHookUsesSharedExecutor(t *testing.T) {
	setupPluginEnv(t)

	code, out := runPlugin(t, "list")
	if code != 0 || !strings.Contains(out, "No plugins installed") {
		t.Fatalf("code = %d, output = %q", code, out)
	}
}

func TestPluginCLIInstallLifecycle(t *testing.T) {
	setupPluginEnv(t)
	marketDir := filepath.Join(t.TempDir(), "market")
	writeLocalMarketplace(t, marketDir, "0.1.0")

	if code, out := runPlugin(t, "marketplace", "add", "local", "directory:"+marketDir); code != 0 || !strings.Contains(out, "Added marketplace local") {
		t.Fatalf("add marketplace: code = %d, output = %q", code, out)
	}
	if code, out := runPlugin(t, "install", "formatter"); code == 0 {
		t.Fatalf("install without --yes should not exit 0: %q", out)
	}
	if code, out := runPlugin(t, "install", "formatter", "--yes"); code != 0 || !strings.Contains(out, "Installed formatter@local") {
		t.Fatalf("install: code = %d, output = %q", code, out)
	}
	if code, out := runPlugin(t, "disable", "formatter"); code != 0 || !strings.Contains(out, "Disabled formatter@local") {
		t.Fatalf("disable: code = %d, output = %q", code, out)
	}
	if code, out := runPlugin(t, "enable", "formatter"); code != 0 || !strings.Contains(out, "Enabled formatter@local") {
		t.Fatalf("enable: code = %d, output = %q", code, out)
	}

	writeLocalMarketplace(t, marketDir, "0.2.0")
	if code, out := runPlugin(t, "update", "formatter"); code != 0 || !strings.Contains(out, "Updated formatter@local to 0.2.0") {
		t.Fatalf("update: code = %d, output = %q", code, out)
	}
	if code, out := runPlugin(t, "uninstall", "formatter"); code != 0 || !strings.Contains(out, "Removed formatter@local") {
		t.Fatalf("uninstall: code = %d, output = %q", code, out)
	}
}
