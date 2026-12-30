// 缺失文件处理：选择不存在的文件时不报错，附件带着路径与空内容交付。
// 来源：extensions/cli/src/ui/UserInput.missingFile.test.tsx
package ui

import (
	"path/filepath"
	"testing"
)

func TestMissingFileAttachment(t *testing.T) {
	root := filepath.Join(t.TempDir(), "tnt-test-missing-file")
	t.Setenv("TNT_ALLOW_ANY_ATTACHMENT_PATH", "1")
	filePath := filepath.Join(root, "missing-file.txt")

	called := false
	var gotPath, gotContent string
	AttachFileContent(func(p, content string) {
		called = true
		gotPath = p
		gotContent = content
	}, filePath)

	if !called {
		t.Fatal("expected onFileAttached to be called")
	}
	if gotPath != filePath {
		t.Fatalf("path = %q, want %q", gotPath, filePath)
	}
	if gotContent != "" {
		t.Fatalf("content = %q, want empty", gotContent)
	}
}
