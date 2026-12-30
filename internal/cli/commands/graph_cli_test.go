package commands

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeGraphCLIFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "pkg", "lib.go"), []byte("package pkg\n\nfunc Helper() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestParseGraphArgs(t *testing.T) {
	opts, err := ParseGraphArgs([]string{"repo", "--json", "--no-cochange", "--store", "/tmp/g.sqlite"})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if opts.Root != "repo" || !opts.JSON || opts.CoChange || opts.StorePath != "/tmp/g.sqlite" {
		t.Fatalf("unexpected options: %+v", opts)
	}
	htmlOpts, err := ParseGraphArgs([]string{"--html", "out.html"})
	if err != nil {
		t.Fatalf("parse html: %v", err)
	}
	if !htmlOpts.HTML || htmlOpts.HTMLPath != "out.html" || htmlOpts.Root != "." {
		t.Fatalf("unexpected html options: %+v", htmlOpts)
	}
}

func TestRunGraphCLIJSONHTMLMermaid(t *testing.T) {
	root := writeGraphCLIFixture(t)
	store := filepath.Join(t.TempDir(), "graph.sqlite")
	var stdout, stderr bytes.Buffer
	code := RunGraphCLI([]string{root, "--json", "--store", store}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("json exit %d: %s", code, stderr.String())
	}
	var parsed struct {
		Nodes []struct {
			ID   string `json:"id"`
			Kind string `json:"kind"`
		} `json:"nodes"`
		Edges []json.RawMessage `json:"edges"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &parsed); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, stdout.String())
	}
	found := false
	for _, node := range parsed.Nodes {
		if node.Kind == "file" && node.ID == "pkg/lib.go" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected file node pkg/lib.go, got %+v", parsed.Nodes)
	}

	stdout.Reset()
	stderr.Reset()
	code = RunGraphCLI([]string{root, "--html", "graph.html", "--store", store}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("html exit %d: %s", code, stderr.String())
	}
	data, err := os.ReadFile(filepath.Join(root, "graph.html"))
	if err != nil {
		t.Fatalf("html not written: %v", err)
	}
	if !strings.Contains(string(data), "pkg/lib.go") || !strings.Contains(string(data), "<canvas") {
		t.Fatalf("html missing graph data")
	}

	stdout.Reset()
	stderr.Reset()
	code = RunGraphCLI([]string{root, "--mermaid", "--store", store}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("mermaid exit %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "flowchart LR") || !strings.Contains(stdout.String(), "lib.go") {
		t.Fatalf("unexpected mermaid output: %s", stdout.String())
	}
}
