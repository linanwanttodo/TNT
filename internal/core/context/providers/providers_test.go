// 上下文提供者自检：Diff / CurrentFile / Clipboard。
//
// 来源：core/context/providers/DiffContextProvider.ts、CurrentFileContextProvider.ts、ClipboardContextProvider.ts
package providers

import (
	"context"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	ctxpkg "github.com/linanwanttodo/TNT/internal/core/context"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

type providerFakeIDE struct {
	core.IDE
	diff        []string
	currentFile *core.CurrentFile
	workspace   []string
}

func (f *providerFakeIDE) GetDiff(ctx context.Context, includeUnstaged bool) ([]string, error) {
	return f.diff, nil
}

func (f *providerFakeIDE) GetCurrentFile(ctx context.Context) (*core.CurrentFile, error) {
	return f.currentFile, nil
}

func (f *providerFakeIDE) GetWorkspaceDirs(ctx context.Context) ([]string, error) {
	return f.workspace, nil
}

func TestDiffContextProvider(t *testing.T) {
	ide := &providerFakeIDE{diff: []string{"diff --git a/x b/x"}}
	provider := NewDiffContextProvider(nil)
	items, err := provider.GetContextItems(context.Background(), "", core.ContextProviderExtras{IDE: ide})
	if err != nil || len(items) != 1 {
		t.Fatalf("items = %+v err = %v", items, err)
	}
	if items[0].Content != "```git diff\ndiff --git a/x b/x\n```" {
		t.Fatalf("content = %q", items[0].Content)
	}
	emptyIde := &providerFakeIDE{}
	items, _ = provider.GetContextItems(context.Background(), "", core.ContextProviderExtras{IDE: emptyIde})
	if items[0].Content != "Git shows no current changes." {
		t.Fatalf("empty content = %q", items[0].Content)
	}
}

func TestCurrentFileContextProvider(t *testing.T) {
	ide := &providerFakeIDE{
		currentFile: &core.CurrentFile{Path: "file:///workspace/src/main.go", Contents: "package main"},
		workspace:   []string{"file:///workspace"},
	}
	provider := NewCurrentFileContextProvider(nil)
	items, err := provider.GetContextItems(context.Background(), "", core.ContextProviderExtras{IDE: ide})
	if err != nil || len(items) != 1 {
		t.Fatalf("items = %+v err = %v", items, err)
	}
	if items[0].Name != "main.go" || items[0].URI == nil || items[0].URI.Type != "file" {
		t.Fatalf("item = %+v", items[0])
	}
	items, _ = provider.GetContextItems(context.Background(), "non-mention-usage", core.ContextProviderExtras{IDE: ide})
	if items[0].Name != "Active file: main.go" {
		t.Fatalf("non-mention name = %q", items[0].Name)
	}
	noFile := &providerFakeIDE{}
	items, _ = provider.GetContextItems(context.Background(), "", core.ContextProviderExtras{IDE: noFile})
	if len(items) != 0 {
		t.Fatalf("expected no items without current file")
	}
}

func TestClipboardContextProvider(t *testing.T) {
	util.ClipboardCacheStore.Clear()
	util.ClipboardCacheStore.Add("clip-1", "copied text contents")
	provider := NewClipboardContextProvider(nil)
	items, err := provider.GetContextItems(context.Background(), " clip-1 ", core.ContextProviderExtras{})
	if err != nil || len(items) != 1 || items[0].Content != "copied text contents" {
		t.Fatalf("items = %+v err = %v", items, err)
	}
	submenu, err := provider.LoadSubmenuItems(context.Background(), core.LoadSubmenuItemsArgs{})
	if err != nil || len(submenu) != 1 || submenu[0].Description != "#1" {
		t.Fatalf("submenu = %+v err = %v", submenu, err)
	}
	if provider.DeprecationMessage() == nil {
		t.Fatalf("clipboard provider should be deprecated")
	}
	util.ClipboardCacheStore.Clear()
}

func TestIsSecurityConcern(t *testing.T) {
	cases := map[string]bool{
		"/home/user/project/.env":       true,
		"file:///workspace/config.json": true,
		"/home/user/.ssh/id_rsa":        true,
		"/workspace/src/main.go":        false,
		"":                              false,
	}
	for input, want := range cases {
		if got := ctxpkg.IsSecurityConcern(input); got != want {
			t.Fatalf("IsSecurityConcern(%q) = %v, want %v", input, got, want)
		}
	}
	provider := ctxpkg.NewBaseContextProvider(nil, core.ContextProviderDescription{})
	item := provider.RedactSecurityConcern("/workspace/.env", "Environment", "")
	if item == nil || item.Content != "Content redacted, this file cannot be viewed for security reasons" {
		t.Fatalf("redacted item = %+v", item)
	}
	if provider.RedactSecurityConcern("/workspace/main.go", "Go file", "") != nil {
		t.Fatalf("safe file must not be redacted")
	}
}
