// /output-style 处理器测试（翻译自 outputStyle.test.ts）。
package handlers

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/session"
)

func writeOutputStylePlugin(t *testing.T, pluginsDir string, styles [][2]string) {
	t.Helper()
	root := filepath.Join(pluginsDir, "cache", "acme", "voice", "1.0.0")
	if err := os.MkdirAll(filepath.Join(root, ".claude-plugin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "output-styles"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest, _ := json.Marshal(map[string]any{"name": "voice", "outputStyles": "./output-styles"})
	if err := os.WriteFile(filepath.Join(root, ".claude-plugin", "plugin.json"), manifest, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, style := range styles {
		if err := os.WriteFile(filepath.Join(root, "output-styles", style[0]), []byte(style[1]), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func setupOutputStyleTest(t *testing.T) (pluginsDir, homeDir string) {
	t.Helper()
	pluginsDir = t.TempDir()
	homeDir = t.TempDir()
	t.Setenv("TNT_PLUGINS_DIR", pluginsDir)
	t.Setenv("TNT_GLOBAL_DIR", filepath.Join(homeDir, ".tnt"))
	session.SetSessionOutputStyle("")
	t.Cleanup(func() { session.SetSessionOutputStyle("") })
	return pluginsDir, homeDir
}

func userSettingsPathFor(homeDir string) string {
	return filepath.Join(homeDir, ".tnt", "settings.json")
}

func TestOutputStylePicker(t *testing.T) {
	t.Run("reports nothing installed and nothing selected", func(t *testing.T) {
		setupOutputStyleTest(t)
		result := HandleOutputStyle(nil)
		if !strings.Contains(result.Output, "No output style selected.") {
			t.Fatalf("output = %q", result.Output)
		}
		if !strings.Contains(result.Output, "No output styles are installed.") {
			t.Fatalf("output = %q", result.Output)
		}
	})

	t.Run("lists the installed styles", func(t *testing.T) {
		pluginsDir, _ := setupOutputStyleTest(t)
		writeOutputStylePlugin(t, pluginsDir, [][2]string{
			{"terse.md", "Answer in one line."},
			{"verbose.md", "Explain every step."},
		})
		result := HandleOutputStyle(nil)
		for _, want := range []string{"voice:terse", "voice:verbose", "/output-style"} {
			if !strings.Contains(result.Output, want) {
				t.Fatalf("output = %q, want %q", result.Output, want)
			}
		}
	})

	t.Run("selects a style and remembers it on the session", func(t *testing.T) {
		pluginsDir, _ := setupOutputStyleTest(t)
		writeOutputStylePlugin(t, pluginsDir, [][2]string{{"terse.md", "Answer in one line."}})
		result := HandleOutputStyle([]string{"voice:terse"})
		if !strings.Contains(result.Output, "Output style set to voice:terse.") {
			t.Fatalf("output = %q", result.Output)
		}
		if got := session.GetSessionOutputStyle(); got != "voice:terse" {
			t.Fatalf("session style = %q", got)
		}
		if listed := HandleOutputStyle(nil).Output; !strings.Contains(listed, "Output style: voice:terse") {
			t.Fatalf("output = %q", listed)
		}
	})

	t.Run("clears the selection", func(t *testing.T) {
		pluginsDir, _ := setupOutputStyleTest(t)
		writeOutputStylePlugin(t, pluginsDir, [][2]string{{"terse.md", "Answer in one line."}})
		HandleOutputStyle([]string{"voice:terse"})
		result := HandleOutputStyle([]string{"clear"})
		if !strings.Contains(result.Output, "Output style cleared.") {
			t.Fatalf("output = %q", result.Output)
		}
		if got := session.GetSessionOutputStyle(); got != "" {
			t.Fatalf("session style = %q, want empty", got)
		}
	})

	t.Run("refuses a style it does not have", func(t *testing.T) {
		pluginsDir, _ := setupOutputStyleTest(t)
		writeOutputStylePlugin(t, pluginsDir, [][2]string{{"terse.md", "Answer in one line."}})
		result := HandleOutputStyle([]string{"voice:missing"})
		if !strings.Contains(result.Output, "No output style named voice:missing.") {
			t.Fatalf("output = %q", result.Output)
		}
		if got := session.GetSessionOutputStyle(); got != "" {
			t.Fatalf("session style = %q, want empty", got)
		}
	})

	t.Run("accepts a multi-word argument as one name", func(t *testing.T) {
		pluginsDir, _ := setupOutputStyleTest(t)
		writeOutputStylePlugin(t, pluginsDir, [][2]string{{"terse.md", "Answer in one line."}})
		result := HandleOutputStyle([]string{"voice:terse", ""})
		if got := session.GetSessionOutputStyle(); got != "voice:terse" {
			t.Fatalf("session style = %q", got)
		}
		if !strings.Contains(result.Output, "set to") {
			t.Fatalf("output = %q", result.Output)
		}
	})

	t.Run("saves a named style as the user default, keeping other keys", func(t *testing.T) {
		pluginsDir, homeDir := setupOutputStyleTest(t)
		writeOutputStylePlugin(t, pluginsDir, [][2]string{{"terse.md", "Answer in one line."}})
		settingsPath := userSettingsPathFor(homeDir)
		if err := os.MkdirAll(filepath.Dir(settingsPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(settingsPath, []byte(`{"theme":"dark"}`), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Chdir(t.TempDir())

		result := HandleOutputStyle([]string{"save", "voice:terse"})
		if !strings.Contains(result.Output, ".tnt/settings.json") {
			t.Fatalf("output = %q", result.Output)
		}
		raw, err := os.ReadFile(settingsPath)
		if err != nil {
			t.Fatal(err)
		}
		var written map[string]any
		if err := json.Unmarshal(raw, &written); err != nil {
			t.Fatal(err)
		}
		if written["outputStyle"] != "voice:terse" {
			t.Fatalf("outputStyle = %v", written["outputStyle"])
		}
		if written["theme"] != "dark" {
			t.Fatalf("theme = %v", written["theme"])
		}
		if got := session.GetSessionOutputStyle(); got != "voice:terse" {
			t.Fatalf("session style = %q", got)
		}
	})

	t.Run("saves the session style when no name is given", func(t *testing.T) {
		pluginsDir, homeDir := setupOutputStyleTest(t)
		writeOutputStylePlugin(t, pluginsDir, [][2]string{{"terse.md", "Answer in one line."}})
		HandleOutputStyle([]string{"voice:terse"})
		t.Chdir(t.TempDir())

		result := HandleOutputStyle([]string{"save"})
		if !strings.Contains(result.Output, ".tnt/settings.json") {
			t.Fatalf("output = %q", result.Output)
		}
		raw, err := os.ReadFile(userSettingsPathFor(homeDir))
		if err != nil {
			t.Fatal(err)
		}
		var written map[string]any
		if err := json.Unmarshal(raw, &written); err != nil {
			t.Fatal(err)
		}
		if written["outputStyle"] != "voice:terse" {
			t.Fatalf("outputStyle = %v", written["outputStyle"])
		}
	})

	t.Run("refuses to save when there is nothing to save", func(t *testing.T) {
		setupOutputStyleTest(t)
		t.Chdir(t.TempDir())
		result := HandleOutputStyle([]string{"save"})
		if !strings.Contains(result.Output, "Nothing to save") {
			t.Fatalf("output = %q", result.Output)
		}
	})
}
