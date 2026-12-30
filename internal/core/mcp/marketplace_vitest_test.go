// MCP 市场写入、环境变量保留、安全公告与 registry 解析的单元测试
// （翻译自 core/mcp/marketplace.vitest.ts）。
package mcp

import (
	"encoding/json"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func findMarketServer(t *testing.T, name string) MarketplaceServer {
	t.Helper()
	for _, server := range MCPMarketplace {
		if server.Name == name {
			return server
		}
	}
	t.Fatalf("marketplace server %q not found", name)
	return MarketplaceServer{}
}

func readMarketConfig(t *testing.T) map[string]any {
	t.Helper()
	data, err := os.ReadFile(MarketplaceConfigPath(""))
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatal(err)
	}
	return parsed
}

func TestMarketplaceWritesClaudeCompatibleShape(t *testing.T) {
	home := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", home)
	installMarketplaceForTest(t, findMarketServer(t, "memory"), home, nil)

	config := readMarketConfig(t)
	servers := config["mcpServers"].(map[string]any)
	entry := servers["memory"].(map[string]any)
	if entry["command"] != "npx" {
		t.Errorf("command = %v", entry["command"])
	}
	wantArgs := []any{"-y", "@modelcontextprotocol/server-memory"}
	if !reflect.DeepEqual(entry["args"], wantArgs) {
		t.Errorf("args = %v", entry["args"])
	}
}

