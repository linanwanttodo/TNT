// 本地声明索引单测：抽哪些声明、精确查找、以及让陈旧索引失效的 forget。
//
// 来源：extensions/cli/src/retrieval/symbolIndex.test.ts
package retrieval_test

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/retrieval"
)

// treeSitterParseAvailable 报告真实语法解析是否可用。
// shortcut: core/util/treeSitter（batch 02.4）目前没有 Go 解析后端，Parse 直接报错。
func treeSitterParseAvailable() bool {
	_, ok := retrieval.DeclarationsForFile(context.Background(), "sample.ts", "function greet() {}\n")
	return ok
}

// workspaceWalkAvailable 报告 walkDir 是否已接到 WalkSourceFilesHook（batch 12）。
func workspaceWalkAvailable(t *testing.T) bool {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "probe.ts"), []byte("export const probe = 1;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	found, err := retrieval.WalkSourceFilesHook(context.Background(), root)
	return err == nil && len(found) > 0
}

type symbolFixture struct {
	root string
	t    *testing.T
}

func newSymbolFixture(t *testing.T) *symbolFixture {
	t.Helper()
	root := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	previous, existed := os.LookupEnv("TNT_SYMBOL_INDEX")
	t.Cleanup(func() {
		if existed {
			_ = os.Setenv("TNT_SYMBOL_INDEX", previous)
		} else {
			_ = os.Unsetenv("TNT_SYMBOL_INDEX")
		}
	})
	_ = os.Unsetenv("TNT_SYMBOL_INDEX")
	retrieval.ForgetSymbolIndex(root)
	t.Cleanup(func() { retrieval.ForgetSymbolIndex(root) })
	return &symbolFixture{root: root, t: t}
}

