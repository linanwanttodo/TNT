package lsp

import (
	"os"
	"path/filepath"
	"testing"
)

type fakeRenameClient struct {
	answer      any
	err         error
	lastMethod  string
	lastParams  map[string]any
	openCount   int
	disposeCall int
}

func (f *fakeRenameClient) OpenOrUpdate(string, string) { f.openCount++ }
func (f *fakeRenameClient) Dispose() error              { f.disposeCall++; return nil }
func (f *fakeRenameClient) KillNow()                    {}
func (f *fakeRenameClient) Request(method string, params any) (any, error) {
	f.lastMethod = method
	f.lastParams, _ = params.(map[string]any)
	return f.answer, f.err
}

func newRenameTestManager(t *testing.T, client *fakeRenameClient) (*LspManager, string) {
	t.Helper()
	dir := t.TempDir()
	file := filepath.Join(dir, "sample.ts")
	if err := os.WriteFile(file, []byte("const oldName = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	manager := NewLspManager(60_000)
	manager.rootPath = dir
	manager.servers["fake"] = &RunningServer{
		Name:        "fake",
		Client:      client,
		Declaration: LspServerDeclaration{Command: "fake"},
	}
	t.Cleanup(func() { _ = manager.Dispose() })
	return manager, file
}

func TestRenameAtHandlesChangesShape(t *testing.T) {
	client := &fakeRenameClient{answer: map[string]any{
		"changes": map[string]any{
			"file:///project/a.ts": []any{
				map[string]any{
					"range": map[string]any{
						"start": map[string]any{"line": float64(0), "character": float64(6)},
						"end":   map[string]any{"line": float64(0), "character": float64(13)},
					},
					"newText": "newName",
				},
			},
		},
	}}
	manager, file := newRenameTestManager(t, client)
	edit, err := manager.RenameAt(file, 1, 7, "newName")
	if err != nil {
		t.Fatalf("rename: %v", err)
	}
	if client.lastMethod != "textDocument/rename" {
		t.Fatalf("method = %q", client.lastMethod)
	}
	if client.lastParams["newName"] != "newName" {
		t.Fatalf("params = %v", client.lastParams)
	}
	position, _ := client.lastParams["position"].(map[string]any)
	if position["line"] != 0 || position["character"] != 6 {
		t.Fatalf("position = %v, want 0-based {0 6}", position)
	}
	edits := edit.Changes["file:///project/a.ts"]
	if len(edits) != 1 || edits[0].NewText != "newName" || edits[0].StartCharacter != 6 || edits[0].EndCharacter != 13 {
		t.Fatalf("edits = %+v", edits)
	}
}

func TestRenameAtHandlesDocumentChangesShape(t *testing.T) {
	client := &fakeRenameClient{answer: map[string]any{
		"documentChanges": []any{
			map[string]any{
				"textDocument": map[string]any{"uri": "file:///project/a.ts", "version": float64(1)},
				"edits": []any{
					map[string]any{
						"range": map[string]any{
							"start": map[string]any{"line": float64(1), "character": float64(2)},
							"end":   map[string]any{"line": float64(1), "character": float64(5)},
						},
						"newText": "foo",
					},
					map[string]any{
						"range": map[string]any{
							"start": map[string]any{"line": float64(3), "character": float64(0)},
							"end":   map[string]any{"line": float64(3), "character": float64(3)},
						},
						"newText": "foo",
					},
				},
			},
			map[string]any{"kind": "rename", "oldUri": "file:///project/old.ts", "newUri": "file:///project/new.ts"},
		},
	}}
	manager, file := newRenameTestManager(t, client)
	edit, err := manager.RenameAt(file, 2, 3, "foo")
	if err != nil {
		t.Fatalf("rename: %v", err)
	}
	edits := edit.Changes["file:///project/a.ts"]
	if len(edits) != 2 {
		t.Fatalf("edits = %+v", edits)
	}
	if edits[0].StartLine != 1 || edits[0].StartCharacter != 2 || edits[1].StartLine != 3 {
		t.Fatalf("edits = %+v", edits)
	}
	if len(edit.Changes) != 1 {
		t.Fatalf("non-text document changes should be ignored: %+v", edit.Changes)
	}
}

func TestRenameAtReturnsNilWhenServerHasNoEdits(t *testing.T) {
	client := &fakeRenameClient{answer: nil}
	manager, file := newRenameTestManager(t, client)
	edit, err := manager.RenameAt(file, 1, 1, "x")
	if err != nil {
		t.Fatalf("rename: %v", err)
	}
	if edit != nil {
		t.Fatalf("edit = %+v, want nil", edit)
	}
}
