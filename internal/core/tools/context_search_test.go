package tools

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestContextSearchSearchesSpilledOutputs(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	var builder strings.Builder
	for i := 0; i < 400; i++ {
		builder.WriteString("filler line\n")
	}
	builder.WriteString("the needle is on this line\n")
	spilled := SpillToolOutput("Bash", builder.String())
	if spilled == nil {
		t.Fatal("expected the large output to be spilled")
	}

	search, err := ContextSearchTool.Run(map[string]any{"query": "needle"}, nil)
	if err != nil {
		t.Fatalf("search failed: %v", err)
	}
	text, _ := search.(string)
	if !strings.Contains(text, "needle is on this line") || !strings.Contains(text, ":401:") {
		t.Fatalf("unexpected search output: %q", text)
	}

	list, err := ContextSearchTool.Run(map[string]any{"action": "list"}, nil)
	if err != nil {
		t.Fatalf("list failed: %v", err)
	}
	listText, _ := list.(string)
	if !strings.Contains(listText, "indexed large output") || !strings.Contains(listText, "Bash") {
		t.Fatalf("unexpected list output: %q", listText)
	}

	id := strings.TrimSuffix(filepath.Base(*spilled), ".txt")
	read, err := ContextSearchTool.Run(map[string]any{"action": "read", "id": id, "start_line": float64(400), "end_line": float64(401)}, nil)
	if err != nil {
		t.Fatalf("read failed: %v", err)
	}
	readText, _ := read.(string)
	if !strings.Contains(readText, "401: the needle is on this line") || !strings.Contains(readText, "400: filler line") {
		t.Fatalf("unexpected read output: %q", readText)
	}
}
