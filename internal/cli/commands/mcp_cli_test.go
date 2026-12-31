package commands

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func runMcpCLITest(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := RunMcpCommand(args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestMcpCLIAddListEnableDisableRemove(t *testing.T) {
	home := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", home)
	t.Chdir(t.TempDir())

	code, _, stderr := runMcpCLITest(t, "add", "browser", "--concurrency", "serial", "--env", "TOKEN=abc", "--", "npx", "-y", "browser-mcp")
	if code != 0 {
		t.Fatalf("add exit %d: %s", code, stderr)
	}
	code, _, stderr = runMcpCLITest(t, "add", "github", "--url", "https://example.com/mcp", "--type", "streamable-http")
	if code != 0 {
		t.Fatalf("add url exit %d: %s", code, stderr)
	}
	code, _, _ = runMcpCLITest(t, "add", "browser", "echo")
	if code != 1 {
		t.Fatalf("duplicate add exit = %d, want 1", code)
	}

	data, err := os.ReadFile(home + "/mcp.json")
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(data, &document); err != nil {
		t.Fatal(err)
	}
	browser := document["mcpServers"].(map[string]any)["browser"].(map[string]any)
	if browser["command"] != "npx" || browser["concurrency"] != "serial" {
		t.Fatalf("browser entry = %+v", browser)
	}
	if env := browser["env"].(map[string]any); env["TOKEN"] != "abc" {
		t.Fatalf("env = %+v", env)
	}

	code, stdout, stderr := runMcpCLITest(t, "list", "--json")
	if code != 0 {
		t.Fatalf("list exit %d: %s", code, stderr)
	}
	var listed []struct {
		Name        string `json:"name"`
		Enabled     bool   `json:"enabled"`
		Transport   string `json:"transport"`
		Concurrency string `json:"concurrency"`
	}
	if err := json.Unmarshal([]byte(stdout), &listed); err != nil {
		t.Fatalf("list json: %v\n%s", err, stdout)
	}
	if len(listed) != 2 {
		t.Fatalf("listed = %+v", listed)
	}
	if listed[0].Name != "browser" || listed[0].Concurrency != "serial" || listed[0].Transport != "stdio" || !listed[0].Enabled {
		t.Fatalf("browser listed = %+v", listed[0])
	}
	if listed[1].Name != "github" || listed[1].Transport != "streamable-http" || listed[1].Concurrency != "parallel" {
		t.Fatalf("github listed = %+v", listed[1])
	}

	code, _, stderr = runMcpCLITest(t, "disable", "github")
	if code != 0 {
		t.Fatalf("disable exit %d: %s", code, stderr)
	}
	code, stdout, _ = runMcpCLITest(t, "status", "--json")
	if code != 0 {
		t.Fatalf("status exit %d", code)
	}
	var status struct {
		Total    int `json:"total"`
		Enabled  int `json:"enabled"`
		Disabled int `json:"disabled"`
	}
	if err := json.Unmarshal([]byte(stdout), &status); err != nil {
		t.Fatalf("status json: %v\n%s", err, stdout)
	}
	if status.Total != 2 || status.Enabled != 1 || status.Disabled != 1 {
		t.Fatalf("status = %+v", status)
	}

	code, stdout, _ = runMcpCLITest(t, "get", "github", "--json")
	if code != 0 || !strings.Contains(stdout, `"enabled": false`) {
		t.Fatalf("get exit %d: %s", code, stdout)
	}
	code, _, stderr = runMcpCLITest(t, "enable", "github")
	if code != 0 {
		t.Fatalf("enable exit %d: %s", code, stderr)
	}
	code, _, stderr = runMcpCLITest(t, "remove", "github")
	if code != 0 {
		t.Fatalf("remove exit %d: %s", code, stderr)
	}
	code, _, _ = runMcpCLITest(t, "remove", "github")
	if code != 1 {
		t.Fatalf("second remove exit = %d, want 1", code)
	}
	code, _, _ = runMcpCLITest(t, "add", "bad", "echo", "--concurrency", "sometimes")
	if code != 2 {
		t.Fatalf("invalid concurrency exit = %d, want 2", code)
	}
}
