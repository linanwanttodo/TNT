// 薄壳机读命令族（session/models/debug/auth）的 --json 输出测试。
package commands

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/auth"
	"github.com/linanwanttodo/TNT/internal/core/session"
)

func isolateLightweightCLI(t *testing.T) (string, string) {
	t.Helper()
	globalDir := t.TempDir()
	home := t.TempDir()
	project := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", globalDir)
	t.Setenv("HOME", home)
	t.Chdir(project)
	session.SessionStoreSingleton.ReleaseAll()
	t.Cleanup(func() { session.SessionStoreSingleton.ReleaseAll() })
	return globalDir, project
}

func runLightweightCLI(t *testing.T, fn func([]string, io.Writer, io.Writer) int, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := fn(args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestModelsCLIJSON(t *testing.T) {
	globalDir, _ := isolateLightweightCLI(t)
	settings := map[string]any{
		"model": "gpt-test",
		"models": []any{
			map[string]any{
				"name":          "gpt-test",
				"provider":      "openai",
				"model":         "gpt-4o",
				"apiKey":        "sk-secret-value-123456",
				"roles":         []any{"chat", "edit"},
				"contextLength": 128000,
			},
		},
	}
	raw, _ := json.Marshal(settings)
	if err := os.WriteFile(filepath.Join(globalDir, "settings.json"), raw, 0o600); err != nil {
		t.Fatalf("write settings: %v", err)
	}
	code, out, errOut := runLightweightCLI(t, RunModelsCLI, "--json")
	if code != 0 {
		t.Fatalf("code=%d stderr=%s", code, errOut)
	}
	if strings.Contains(out, "sk-secret-value-123456") {
		t.Fatalf("api key leaked: %s", out)
	}
	var doc cliModelsDocument
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("parse models JSON: %v\n%s", err, out)
	}
	if doc.Selected != "gpt-test" || len(doc.Models) != 1 {
		t.Fatalf("unexpected models doc: %+v", doc)
	}
	model := doc.Models[0]
	if model.Name != "gpt-test" || model.Provider != "openai" || model.Model != "gpt-4o" || !model.APIKeySet {
		t.Fatalf("unexpected model entry: %+v", model)
	}
	if len(model.Roles) != 2 || model.Roles[0] != "chat" {
		t.Fatalf("roles = %v", model.Roles)
	}
}

func TestDebugCLIJSON(t *testing.T) {
	globalDir, project := isolateLightweightCLI(t)
	agentDir := filepath.Join(project, ".tnt", "agents")
	if err := os.MkdirAll(agentDir, 0o755); err != nil {
		t.Fatalf("mkdir agents: %v", err)
	}
	agentBody := "---\nname: reviewer\ndescription: reviews diffs\nmodel: gpt-test\n---\nYou review code.\n"
	if err := os.WriteFile(filepath.Join(agentDir, "reviewer.md"), []byte(agentBody), 0o600); err != nil {
		t.Fatalf("write agent: %v", err)
	}

	code, out, errOut := runLightweightCLI(t, RunDebugCLI, "paths", "--json")
	if code != 0 {
		t.Fatalf("paths code=%d stderr=%s", code, errOut)
	}
	var pathsDoc struct {
		Paths []debugPathEntry `json:"paths"`
	}
	if err := json.Unmarshal([]byte(out), &pathsDoc); err != nil {
		t.Fatalf("parse paths JSON: %v\n%s", err, out)
	}
	foundHome := false
	for _, entry := range pathsDoc.Paths {
		if entry.Name == "home" {
			foundHome = true
			if entry.Path != globalDir || !entry.Exists {
				t.Fatalf("home entry = %+v, want %s", entry, globalDir)
			}
		}
	}
	if !foundHome {
		t.Fatalf("home path missing: %s", out)
	}

	code, out, errOut = runLightweightCLI(t, RunDebugCLI, "config", "--json")
	if code != 0 {
		t.Fatalf("config code=%d stderr=%s", code, errOut)
	}
	var configDoc struct {
		Layers []debugConfigLayer `json:"layers"`
	}
	if err := json.Unmarshal([]byte(out), &configDoc); err != nil {
		t.Fatalf("parse config JSON: %v\n%s", err, out)
	}
	if len(configDoc.Layers) == 0 {
		t.Fatalf("no settings layers: %s", out)
	}
	foundUserLayer := false
	for _, layer := range configDoc.Layers {
		if layer.Kind == "user" && layer.Path == filepath.Join(globalDir, "settings.json") {
			foundUserLayer = true
		}
	}
	if !foundUserLayer {
		t.Fatalf("user settings layer missing: %s", out)
	}

	code, out, errOut = runLightweightCLI(t, RunDebugCLI, "agents", "--json")
	if code != 0 {
		t.Fatalf("agents code=%d stderr=%s", code, errOut)
	}
	var agentsDoc struct {
		Agents []debugAgentEntry `json:"agents"`
	}
	if err := json.Unmarshal([]byte(out), &agentsDoc); err != nil {
		t.Fatalf("parse agents JSON: %v\n%s", err, out)
	}
	if len(agentsDoc.Agents) != 1 || agentsDoc.Agents[0].Name != "reviewer" || agentsDoc.Agents[0].Scope != "workspace" {
		t.Fatalf("unexpected agents: %+v", agentsDoc.Agents)
	}
	if agentsDoc.Agents[0].Model == nil || *agentsDoc.Agents[0].Model != "gpt-test" {
		t.Fatalf("agent model = %v", agentsDoc.Agents[0].Model)
	}
}

func TestAuthCLIListJSON(t *testing.T) {
	isolateLightweightCLI(t)
	code, out, errOut := runLightweightCLI(t, RunAuthCLI, "list", "--json")
	if code != 0 {
		t.Fatalf("code=%d stderr=%s", code, errOut)
	}
	var doc authListDocument
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("parse auth JSON: %v\n%s", err, out)
	}
	if doc.LoggedIn || doc.Account != nil {
		t.Fatalf("expected logged out: %+v", doc)
	}
	if err := auth.SaveOpenCodeLogin(auth.OpenCodeLoginSession{
		AccessToken:  "access-token-secret",
		RefreshToken: "refresh-token-secret",
		Email:        "dev@example.com",
		Server:       auth.OpenCodeConsoleServer,
	}, ""); err != nil {
		t.Fatalf("save login: %v", err)
	}
	code, out, errOut = runLightweightCLI(t, RunAuthCLI, "list", "--json")
	if code != 0 {
		t.Fatalf("code=%d stderr=%s", code, errOut)
	}
	if strings.Contains(out, "access-token-secret") || strings.Contains(out, "refresh-token-secret") {
		t.Fatalf("token leaked: %s", out)
	}
	doc = authListDocument{}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("parse auth JSON: %v\n%s", err, out)
	}
	if !doc.LoggedIn || doc.Account == nil || doc.Account.Email != "dev@example.com" {
		t.Fatalf("unexpected auth doc: %+v", doc)
	}
}
