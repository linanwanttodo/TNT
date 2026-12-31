package mcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestConcurrencyPolicy(t *testing.T) {
	cases := []struct {
		name        string
		concurrency string
		wantSerial  bool
		wantEff     string
	}{
		{"github", "", false, ConcurrencyParallel},
		{"acme-browser-mcp", "", true, ConcurrencySerial},
		{"vendor-playwright", "", true, ConcurrencySerial},
		{"github", "serial", true, ConcurrencySerial},
		{"browser", "parallel", false, ConcurrencyParallel},
	}
	for _, tc := range cases {
		if got := ServerIsSerial(tc.name, tc.concurrency); got != tc.wantSerial {
			t.Errorf("%s/%s: serial = %v, want %v", tc.name, tc.concurrency, got, tc.wantSerial)
		}
		if got := EffectiveConcurrency(tc.name, tc.concurrency); got != tc.wantEff {
			t.Errorf("%s/%s: effective = %q, want %q", tc.name, tc.concurrency, got, tc.wantEff)
		}
	}
	if _, ok := NormalizeConcurrency("sometimes"); ok {
		t.Fatal("invalid concurrency should be rejected")
	}
	if got, ok := NormalizeConcurrency(" Serial "); !ok || got != ConcurrencySerial {
		t.Fatalf("normalize = %q, %v", got, ok)
	}
}

func TestAddMcpServerWritesUserFileAndRejectsDuplicates(t *testing.T) {
	home := t.TempDir()
	cwd := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", home)

	result, err := AddMcpServer("demo", map[string]any{
		"command":     "npx",
		"args":        []string{"-y", "demo-mcp"},
		"concurrency": "serial",
	}, cwd)
	if err != nil {
		t.Fatalf("AddMcpServer: %v", err)
	}
	if result.Status != "done" {
		t.Fatalf("status = %q, path = %q", result.Status, result.Path)
	}
	if filepath.Base(result.Path) != "mcp.json" {
		t.Fatalf("path = %q", result.Path)
	}
	data, err := os.ReadFile(result.Path)
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(data, &document); err != nil {
		t.Fatal(err)
	}
	entry := document["mcpServers"].(map[string]any)["demo"].(map[string]any)
	if entry["command"] != "npx" || entry["concurrency"] != "serial" {
		t.Fatalf("entry = %+v", entry)
	}
	if _, ok := entry["name"]; ok {
		t.Fatal("name must not be stored in the entry")
	}

	again, err := AddMcpServer("demo", map[string]any{"command": "other"}, cwd)
	if err != nil {
		t.Fatalf("duplicate AddMcpServer: %v", err)
	}
	if again.Status != "exists" {
		t.Fatalf("duplicate status = %q", again.Status)
	}

	if _, err := SetMcpServerDisabled("demo", true, cwd); err != nil {
		t.Fatal(err)
	}
	servers := LoadMcpJSONServers(cwd, true)
	if len(servers) != 1 || servers[0]["disabled"] != true {
		t.Fatalf("servers = %+v", servers)
	}
	if _, err := RemoveMcpServer("demo", cwd); err != nil {
		t.Fatal(err)
	}
	if len(LoadMcpJSONServers(cwd, true)) != 0 {
		t.Fatal("server should be removed")
	}
}
