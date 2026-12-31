package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestMcpSubcommandDispatch(t *testing.T) {
	home := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", home)
	t.Chdir(t.TempDir())

	var stdout, stderr bytes.Buffer
	code := Run([]string{"mcp", "add", "demo", "--command", "echo", "--arg", "hi"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("add exit %d: %s", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	code = Run([]string{"mcp", "list", "--json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("list exit %d: %s", code, stderr.String())
	}
	var listed []map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &listed); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, stdout.String())
	}
	if len(listed) != 1 || listed[0]["name"] != "demo" || listed[0]["target"] != "echo hi" {
		t.Fatalf("listed = %+v", listed)
	}
	if !strings.Contains(stdout.String(), `"concurrency": "parallel"`) {
		t.Fatalf("missing concurrency: %s", stdout.String())
	}
}
