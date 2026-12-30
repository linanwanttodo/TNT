// 文件用途：凭据文件守卫测试：Read/Edit 的预处理与运行边界都拒绝读取或编辑可能含凭据的文件，
// 普通文件放行，拒绝消息不泄露秘密。
//
// 来源：extensions/cli/src/tools/credentialFileGuard.test.ts
package tools_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/indexing"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func TestT247CredentialFileGuard(t *testing.T) {
	dir := t.TempDir()
	pattern := indexing.DEFAULT_SECURITY_IGNORE_FILETYPES[0]
	secretPath := filepath.Join(dir, "keys"+strings.TrimPrefix(pattern, "*"))
	ordinaryPath := filepath.Join(dir, "ordinary.ts")
	if err := os.WriteFile(secretPath, []byte("API_KEY=super-secret-value\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ordinaryPath, []byte("export const a = 1;\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	read := t247FindTool(t, "Read")
	edit := t247FindTool(t, "Edit")

	t.Run("names a file the guard list really covers", func(t *testing.T) {
		if len(indexing.DEFAULT_SECURITY_IGNORE_FILETYPES) == 0 {
			t.Fatal("security ignore list is empty")
		}
		if !indexing.IsSecurityConcern(secretPath) {
			t.Fatalf("%s should be a security concern", secretPath)
		}
		if indexing.IsSecurityConcern(ordinaryPath) {
			t.Fatalf("%s should not be a security concern", ordinaryPath)
		}
	})

	t.Run("refuses Read before any content is produced", func(t *testing.T) {
		_, err := read.Preprocess(map[string]any{"filepath": secretPath})
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), "security concern") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("refuses Edit on the same path", func(t *testing.T) {
		_, err := edit.Preprocess(map[string]any{
			"file_path": secretPath,
			"edits":     []any{map[string]any{"old_string": "super-secret-value", "new_string": "rotated"}},
		})
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), "security concern") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("lets an ordinary file through, so the refusal is not a blanket block", func(t *testing.T) {
		processed, err := read.Preprocess(map[string]any{"filepath": ordinaryPath})
		if err != nil {
			t.Fatal(err)
		}
		if processed.Args == nil {
			t.Fatal("expected args to be defined")
		}
		encoded, _ := json.Marshal(processed.Preview)
		if !strings.Contains(string(encoded), "ordinary.ts") {
			t.Fatalf("preview = %s", encoded)
		}
	})

	t.Run("does not leak the secret through the refusal message", func(t *testing.T) {
		_, err := read.Preprocess(map[string]any{"filepath": secretPath})
		if err == nil {
			t.Fatal("expected an error")
		}
		message := err.Error()
		if !strings.Contains(strings.ToLower(message), "not allowed") {
			t.Fatalf("message = %q", message)
		}
		if strings.Contains(message, "super-secret-value") {
			t.Fatalf("message leaked the secret: %q", message)
		}
	})

	t.Run("refuses through Read's own run(), not only the preprocessing hook", func(t *testing.T) {
		_, err := read.Run(map[string]any{"filepath": secretPath}, nil)
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), "security concern") {
			t.Fatalf("err = %v", err)
		}
	})
	_ = tools.ToolResultContent
}