func installMarketplaceForTest(t *testing.T, server MarketplaceServer, home string, remote *RemoteServerConfig) string {
	t.Helper()
	path, err := InstallMarketplaceServer(server, home, remote)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func TestMarketplaceResolvesWorkspaceAndEnvPlaceholders(t *testing.T) {
	home := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", home)
	fsServer := findMarketServer(t, "filesystem")
	if !reflect.DeepEqual(fsServer.Args, []string{"-y", "@modelcontextprotocol/server-filesystem@2.5.0", "<cwd>"}) {
		t.Errorf("filesystem args = %v", fsServer.Args)
	}
	installMarketplaceForTest(t, fsServer, home, nil)
	cwd, _ := os.Getwd()
	config := readMarketConfig(t)
	entry := config["mcpServers"].(map[string]any)["filesystem"].(map[string]any)
	want := []any{"-y", "@modelcontextprotocol/server-filesystem@2.5.0", cwd}
	if !reflect.DeepEqual(entry["args"], want) {
		t.Errorf("args = %v, want %v", entry["args"], want)
	}

	github := findMarketServer(t, "github")
	installMarketplaceForTest(t, github, home, nil)
	config = readMarketConfig(t)
	env := config["mcpServers"].(map[string]any)["github"].(map[string]any)["env"].(map[string]any)
	if !reflect.DeepEqual(env, map[string]any{"GITHUB_PERSONAL_ACCESS_TOKEN": ""}) {
		t.Errorf("env = %v", env)
	}
}

func TestMarketplaceKeepsOtherServersAndKeys(t *testing.T) {
	home := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", home)
	original := `{"mcpServers":{"mine":{"command":"my-server"}},"other":{"keep":true}}`
	if err := os.WriteFile(MarketplaceConfigPath(""), []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	installMarketplaceForTest(t, findMarketServer(t, "memory"), home, nil)

	config := readMarketConfig(t)
	if !reflect.DeepEqual(config["other"], map[string]any{"keep": true}) {
		t.Errorf("other = %v", config["other"])
	}
	names := make([]string, 0)
	for name := range config["mcpServers"].(map[string]any) {
		names = append(names, name)
	}
	sort.Strings(names)
	if !reflect.DeepEqual(names, []string{"memory", "mine"}) {
		t.Errorf("names = %v", names)
	}
	installed := InstalledMarketplaceNames("")
	if len(installed) != 2 {
		t.Errorf("installed = %v", installed)
	}
	if _, ok := installed["memory"]; !ok {
		t.Error("missing memory")
	}
	if _, ok := installed["mine"]; !ok {
		t.Error("missing mine")
	}
}

func TestMarketplaceRefusesMalformedFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", home)
	original := `{ "mcpServers": { "mine": { "command": "x" } }, oops`
	if err := os.WriteFile(MarketplaceConfigPath(""), []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := InstallMarketplaceServer(findMarketServer(t, "memory"), home, nil)
	if err == nil || !strings.Contains(err.Error(), "Refusing to overwrite malformed") {
		t.Errorf("err = %v", err)
	}
	data, _ := os.ReadFile(MarketplaceConfigPath(""))
	if string(data) != original {
		t.Errorf("file changed: %s", data)
	}
}

func TestMarketplaceRefusesNonObjectServers(t *testing.T) {
	home := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", home)
	original := `{"mcpServers":["mine"]}`
	if err := os.WriteFile(MarketplaceConfigPath(""), []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := InstallMarketplaceServer(findMarketServer(t, "memory"), home, nil)
	if err == nil || !strings.Contains(err.Error(), `"mcpServers" is not an object`) {
		t.Errorf("err = %v", err)
	}
	data, _ := os.ReadFile(MarketplaceConfigPath(""))
	if string(data) != original {
		t.Errorf("file changed: %s", data)
	}
}

func TestMarketplaceReinstallPreservesEnv(t *testing.T) {
	home := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", home)
	github := findMarketServer(t, "github")
	installMarketplaceForTest(t, github, home, nil)
	config := readMarketConfig(t)
	env := config["mcpServers"].(map[string]any)["github"].(map[string]any)["env"].(map[string]any)
	env["GITHUB_PERSONAL_ACCESS_TOKEN"] = "secret"
	env["EXTRA"] = "keep-me"
	encoded, _ := json.Marshal(config)
	if err := os.WriteFile(MarketplaceConfigPath(""), encoded, 0o644); err != nil {
		t.Fatal(err)
	}
	installMarketplaceForTest(t, github, home, nil)
	config = readMarketConfig(t)
	env = config["mcpServers"].(map[string]any)["github"].(map[string]any)["env"].(map[string]any)
	want := map[string]any{"GITHUB_PERSONAL_ACCESS_TOKEN": "secret", "EXTRA": "keep-me"}
	if !reflect.DeepEqual(env, want) {
		t.Errorf("env = %v", env)
	}

	if _, err := InstallResolvedServer(ResolvedMarketplaceServer{
		Name:        "github",
		Title:       "GitHub",
		Description: "",
		Command:     "npx",
		Args:        []string{"-y", "@modelcontextprotocol/server-github@1.0.0"},
	}, home); err != nil {
		t.Fatal(err)
	}
	config = readMarketConfig(t)
	env = config["mcpServers"].(map[string]any)["github"].(map[string]any)["env"].(map[string]any)
	if env["GITHUB_PERSONAL_ACCESS_TOKEN"] != "secret" {
		t.Errorf("token lost: %v", env)
	}
}

func TestMarketplaceSecurityWarning(t *testing.T) {
	args := func(value string) map[string]any {
		return map[string]any{"command": "npx", "args": []string{"-y", value}}
	}
	for _, bad := range []string{
		"@modelcontextprotocol/server-filesystem",
		"@modelcontextprotocol/server-filesystem@2.4.3",
		"@modelcontextprotocol/server-filesystem@2026.8.31",
		"@modelcontextprotocol/server-filesystem@2.5.0-beta.1",
	} {
		if warning := McpServerSecurityWarning(args(bad)); !strings.Contains(warning, "Security update required") {
			t.Errorf("%s: warning = %q", bad, warning)
		}
	}
	for _, good := range []string{
		"@modelcontextprotocol/server-filesystem@2.5.0",
		"@modelcontextprotocol/server-filesystem@2.6.0",
		"@modelcontextprotocol/server-memory",
	} {
		if warning := McpServerSecurityWarning(args(good)); warning != "" {
			t.Errorf("%s: unexpected warning %q", good, warning)
		}
	}
}

func TestMarketplaceRegistryResolution(t *testing.T) {
	resolved, err := ResolveRegistryServer(RegistryServerEntry{
		Name: "io.github.acme/server",
		Packages: []RegistryPackage{{
			RegistryType: "npm",
			Identifier:   "@acme/server",
			Version:      "1.2.3",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(resolved.Args, []string{"-y", "@acme/server@1.2.3"}) {
		t.Errorf("args = %v", resolved.Args)
	}

	cases := []struct {
		entry RegistryServerEntry
		want  string
	}{
		{RegistryServerEntry{Name: "evil", Packages: []RegistryPackage{{RegistryType: "npm", Identifier: "--registry=evil"}}}, "invalid npm identifier"},
		{RegistryServerEntry{Name: "evil", Packages: []RegistryPackage{{RegistryType: "npm", Identifier: "pkg --ignore-scripts"}}}, "invalid npm identifier"},
		{RegistryServerEntry{Name: "-rf"}, "invalid server name"},
		{RegistryServerEntry{Name: "../escape"}, "invalid server name"},
		{RegistryServerEntry{Name: "has space"}, "invalid server name"},
	}
	for _, tc := range cases {
		_, err := ResolveRegistryServer(tc.entry)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("entry %+v: err = %v, want %q", tc.entry, err, tc.want)
		}
	}
}
