package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/lsp"
)

type fakeRenameManager struct {
	running int
	edit    *lsp.LspWorkspaceEdit
	err     error
}

func (f *fakeRenameManager) EnsureStarted(string, string) (int, error) { return f.running, nil }
func (f *fakeRenameManager) DefinitionAt(string, int, int, string) ([]lspLocation, error) {
	return nil, nil
}
func (f *fakeRenameManager) CallHierarchyAt(string, int, int, string) (*lspCallHierarchy, error) {
	return nil, nil
}
func (f *fakeRenameManager) CompletionAt(string, int, int) ([]lspCompletionItem, error) {
	return nil, nil
}
func (f *fakeRenameManager) RenameAt(string, int, int, string) (*lsp.LspWorkspaceEdit, error) {
	return f.edit, f.err
}

func useFakeLspManager(t *testing.T, manager lspManagerPort) {
	t.Helper()
	previous := lspManagerHook
	lspManagerHook = func() lspManagerPort { return manager }
	t.Cleanup(func() { lspManagerHook = previous })
}

func TestRenameSymbolPreviewAndApply(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	first := filepath.Join(root, "a.go")
	second := filepath.Join(root, "b.go")
	if err := os.WriteFile(first, []byte("package a\n\nvar oldName = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(second, []byte("package b\n\nfunc f() { _ = oldName }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	edit := &lsp.LspWorkspaceEdit{Changes: map[string][]lsp.LspTextEdit{
		"file://" + filepath.ToSlash(first): {
			{StartLine: 2, StartCharacter: 4, EndLine: 2, EndCharacter: 11, NewText: "newName"},
		},
		"file://" + filepath.ToSlash(second): {
			{StartLine: 2, StartCharacter: 15, EndLine: 2, EndCharacter: 22, NewText: "newName"},
		},
	}}
	useFakeLspManager(t, &fakeRenameManager{running: 1, edit: edit})

	args := map[string]any{"file_path": "a.go", "line": 3, "character": 5, "new_name": "newName"}
	preview, err := renameSymbolTool.Run(args, nil)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	previewText := ToolResultContent(preview)
	if !strings.Contains(previewText, "Rename preview") || !strings.Contains(previewText, "b.go") {
		t.Fatalf("preview = %q", previewText)
	}
	if got, _ := os.ReadFile(first); string(got) != "package a\n\nvar oldName = 1\n" {
		t.Fatalf("preview mutated file: %q", got)
	}

	args["apply"] = true
	result, err := renameSymbolTool.Run(args, nil)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	resultText := ToolResultContent(result)
	if !strings.Contains(resultText, "applied 2 edit(s) in 2 file(s)") {
		t.Fatalf("result = %q", resultText)
	}
	if got, _ := os.ReadFile(first); string(got) != "package a\n\nvar newName = 1\n" {
		t.Fatalf("a.go = %q", got)
	}
	if got, _ := os.ReadFile(second); string(got) != "package b\n\nfunc f() { _ = newName }\n" {
		t.Fatalf("b.go = %q", got)
	}
}

func TestRenameSymbolErrorsWithoutLanguageServer(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	useFakeLspManager(t, &fakeRenameManager{running: 0})

	result, err := renameSymbolTool.Run(map[string]any{
		"file_path": "a.go", "line": 1, "character": 1, "new_name": "x",
	}, nil)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	resultText := ToolResultContent(result)
	if !strings.Contains(resultText, "No language server is configured") {
		t.Fatalf("result = %q", resultText)
	}
}

func TestRenameSymbolAppliesMultipleEditsInOneFileFromBackToFront(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	file := filepath.Join(root, "a.ts")
	if err := os.WriteFile(file, []byte("let a = a + a\nconst s = \"你好a\";\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	edit := &lsp.LspWorkspaceEdit{Changes: map[string][]lsp.LspTextEdit{
		"file://" + filepath.ToSlash(file): {
			{StartLine: 0, StartCharacter: 4, EndLine: 0, EndCharacter: 5, NewText: "bb"},
			{StartLine: 0, StartCharacter: 8, EndLine: 0, EndCharacter: 9, NewText: "bb"},
			// 第二行的 a 在 UTF-16 列里位于 13（前有 5 个 ASCII 字符与 2 个中文）。
			{StartLine: 1, StartCharacter: 13, EndLine: 1, EndCharacter: 14, NewText: "bb"},
		},
	}}
	useFakeLspManager(t, &fakeRenameManager{running: 1, edit: edit})

	if _, err := renameSymbolTool.Run(map[string]any{
		"file_path": "a.ts", "line": 1, "character": 5, "new_name": "bb", "apply": true,
	}, nil); err != nil {
		t.Fatalf("run: %v", err)
	}
	got, _ := os.ReadFile(file)
	want := "let bb = bb + a\nconst s = \"你好bb\";\n"
	if string(got) != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
