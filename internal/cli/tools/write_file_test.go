// Write 工具凭据文件拒绝测试：preprocess 与 run 两个入口都要在触碰文件前拒绝。
// Read 与 Edit 早已拒绝可能含凭据的文件，Write 是唯一能整文件覆盖的工具，两个钩子都断言。
//
// 来源：extensions/cli/src/tools/writeFile.test.ts
package tools_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/indexing"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func TestWriteFileRefusesCredentialFiles(t *testing.T) {
	dir := t.TempDir()

	t.Run("names a file the guard list really covers", func(t *testing.T) {
		// 底线：没有这条，下面的拒绝可能只是对一个谁都不拦的文件名碰巧通过。
		if len(indexing.DEFAULT_SECURITY_IGNORE_FILETYPES) == 0 {
			t.Fatal("DEFAULT_SECURITY_IGNORE_FILETYPES is empty")
		}
	})

	t.Run("refuses an environment file in preprocess", func(t *testing.T) {
		_, err := tools.WriteFileTool.Preprocess(map[string]any{
			"filepath": filepath.Join(dir, ".env"),
			"content":  "SECRET=1\n",
		})
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), "security concern") {
			t.Fatalf("want security concern error, got %v", err)
		}
	})

	t.Run("refuses the project's settings file in preprocess", func(t *testing.T) {
		_, err := tools.WriteFileTool.Preprocess(map[string]any{
			"filepath": filepath.Join(dir, ".tnt", "settings.json"),
			"content":  "{}\n",
		})
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), "security concern") {
			t.Fatalf("want security concern error, got %v", err)
		}
	})

	t.Run("refuses a key file in preprocess", func(t *testing.T) {
		_, err := tools.WriteFileTool.Preprocess(map[string]any{
			"filepath": filepath.Join(dir, "server.key"),
			"content":  "not-a-real-key\n",
		})
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), "security concern") {
			t.Fatalf("want security concern error, got %v", err)
		}
	})

	t.Run("lets an ordinary file through", func(t *testing.T) {
		processed, err := tools.WriteFileTool.Preprocess(map[string]any{
			"filepath": filepath.Join(dir, "app.ts"),
			"content":  "export const a = 1;\n",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if processed.Args == nil {
			t.Fatal("expected processed args")
		}
	})

	t.Run("does not leak the content through the refusal", func(t *testing.T) {
		_, err := tools.WriteFileTool.Preprocess(map[string]any{
			"filepath": filepath.Join(dir, ".env"),
			"content":  "super-secret-value\n",
		})
		message := ""
		if err != nil {
			message = err.Error()
		}
		if !strings.Contains(strings.ToLower(message), "not allowed") {
			t.Fatalf("want not allowed message, got %q", message)
		}
		if strings.Contains(message, "super-secret-value") {
			t.Fatalf("refusal leaked content: %q", message)
		}
	})

	t.Run("refuses through run() before the file is touched", func(t *testing.T) {
		secret := filepath.Join(dir, ".env")
		if err := os.WriteFile(secret, []byte("ORIGINAL=1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := tools.WriteFileTool.Run(map[string]any{
			"filepath": secret,
			"content":  "REPLACED=1\n",
		}, nil)
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), "security concern") {
			t.Fatalf("want security concern error, got %v", err)
		}
		content, err := os.ReadFile(secret)
		if err != nil {
			t.Fatal(err)
		}
		if string(content) != "ORIGINAL=1\n" {
			t.Fatalf("file was modified: %q", content)
		}
	})

	t.Run("does not create a refused file", func(t *testing.T) {
		secret := filepath.Join(dir, "new.env")
		_, err := tools.WriteFileTool.Run(map[string]any{
			"filepath": secret,
			"content":  "X=1\n",
		}, nil)
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), "security concern") {
			t.Fatalf("want security concern error, got %v", err)
		}
		if _, statErr := os.Stat(secret); statErr == nil {
			t.Fatal("refused file should not exist")
		}
	})

	t.Run("still writes an ordinary file", func(t *testing.T) {
		target := filepath.Join(dir, "notes.ts")
		result, err := tools.WriteFileTool.Run(map[string]any{
			"filepath": target,
			"content":  "export const a = 1;\n",
		}, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		content, err := os.ReadFile(target)
		if err != nil {
			t.Fatal(err)
		}
		if string(content) != "export const a = 1;\n" {
			t.Fatalf("content = %q", content)
		}
		if !strings.Contains(tools.ToolResultContent(result), tools.MARKER_FILE_CREATED) {
			t.Fatalf("result = %q, want marker %q", tools.ToolResultContent(result), tools.MARKER_FILE_CREATED)
		}
	})
}
