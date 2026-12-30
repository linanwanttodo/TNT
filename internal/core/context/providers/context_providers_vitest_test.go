// 上下文提供者注册表测试：按名称能找到并运行基础提供者，注册表含空条目时仍可查找。
//
// 来源：core/context/providers/_context-providers.vitest.ts
package providers

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func TestShouldSuccessfullyRunAllContextProviders(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "sample.txt"), []byte("hello world\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ide := util.NewFileSystemIde(dir, "vscode")
	extras := core.ContextProviderExtras{
		FullInput:     "Test",
		IDE:           ide,
		SelectedCode:  []core.RangeInFile{},
		IsInAgentMode: true,
	}

	providerNames := []string{
		"diff",
		"currentFile",
		"debugger",
		"open",
		"os",
		"problems",
		"terminal",
		"tree",
	}
	for _, name := range providerNames {
		t.Run(name, func(t *testing.T) {
			class := ContextProviderClassFromName(name)
			if class == nil {
				t.Fatalf("provider %q not found", name)
			}
			instance := class.New(map[string]any{})
			if instance.Description().Title != name {
				t.Fatalf("description title = %q, want %q", instance.Description().Title, name)
			}
			items, err := instance.GetContextItems(context.Background(), "test", extras)
			if err != nil {
				t.Fatalf("GetContextItems error: %v", err)
			}
			if items == nil {
				t.Fatalf("expected an array of items")
			}
		})
	}
}

func TestLookingUpProviderByNameAnswersForUnfilledRegistryEntry(t *testing.T) {
	// 对应 TS 的 Providers.unshift(undefined)：未初始化的条目不应让查找抛异常。
	Providers = append([]ContextProviderClass{{}}, Providers...)
	defer func() { Providers = Providers[1:] }()
	found := ContextProviderClassFromName("codebase")
	if found == nil || found.Description.Title != "codebase" {
		t.Fatalf("codebase provider lookup failed: %+v", found)
	}
}