// write 把相对路径的夹具文件写进索引根目录；路径逃出根目录直接失败。
func (f *symbolFixture) write(relative, content string) {
	f.t.Helper()
	target := filepath.Join(f.root, relative)
	if !strings.HasPrefix(target, f.root+string(filepath.Separator)) {
		f.t.Fatal("test fixture path escaped the fixture root")
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func symbolNames(symbols []retrieval.IndexedSymbol) []string {
	names := make([]string, 0, len(symbols))
	for _, symbol := range symbols {
		names = append(names, symbol.Name)
	}
	return names
}

func containsName(names []string, target string) bool {
	for _, name := range names {
		if name == target {
			return true
		}
	}
	return false
}

func requireTreeSitter(t *testing.T) {
	t.Helper()
	if !treeSitterParseAvailable() {
		t.Skip("core/util/treeSitter 的真实解析后端未接入（batch 02.4 的占位实现），Parse 必然失败")
	}
}

func TestSymbolIndexExtractsDeclarationsGrammarNamesWithOneBasedLines(t *testing.T) {
	requireTreeSitter(t)
	symbols, ok := retrieval.DeclarationsForFile(context.Background(), "sample.ts", strings.Join([]string{
		"export function greet(name) {",
		"  return name;",
		"}",
		"",
		"const later = () => {};",
		"",
		"class Shelf {",
		"  put(item) {}",
		"}",
		"",
		"interface Box { value: string }",
		"type Alias = number;",
		"",
	}, "\n"))
	if !ok {
		t.Fatal("DeclarationsForFile returned not-ok")
	}
	names := symbolNames(symbols)
	for _, want := range []string{"greet", "later", "Shelf", "put", "Box", "Alias"} {
		if !containsName(names, want) {
			t.Fatalf("symbols %v missing %q", names, want)
		}
	}
	for _, symbol := range symbols {
		if symbol.Name == "greet" {
			if symbol.Kind != "function_declaration" || symbol.Line != 1 {
				t.Fatalf("greet = %+v", symbol)
			}
		}
	}
}

func TestSymbolIndexLeavesParametersAndObjectKeysOut(t *testing.T) {
	requireTreeSitter(t)
	symbols, _ := retrieval.DeclarationsForFile(context.Background(), "sample.ts", strings.Join([]string{
		`const options = { key: "value" };`,
		"",
		"function greet(first, second) {",
		"  return first;",
		"}",
		"",
	}, "\n"))
	names := symbolNames(symbols)
	for _, want := range []string{"greet", "options"} {
		if !containsName(names, want) {
			t.Fatalf("symbols %v missing %q", names, want)
		}
	}
	for _, unwanted := range []string{"first", "second", "key"} {
		if containsName(names, unwanted) {
			t.Fatalf("symbols %v must not contain %q", names, unwanted)
		}
	}
}

func TestSymbolIndexKeepsIndexToFileScopeAndClassMembersNotLocals(t *testing.T) {
	requireTreeSitter(t)
	symbols, _ := retrieval.DeclarationsForFile(context.Background(), "sample.ts", strings.Join([]string{
		"function greet() {",
		"  const local = 1;",
		"  return local;",
		"}",
		"",
	}, "\n"))
	names := symbolNames(symbols)
	if !containsName(names, "greet") {
		t.Fatalf("symbols %v missing greet", names)
	}
	// 函数体里的局部绑定不是工作区索引负责的声明；名字搜索会找到它。
	if containsName(names, "local") {
		t.Fatalf("symbols %v must not contain local", names)
	}
}

func TestSymbolIndexAnswersLookupFromEveryFileDeclaringTheName(t *testing.T) {
	requireTreeSitter(t)
	fixture := newSymbolFixture(t)
	if !workspaceWalkAvailable(t) {
		t.Skip("core/indexing/walkDir（batch 12）尚未落盘，WalkSourceFilesHook 默认不枚举文件")
	}
	fixture.write("src/one.ts", strings.Join([]string{"export function helper() {", "  return 1;", "}", ""}, "\n"))
	fixture.write("src/two.py", strings.Join([]string{"def helper():", "    return 2", ""}, "\n"))
	fixture.write("src/notes.md", "# helper is not code\n")

	hits, ok := retrieval.LookupLocalSymbols(context.Background(), fixture.root, "helper", 5)
	if !ok {
		t.Fatal("LookupLocalSymbols returned not-ok")
	}
	if len(hits) != 2 {
		t.Fatalf("hits = %+v, want 2", hits)
	}
	paths := []string{}
	for _, hit := range hits {
		paths = append(paths, hit.Path)
		if hit.Line != 1 {
			t.Fatalf("hit line = %d, want 1", hit.Line)
		}
	}
	sort.Strings(paths)
	if strings.Join(paths, ",") != "src/one.ts,src/two.py" {
		t.Fatalf("hit paths = %v", paths)
	}
}

func TestSymbolIndexAnswersMissWithEmptyListAndHonoursKillSwitch(t *testing.T) {
	fixture := newSymbolFixture(t)
	fixture.write("src/one.ts", "export function helper() {}\n")

	hits, ok := retrieval.LookupLocalSymbols(context.Background(), fixture.root, "nowhere", 5)
	if !ok || len(hits) != 0 {
		t.Fatalf("miss = %+v, ok=%v", hits, ok)
	}

	_ = os.Setenv("TNT_SYMBOL_INDEX", "0")
	if !retrieval.IsSymbolIndexDisabled() {
		t.Fatal("TNT_SYMBOL_INDEX=0 must disable the index")
	}
	if _, ok := retrieval.LookupLocalSymbols(context.Background(), fixture.root, "helper", 5); ok {
		t.Fatal("disabled index must answer not-ok")
	}
}

func TestSymbolIndexRebuildsWhenIndexedFileChanges(t *testing.T) {
	requireTreeSitter(t)
	fixture := newSymbolFixture(t)
	if !workspaceWalkAvailable(t) {
		t.Skip("core/indexing/walkDir（batch 12）尚未落盘，WalkSourceFilesHook 默认不枚举文件")
	}
	fixture.write("src/one.ts", "export function helper() {}\n")
	hits, _ := retrieval.LookupLocalSymbols(context.Background(), fixture.root, "helper", 5)
	if len(hits) != 1 {
		t.Fatalf("hits = %+v, want 1", hits)
	}

	fixture.write("src/one.ts", "export function renamed() {}\n")
	retrieval.ForgetSymbolIndex(fixture.root)

	hits, _ = retrieval.LookupLocalSymbols(context.Background(), fixture.root, "helper", 5)
	if len(hits) != 0 {
		t.Fatalf("stale hits = %+v, want none", hits)
	}
	hits, _ = retrieval.LookupLocalSymbols(context.Background(), fixture.root, "renamed", 5)
	if len(hits) != 1 {
		t.Fatalf("renamed hits = %+v, want 1", hits)
	}
}
