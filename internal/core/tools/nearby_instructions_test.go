// Read 结果追加附近指令文件片段。
package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadAppendsNearbyInstructions(t *testing.T) {
	ForgetSeenFiles()
	t.Cleanup(ForgetSeenFiles)
	previous := NearbyInstructionsProvider
	t.Cleanup(func() { NearbyInstructionsProvider = previous })
	seen := ""
	NearbyInstructionsProvider = func(filePath string) string {
		seen = filePath
		return "\n\nNEARBY_RULE\n"
	}

	file := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(file, []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	text := runReadTool(t, file, nil)
	if !strings.Contains(text, "NEARBY_RULE") {
		t.Errorf("nearby note missing: %q", text)
	}
	if seen == "" || !filepath.IsAbs(seen) {
		t.Errorf("provider got %q, want absolute path of the read file", seen)
	}
}
