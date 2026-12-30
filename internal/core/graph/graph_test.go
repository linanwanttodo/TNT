package graph

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func writeFixture(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", rel, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", rel, err)
	}
}

func buildFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeFixture(t, root, "app.ts",
		"import { beta } from \"./lib/b\";\n\nexport function alpha() {\n  return beta();\n}\n")
	writeFixture(t, root, "lib/b.ts",
		"export function beta() {\n  return 1;\n}\nexport interface Thingy { x: number }\n")
	writeFixture(t, root, "lib/b.test.ts",
		"import { beta } from \"./b\";\nconsole.log(beta());\n")
	writeFixture(t, root, "util/a.go",
		"package util\n\nfunc A() int {\n\treturn 1\n}\n\ntype Thing struct{}\n")
	writeFixture(t, root, "util/a_test.go",
		"package util\n\nfunc TestA(t *testing.T) { A() }\n")
	return root
}

func hasEdge(g *Graph, source, target string, kind EdgeKind) bool {
	for _, edge := range g.Edges {
		if edge.Source == source && edge.Target == target && edge.Kind == kind {
			return true
		}
	}
	return false
}

func findSymbol(g *Graph, path, name string) *Node {
	for _, node := range g.Nodes {
		if node.Kind == KindSymbol && node.Path == path && node.Name == name {
			return node
		}
	}
	return nil
}

func TestBuildGraph(t *testing.T) {
	root := buildFixture(t)
	g, err := Build(context.Background(), root, Options{})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if hasEdge(g, "app.ts", "lib/b.ts", EdgeImports) != true {
		t.Fatalf("expected imports edge app.ts -> lib/b.ts")
	}
	if !hasEdge(g, "lib/b.test.ts", "lib/b.ts", EdgeTests) {
		t.Fatalf("expected tests edge lib/b.test.ts -> lib/b.ts")
	}
	if !hasEdge(g, "util/a_test.go", "util/a.go", EdgeTests) {
		t.Fatalf("expected tests edge util/a_test.go -> util/a.go")
	}
	if !hasEdge(g, "dir:util", "util/a.go", EdgeContains) {
		t.Fatalf("expected contains edge dir:util -> util/a.go")
	}
	alpha := findSymbol(g, "app.ts", "alpha")
	if alpha == nil {
		t.Fatalf("expected symbol alpha in app.ts")
	}
	if alpha.SymbolKind != "func" || alpha.StartLine != 3 {
		t.Fatalf("alpha = %+v, want func at line 3", alpha)
	}
	if !hasEdge(g, "app.ts", alpha.ID, EdgeDefines) {
		t.Fatalf("expected defines edge app.ts -> alpha")
	}
	if findSymbol(g, "util/a.go", "A") == nil {
		t.Fatalf("expected Go func A symbol")
	}
	if thing := findSymbol(g, "util/a.go", "Thing"); thing == nil || thing.SymbolKind != "type" {
		t.Fatalf("expected Go type Thing symbol, got %+v", thing)
	}
	if findSymbol(g, "lib/b.ts", "Thingy") == nil {
		t.Fatalf("expected TS interface Thingy symbol")
	}
	if g.Node("util/a.go") == nil {
		t.Fatalf("expected file node util/a.go")
	}
}

func TestIncrementalUpdate(t *testing.T) {
	root := buildFixture(t)
	store := filepath.Join(t.TempDir(), "graph.sqlite")
	ctx := context.Background()
	first, err := Build(ctx, root, Options{StorePath: store, Incremental: true})
	if err != nil {
		t.Fatalf("first build: %v", err)
	}
	if findSymbol(first, "util/a.go", "B") != nil {
		t.Fatalf("B should not exist yet")
	}
	// 改文件：加一个函数。
	writeFixture(t, root, "util/a.go",
		"package util\n\nfunc A() int {\n\treturn 1\n}\n\nfunc B() int {\n\treturn 2\n}\n\ntype Thing struct{}\n")
	second, err := Build(ctx, root, Options{StorePath: store, Incremental: true})
	if err != nil {
		t.Fatalf("incremental build: %v", err)
	}
	if findSymbol(second, "util/a.go", "B") == nil {
		t.Fatalf("expected new symbol B after incremental update")
	}
	if findSymbol(second, "util/a.go", "A") == nil {
		t.Fatalf("expected existing symbol A to remain")
	}
	if len(second.Nodes) != len(first.Nodes)+1 {
		t.Fatalf("node count = %d, want %d", len(second.Nodes), len(first.Nodes)+1)
	}
	// 删文件：测试文件与 tests 边一起消失。
	if err := os.Remove(filepath.Join(root, "util", "a_test.go")); err != nil {
		t.Fatal(err)
	}
	third, err := Build(ctx, root, Options{StorePath: store, Incremental: true})
	if err != nil {
		t.Fatalf("incremental delete build: %v", err)
	}
	if third.Node("util/a_test.go") != nil {
		t.Fatalf("deleted file node still present")
	}
	if hasEdge(third, "util/a_test.go", "util/a.go", EdgeTests) {
		t.Fatalf("deleted test edge still present")
	}
	if third.Node("util/a.go") == nil {
		t.Fatalf("sibling file should remain")
	}
}

