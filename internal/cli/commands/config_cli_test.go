package commands

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func isolateConfigCLI(t *testing.T) string {
	t.Helper()
	globalDir := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", globalDir)
	t.Setenv("HOME", t.TempDir())
	project := t.TempDir()
	t.Chdir(project)
	return globalDir
}

func runConfigCLIForTest(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := RunConfigCLI(args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestConfigCLISetGetListUnset(t *testing.T) {
	globalDir := isolateConfigCLI(t)

	code, out, errOut := runConfigCLIForTest(t, "set", "ui.fontSize", "16", "--json")
	if code != 0 {
		t.Fatalf("set code=%d stderr=%s", code, errOut)
	}
	var setResult struct {
		Key   string  `json:"key"`
		Value float64 `json:"value"`
		Layer string  `json:"layer"`
	}
	if err := json.Unmarshal([]byte(out), &setResult); err != nil {
		t.Fatalf("invalid set JSON: %v\n%s", err, out)
	}
	if setResult.Key != "ui.fontSize" || setResult.Value != 16 || setResult.Layer != "user" {
		t.Fatalf("unexpected set result: %+v", setResult)
	}
	raw, err := os.ReadFile(filepath.Join(globalDir, "settings.json"))
	if err != nil {
		t.Fatalf("settings file missing: %v", err)
	}
	if !strings.Contains(string(raw), `"fontSize": 16`) {
		t.Fatalf("settings file content: %s", raw)
	}

	code, out, errOut = runConfigCLIForTest(t, "get", "ui.fontSize", "--json")
	if code != 0 {
		t.Fatalf("get code=%d stderr=%s", code, errOut)
	}
	var getResult struct {
		Key    string  `json:"key"`
		Value  float64 `json:"value"`
		Source string  `json:"source"`
	}
	if err := json.Unmarshal([]byte(out), &getResult); err != nil {
		t.Fatalf("invalid get JSON: %v\n%s", err, out)
	}
	if getResult.Value != 16 || getResult.Source != "user" {
		t.Fatalf("unexpected get result: %+v", getResult)
	}

	code, out, _ = runConfigCLIForTest(t, "list", "--json")
	if code != 0 {
		t.Fatalf("list code=%d", code)
	}
	var listResult struct {
		Items []struct {
			Key    string `json:"key"`
			Value  any    `json:"value"`
			Source string `json:"source"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(out), &listResult); err != nil {
		t.Fatalf("invalid list JSON: %v\n%s", err, out)
	}
	found := false
	for _, item := range listResult.Items {
		if item.Key == "ui.fontSize" {
			found = true
			if item.Value != float64(16) || item.Source != "user" {
				t.Fatalf("unexpected list item: %+v", item)
			}
		}
	}
	if !found {
		t.Fatal("ui.fontSize missing from list")
	}

	code, out, errOut = runConfigCLIForTest(t, "unset", "ui.fontSize", "--json")
	if code != 0 {
		t.Fatalf("unset code=%d stderr=%s", code, errOut)
	}
	var unsetResult struct {
		Key     string `json:"key"`
		Removed bool   `json:"removed"`
	}
	if err := json.Unmarshal([]byte(out), &unsetResult); err != nil {
		t.Fatalf("invalid unset JSON: %v\n%s", err, out)
	}
	if !unsetResult.Removed {
		t.Fatalf("expected removed=true: %+v", unsetResult)
	}
	raw, err = os.ReadFile(filepath.Join(globalDir, "settings.json"))
	if err != nil {
		t.Fatalf("settings file missing: %v", err)
	}
	if strings.Contains(string(raw), "fontSize") {
		t.Fatalf("fontSize still present: %s", raw)
	}
}

func TestConfigCLIValidatesCommonFieldsAndAllowsGenericKeys(t *testing.T) {
	isolateConfigCLI(t)

	code, _, _ := runConfigCLIForTest(t, "set", "permissions.defaultMode", "nope")
	if code != 2 {
		t.Fatalf("invalid enum code=%d, want 2", code)
	}
	code, _, _ = runConfigCLIForTest(t, "set", "context.contextWindow", "-5")
	if code != 2 {
		t.Fatalf("invalid number code=%d, want 2", code)
	}
	code, _, errOut := runConfigCLIForTest(t, "set", "custom.flag", "true")
	if code != 0 {
		t.Fatalf("generic set code=%d stderr=%s", code, errOut)
	}
	code, out, _ := runConfigCLIForTest(t, "get", "custom.flag", "--json")
	if code != 0 {
		t.Fatalf("generic get code=%d", code)
	}
	var result struct {
		Value any `json:"value"`
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if result.Value != true {
		t.Fatalf("generic value = %v, want true", result.Value)
	}
}

func TestConfigCLIListTextAndHelp(t *testing.T) {
	isolateConfigCLI(t)
	code, out, _ := runConfigCLIForTest(t, "list")
	if code != 0 || !strings.Contains(out, "permissions.defaultMode") || !strings.Contains(out, "[default]") {
		t.Fatalf("list text code=%d out=%s", code, out)
	}
	code, out, _ = runConfigCLIForTest(t, "--help")
	if code != 0 || !strings.Contains(out, "tnt config") {
		t.Fatalf("help code=%d out=%s", code, out)
	}
}
