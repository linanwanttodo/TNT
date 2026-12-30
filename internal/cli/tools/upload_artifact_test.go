// UploadArtifact 工具：复制到会话 artifacts、同名替换、缺失/类型/大小/会话总量校验。
// 来源：extensions/cli/src/tools/uploadArtifact.test.ts
package tools_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

const (
	testMaxArtifactBytes = 50 * 1024 * 1024
	testMaxSessionBytes  = 500 * 1024 * 1024
)

func TestUploadArtifactTool(t *testing.T) {
	overrideRoot := t.TempDir()
	sourceDir := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", overrideRoot)
	t.Setenv("TNT_TEST", "")
	sessionID := "artifacts-session"
	previousEngine := tools.CurrentEngineSessionIDProvider
	previousActive := tools.ActiveSessionIDProvider
	defer func() {
		tools.CurrentEngineSessionIDProvider = previousEngine
		tools.ActiveSessionIDProvider = previousActive
	}()
	tools.CurrentEngineSessionIDProvider = func() string { return sessionID }
	tools.ActiveSessionIDProvider = func() string { return sessionID }

	root, err := tools.SessionRoot(sessionID)
	if err != nil {
		t.Fatal(err)
	}
	artifactsDir := filepath.Join(root, "artifacts")

	sparse := func(name string, size int64) string {
		full := filepath.Join(sourceDir, name)
		if err := os.WriteFile(full, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(full, size); err != nil {
			t.Fatal(err)
		}
		return full
	}
	save := func(filePath string) (string, error) {
		result, err := tools.UploadArtifactTool.Run(map[string]any{"filePath": filePath}, nil)
		if err != nil {
			return "", err
		}
		return tools.ToolResultContent(result), nil
	}

	t.Run("copies the file into the session's artifacts and names the path", func(t *testing.T) {
		source := filepath.Join(sourceDir, "shot.png")
		if err := os.WriteFile(source, []byte("PNGDATA"), 0o644); err != nil {
			t.Fatal(err)
		}
		result, err := save(source)
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(artifactsDir, "shot.png"))
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != "PNGDATA" {
			t.Fatalf("saved content = %q", data)
		}
		if !strings.Contains(result, "shot.png") || !strings.Contains(result, "0.00 MB") {
			t.Fatalf("result = %s", result)
		}
		entries, _ := os.ReadDir(artifactsDir)
		if len(entries) != 1 || entries[0].Name() != "shot.png" {
			t.Fatalf("artifacts dir = %v", entries)
		}
	})

	t.Run("replaces an artifact of the same name instead of keeping both", func(t *testing.T) {
		first := filepath.Join(sourceDir, "plot.html")
		if err := os.WriteFile(first, []byte("<html>v1</html>"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := save(first); err != nil {
			t.Fatal(err)
		}
		second := filepath.Join(sourceDir, "other", "plot.html")
		if err := os.MkdirAll(filepath.Dir(second), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(second, []byte("<html>v2</html>"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := save(second); err != nil {
			t.Fatal(err)
		}
		entries, _ := os.ReadDir(artifactsDir)
		count := 0
		for _, entry := range entries {
			if entry.Name() == "plot.html" {
				count++
			}
		}
		if count != 1 {
			t.Fatalf("plot.html count = %d", count)
		}
		data, _ := os.ReadFile(filepath.Join(artifactsDir, "plot.html"))
		if string(data) != "<html>v2</html>" {
			t.Fatalf("content = %q", data)
		}
	})

	t.Run("refuses a path that is not there, and says which", func(t *testing.T) {
		if _, err := save(filepath.Join(sourceDir, "gone.log")); err == nil || !strings.Contains(err.Error(), "File not found") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("refuses a file type a reviewer cannot open", func(t *testing.T) {
		source := filepath.Join(sourceDir, "payload.exe")
		if err := os.WriteFile(source, []byte("MZ"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := save(source); err == nil || !strings.Contains(err.Error(), "File type not supported") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("refuses one file over the 50MB ceiling", func(t *testing.T) {
		source := sparse("huge.mov", testMaxArtifactBytes+1)
		if _, err := save(source); err == nil || !strings.Contains(err.Error(), "too large") {
			t.Fatalf("err = %v", err)
		}
		if _, err := os.Stat(filepath.Join(artifactsDir, "huge.mov")); err == nil {
			t.Fatal("oversized artifact must not be written")
		}
	})

	t.Run("refuses a save that would push the session past 500MB", func(t *testing.T) {
		for i := 0; i < 10; i++ {
			if _, err := save(sparse("part"+itoa(i)+".log", 49*1024*1024)); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := save(sparse("extra.txt", 15*1024*1024)); err == nil || !strings.Contains(err.Error(), "500MB limit") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("counts the file being replaced as free space, not as a second copy", func(t *testing.T) {
		var total int64
		entries, _ := os.ReadDir(artifactsDir)
		for _, entry := range entries {
			info, _ := entry.Info()
			total += info.Size()
		}
		if total > testMaxSessionBytes {
			t.Fatalf("total = %d", total)
		}
		result, err := save(sparse("part3.log", 49*1024*1024))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(result, "part3.log") {
			t.Fatalf("result = %s", result)
		}
	})
}