func TestSQLiteRoundTrip(t *testing.T) {
	root := buildFixture(t)
	g, err := Build(context.Background(), root, Options{})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	dbPath := filepath.Join(t.TempDir(), "graph.sqlite")
	if err := SaveToSQLite(dbPath, g); err != nil {
		t.Fatalf("save: %v", err)
	}
	loaded, err := LoadFromSQLite(dbPath)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(loaded.Nodes) != len(g.Nodes) || len(loaded.Edges) != len(g.Edges) {
		t.Fatalf("counts differ: loaded %d/%d vs %d/%d", len(loaded.Nodes), len(loaded.Edges), len(g.Nodes), len(g.Edges))
	}
	nodeIDs := func(graph *Graph) []string {
		ids := make([]string, 0, len(graph.Nodes))
		for _, node := range graph.Nodes {
			ids = append(ids, node.ID+"|"+string(node.Kind)+"|"+node.Name+"|"+node.Path)
		}
		sort.Strings(ids)
		return ids
	}
	if !reflect.DeepEqual(nodeIDs(loaded), nodeIDs(g)) {
		t.Fatalf("nodes differ after round trip")
	}
	loaded.BuildIndexes()
	if loaded.Node("dir:util") == nil {
		t.Fatalf("expected dir node after round trip")
	}
	if loaded.Degree("app.ts") == 0 {
		t.Fatalf("expected edges to be indexed after load")
	}
}

func TestRelatedFilesAndImpactOf(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "x.ts", "import { y } from \"./y\";\nexport function xFn() { return y; }\n")
	writeFixture(t, root, "y.ts", "import { z } from \"./z\";\nexport function y() { return z; }\n")
	writeFixture(t, root, "z.ts", "export function z() { return 1; }\n")
	writeFixture(t, root, "y.test.ts", "import { y } from \"./y\";\n")
	writeFixture(t, root, "go/main.go", "package main\n\nfunc main() {}\n")
	writeFixture(t, root, "go/main_test.go", "package main\n")
	g, err := Build(context.Background(), root, Options{})
	if err != nil {
		t.Fatalf("build: %v", err)
	}

	related1 := g.RelatedFiles("x.ts", 1)
	if len(related1) != 1 || related1[0].Path != "y.ts" || related1[0].Depth != 1 || related1[0].Via != "imports" {
		t.Fatalf("RelatedFiles(x.ts,1) = %+v, want [y.ts via imports]", related1)
	}
	related2 := g.RelatedFiles("z.ts", 2)
	paths := []string{}
	for _, hit := range related2 {
		paths = append(paths, hit.Path)
	}
	// 从 z 出发：y(始终 1 跳)，再往外是 x（imports 反向）与 y.test.ts（tests 反向）。
	for _, want := range []string{"y.ts", "x.ts", "y.test.ts"} {
		found := false
		for _, p := range paths {
			if p == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("RelatedFiles(z.ts,2) missing %s, got %v", want, paths)
		}
	}

	impact := g.ImpactOf("y.ts", 1)
	impactPaths := map[string]string{}
	for _, hit := range impact {
		impactPaths[hit.Path] = hit.Via
	}
	if impactPaths["x.ts"] != "imports" {
		t.Fatalf("ImpactOf(y.ts,1) should include importer x.ts, got %v", impactPaths)
	}
	// 测试文件同时有 imports 与 tests 两条边，Via 取先命中者，只要包含即可。
	if via, ok := impactPaths["y.test.ts"]; !ok || (via != "tests" && via != "imports") {
		t.Fatalf("ImpactOf(y.ts,1) should include test file, got %v", impactPaths)
	}

	sym := findSymbol(g, "go/main.go", "main")
	if sym == nil {
		t.Fatalf("missing symbol main")
	}
	symImpact := g.ImpactOf(sym.ID, 2)
	foundFile, foundTest := false, false
	for _, hit := range symImpact {
		if hit.Path == "go/main.go" && hit.Via == "defines" {
			foundFile = true
		}
		if hit.Path == "go/main_test.go" && hit.Via == "tests" {
			foundTest = true
		}
	}
	if !foundFile || !foundTest {
		t.Fatalf("ImpactOf(symbol) = %+v, want file via defines and test via tests", symImpact)
	}
	// 深度小于 1 时使用默认深度，但上限不会无限扩展。
	if hits := g.ImpactOf("z.ts", 99); len(hits) > maxRelatedResults {
		t.Fatalf("result limit not applied: %d", len(hits))
	}
}

func TestRenderHTMLContainsGraphData(t *testing.T) {
	root := buildFixture(t)
	g, err := Build(context.Background(), root, Options{})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	html := RenderHTML(g)
	for _, needle := range []string{"app.ts", "lib/b.ts", "alpha", "<canvas", "搜索"} {
		if !strings.Contains(html, needle) {
			t.Fatalf("HTML missing %q", needle)
		}
	}
	if !strings.Contains(html, `"nodes"`) || !strings.Contains(html, `"edges"`) {
		t.Fatalf("HTML should embed nodes/edges JSON")
	}
	if strings.Contains(html, "/*__GRAPH_JSON__*/") {
		t.Fatalf("placeholder not replaced")
	}
}

func TestRenderMermaid(t *testing.T) {
	root := buildFixture(t)
	g, err := Build(context.Background(), root, Options{})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	text := RenderMermaid(g)
	for _, needle := range []string{"flowchart LR", "app.ts", "-->|imports|", "-.->|tests|", "subgraph"} {
		if !strings.Contains(text, needle) {
			t.Fatalf("mermaid missing %q:\n%s", needle, text)
		}
	}
}
