// config.yaml 模型选择测试。
//
// 来源：extensions/cli/src/config/modelSelection.test.ts
package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestConfigYAMLModelSelection(t *testing.T) {
	writeFile := func(t *testing.T, content string) (dir, file string) {
		t.Helper()
		dir = t.TempDir()
		file = filepath.Join(dir, "config.yaml")
		if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return dir, file
	}

	t.Run("reads the top-level model key", func(t *testing.T) {
		_, file := writeFile(t, "name: Test\nmodels:\n  - name: fast\nmodel: fast\n")
		got := coreconfig.ReadSelectedModelName(file)
		if got == nil || *got != "fast" {
			t.Fatalf("want fast, got %v", got)
		}
	})

	t.Run("returns null when the file or the key is missing", func(t *testing.T) {
		dir := t.TempDir()
		file := filepath.Join(dir, "config.yaml")
		if got := coreconfig.ReadSelectedModelName(file); got != nil {
			t.Fatalf("expected nil, got %q", *got)
		}
		if err := os.WriteFile(file, []byte("name: Test\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := coreconfig.ReadSelectedModelName(file); got != nil {
			t.Fatalf("expected nil, got %q", *got)
		}
	})

	t.Run("returns null for a malformed file instead of throwing", func(t *testing.T) {
		_, file := writeFile(t, "models: [unclosed\n")
		if got := coreconfig.ReadSelectedModelName(file); got != nil {
			t.Fatalf("expected nil, got %q", *got)
		}
	})

	t.Run("writes the selection and keeps comments and other keys", func(t *testing.T) {
		_, file := writeFile(t, strings.Join([]string{
			"# my models",
			"name: Test",
			"models:",
			"  - name: fast",
			"    provider: openai",
			"  - name: deep",
			"    provider: anthropic",
			"rules:",
			"  - be brief",
			"",
		}, "\n"))
		if err := coreconfig.WriteSelectedModelName("deep", file); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		text := string(raw)
		if !strings.Contains(text, "# my models") || !strings.Contains(text, "model: deep") || !strings.Contains(text, "rules:") {
			t.Fatalf("file lost comments/keys:\n%s", text)
		}
		got := coreconfig.ReadSelectedModelName(file)
		if got == nil || *got != "deep" {
			t.Fatalf("want deep, got %v", got)
		}
	})

	t.Run("replaces an existing selection rather than appending a second one", func(t *testing.T) {
		_, file := writeFile(t, "name: Test\nmodels:\n  - name: fast\n  - name: deep\nmodel: fast\n")
		if err := coreconfig.WriteSelectedModelName("deep", file); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		matches := 0
		for _, line := range strings.Split(string(raw), "\n") {
			if strings.HasPrefix(line, "model:") {
				matches++
			}
		}
		if matches != 1 {
			t.Fatalf("expected exactly one model key, got %d:\n%s", matches, string(raw))
		}
		got := coreconfig.ReadSelectedModelName(file)
		if got == nil || *got != "deep" {
			t.Fatalf("want deep, got %v", got)
		}
	})

	t.Run("refuses a name that the file does not define", func(t *testing.T) {
		_, file := writeFile(t, "name: Test\nmodels:\n  - name: fast\n")
		err := coreconfig.WriteSelectedModelName("missing", file)
		if err == nil || !strings.Contains(err.Error(), "missing") || !strings.Contains(err.Error(), "config.yaml") {
			t.Fatalf("unexpected error: %v", err)
		}
		raw, _ := os.ReadFile(file)
		if strings.Contains(string(raw), "model:") {
			t.Fatalf("file should not gain a model key:\n%s", string(raw))
		}
	})

	t.Run("refuses to invent a file", func(t *testing.T) {
		dir := t.TempDir()
		file := filepath.Join(dir, "config.yaml")
		err := coreconfig.WriteSelectedModelName("fast", file)
		if err == nil || !strings.Contains(err.Error(), i18n.T("config.selectedModelFileMissing", map[string]any{"path": file})) {
			t.Fatalf("unexpected error: %v", err)
		}
		if _, statErr := os.Stat(file); !os.IsNotExist(statErr) {
			t.Fatal("file should not be created")
		}
	})
}
