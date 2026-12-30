// 命令工具转换测试（对应 core/commands/util.vitest.ts）。
//
// 来源：core/commands/util.vitest.ts
package commands

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func contextItem(name string, uri *core.ContextItemUri) core.ContextItemWithID {
	return core.ContextItemWithID{
		ContextItem: core.ContextItem{
			Content:     "function content",
			Name:        name,
			Description: "test description",
			URI:         uri,
		},
		ID: core.ContextItemID{ProviderTitle: "testProvider", ItemID: "1"},
	}
}

func TestCtxItemToRifParsesLineRange(t *testing.T) {
	item := contextItem("myFunction(10-20)", &core.ContextItemUri{Type: "file", Value: "/path/to/file"})
	got := CtxItemToRifWithContents(item, false)
	want := core.RangeInFileWithContents{
		Filepath: "/path/to/file",
		Range: core.Range{
			Start: core.Position{Line: 10, Character: 0},
			End:   core.Position{Line: 20, Character: 0},
		},
		Contents: "function content",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestCtxItemToRifInvalidNameFormat(t *testing.T) {
	item := contextItem("myFunction", &core.ContextItemUri{Type: "file", Value: "/path/to/file"})
	got := CtxItemToRifWithContents(item, false)
	want := core.RangeInFileWithContents{
		Filepath: "/path/to/file",
		Range: core.Range{
			Start: core.Position{Line: 0, Character: 0},
			End:   core.Position{Line: 0, Character: 0},
		},
		Contents: "function content",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestCtxItemToRifMissingURI(t *testing.T) {
	item := contextItem("myFunction(10-20)", nil)
	got := CtxItemToRifWithContents(item, false)
	if got.Filepath != "" {
		t.Fatalf("filepath = %q, want empty", got.Filepath)
	}
	if got.Range.Start.Line != 10 || got.Range.End.Line != 20 {
		t.Fatalf("range = %+v", got.Range)
	}
}

// TS 用例断言 NaN；Go 的 Position.Line 是 int，无效行号按 0 处理（见 util.go 注释）。
func TestCtxItemToRifInvalidLineNumbers(t *testing.T) {
	item := contextItem("myFunction(invalid-lines)", &core.ContextItemUri{Type: "file", Value: "/path/to/file"})
	got := CtxItemToRifWithContents(item, false)
	if got.Range.Start.Line != 0 || got.Range.End.Line != 0 {
		t.Fatalf("range = %+v, want zero lines (TS NaN mapped to 0)", got.Range)
	}
}

func TestCtxItemToRifMissingClosingParen(t *testing.T) {
	item := contextItem("myFunction(10-20", &core.ContextItemUri{Type: "file", Value: "/path/to/file"})
	got := CtxItemToRifWithContents(item, false)
	if got.Range.Start.Line != 10 || got.Range.End.Line != 20 {
		t.Fatalf("range = %+v, want 10-20", got.Range)
	}
}

func TestCtxItemToRifMultipleDashes(t *testing.T) {
	item := contextItem("myFunction(10-20-30)", &core.ContextItemUri{Type: "file", Value: "/path/to/file"})
	got := CtxItemToRifWithContents(item, false)
	if got.Range.Start.Line != 10 || got.Range.End.Line != 20 {
		t.Fatalf("range = %+v, want 10-20", got.Range)
	}
}

func TestRifWithContentsToContextItem(t *testing.T) {
	SetWorkspacePaths(nil)
	rif := core.RangeInFileWithContents{
		Filepath: "file:///workspace/src/file.ts",
		Range: core.Range{
			Start: core.Position{Line: 9, Character: 0},
			End:   core.Position{Line: 19, Character: 0},
		},
		Contents: "function content",
	}
	item := RifWithContentsToContextItem(rif)
	if item.Name != "file.ts (10-20)" {
		t.Fatalf("name = %q", item.Name)
	}
	if item.Description != "file.ts (10-20)" {
		t.Fatalf("description = %q", item.Description)
	}
	if item.Content != "function content" {
		t.Fatalf("content = %q", item.Content)
	}
	if item.ID.ProviderTitle != "code" || item.ID.ItemID == "" {
		t.Fatalf("id = %+v", item.ID)
	}
	if item.URI == nil || item.URI.Type != "file" || item.URI.Value != rif.Filepath {
		t.Fatalf("uri = %+v", item.URI)
	}
}
