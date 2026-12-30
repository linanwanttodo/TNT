// 导入说明符提取、目标解析与持久化导入图测试。
// 来源：core/indexing/importGraph.vitest.ts
package indexing

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func specifierPairs(specs []struct {
	Specifier string
	Kind      ImportKind
}) [][2]string {
	out := make([][2]string, 0, len(specs))
	for _, s := range specs {
		out = append(out, [2]string{s.Specifier, string(s.Kind)})
	}
	return out
}

func TestExtractSpecifiers(t *testing.T) {
	t.Run("typescript static side-effect re-export require dynamic", func(t *testing.T) {
		text := "import { a } from \"./a\";\nimport \"./side-effect\";\nexport * from \"../shared\";\nconst c = require(\"./c\");\nconst d = await import(\"./d\");"
		got := specifierPairs(ExtractSpecifiers(text, ImportKindTypeScript))
		want := [][2]string{
			{"./a", "typescript"}, {"./side-effect", "typescript"}, {"../shared", "typescript"},
			{"./c", "typescript"}, {"./d", "typescript"},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	})
	t.Run("multiline imports don't swallow next statement", func(t *testing.T) {
		text := "import {\n  a,\n  b,\n} from \"./ab\";\nconst x = 1;"
		got := specifierPairs(ExtractSpecifiers(text, ImportKindTypeScript))
		want := [][2]string{{"./ab", "typescript"}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	})
	t.Run("python from/import lines", func(t *testing.T) {
		text := "from .models import User\nimport os, a.b as c\n"
		got := specifierPairs(ExtractSpecifiers(text, ImportKindPython))
		want := [][2]string{{".models", "python"}, {"os", "python"}, {"a.b", "python"}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	})
	t.Run("go single and block imports", func(t *testing.T) {
		text := "import \"fmt\"\nimport (\n  \"os\"\n  alias \"example.com/x\"\n)"
		got := specifierPairs(ExtractSpecifiers(text, ImportKindGo))
		want := [][2]string{{"fmt", "go"}, {"os", "go"}, {"example.com/x", "go"}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	})
	t.Run("java rust cpp", func(t *testing.T) {
		gotJava := specifierPairs(ExtractSpecifiers("import static a.b.C;\nimport a.b.D;", ImportKindJava))
		wantJava := [][2]string{{"a.b.C", "java"}, {"a.b.D", "java"}}
		if !reflect.DeepEqual(gotJava, wantJava) {
			t.Errorf("java got %v", gotJava)
		}
		gotRust := specifierPairs(ExtractSpecifiers("use crate::a::b;\n", ImportKindRust))
		wantRust := [][2]string{{"crate::a::b", "rust"}}
		if !reflect.DeepEqual(gotRust, wantRust) {
			t.Errorf("rust got %v", gotRust)
		}
		gotCpp := specifierPairs(ExtractSpecifiers("#include \"local.h\"\n#include <stdio.h>", ImportKindCPP))
		wantCpp := [][2]string{{"local.h", "cpp"}, {"stdio.h", "cpp"}}
		if !reflect.DeepEqual(gotCpp, wantCpp) {
			t.Errorf("cpp got %v", gotCpp)
		}
	})
	t.Run("ignores mid-line imports", func(t *testing.T) {
		text := "const s = \"import x from y\";\n// import { z } from \"z\";"
		if got := ExtractSpecifiers(text, ImportKindTypeScript); len(got) != 0 {
			t.Errorf("got %v, want empty", got)
		}
	})
}

func TestResolveImportTarget(t *testing.T) {
	files := map[string]bool{
		"src/b.ts": true, "src/lib/index.ts": true, "src/local.h": true,
		"pkg/models.py": true, "pkg/__init__.py": true,
	}
	exists := func(rel string) bool { return files[rel] }
	deref := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	if got := deref(ResolveImportTarget("src/a.ts", "./b", ImportKindTypeScript, exists)); got != "src/b.ts" {
		t.Errorf("./b = %q", got)
	}
	if got := deref(ResolveImportTarget("src/a.ts", "./lib", ImportKindTypeScript, exists)); got != "src/lib/index.ts" {
		t.Errorf("./lib = %q", got)
	}
	if got := deref(ResolveImportTarget("src/a.ts", "./b.js", ImportKindTypeScript, exists)); got != "src/b.ts" {
		t.Errorf("./b.js = %q", got)
	}
	if got := ResolveImportTarget("src/a.ts", "react", ImportKindTypeScript, exists); got != nil {
		t.Errorf("react should be nil, got %q", deref(got))
	}
	if got := deref(ResolveImportTarget("pkg/a.py", ".models", ImportKindPython, exists)); got != "pkg/models.py" {
		t.Errorf(".models = %q", got)
	}
	if got := deref(ResolveImportTarget("pkg/a.py", "pkg.models", ImportKindPython, exists)); got != "pkg/models.py" {
		t.Errorf("pkg.models = %q", got)
	}
	if got := deref(ResolveImportTarget("src/a.cpp", "local.h", ImportKindCPP, exists)); got != "src/local.h" {
		t.Errorf("local.h = %q", got)
	}
}

func setupImportGraphWorkspace(t *testing.T) (workspace, store string) {
	t.Helper()
	workspace = t.TempDir()
	storeDir := t.TempDir()
	store = filepath.Join(storeDir, "imports.json")
	return workspace, store
}

func writeGraphFile(t *testing.T, workspace, relative, content string) {
	t.Helper()
	target := filepath.Join(workspace, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func TestPersistedImportGraph(t *testing.T) {
	ctx := context.Background()
	t.Run("indexes edges, both directions, walks to depth", func(t *testing.T) {
		workspace, store := setupImportGraphWorkspace(t)
		writeGraphFile(t, workspace, "src/a.ts", "import { b } from \"./b\";\n")
		writeGraphFile(t, workspace, "src/b.ts", "export const b = 1;\n")
		writeGraphFile(t, workspace, "src/c.ts", "import { a } from \"./a\";\n")
		writeGraphFile(t, workspace, "src/d.ts", "import { c } from \"./c\";\n")

		service := NewImportGraphService(workspace, store)
		refreshed, err := service.Refresh(ctx)
		if err != nil {
			t.Fatalf("refresh: %v", err)
		}
		if refreshed.Files != 4 {
			t.Errorf("files = %d, want 4", refreshed.Files)
		}
		if got := service.Dependencies("src/a.ts"); !reflect.DeepEqual(got, []ImportHit{{Path: "src/b.ts", Depth: 1, Via: "./b"}}) {
			t.Errorf("dependencies = %v", got)
		}
		if got := service.Dependents("src/b.ts"); !reflect.DeepEqual(got, []ImportHit{{Path: "src/a.ts", Depth: 1, Via: "./b"}}) {
			t.Errorf("dependents(b) = %v", got)
		}
		want := []ImportHit{
			{Path: "src/c.ts", Depth: 1, Via: "./a"},
			{Path: "src/d.ts", Depth: 2, Via: "./c"},
		}
		if got := service.Dependents("src/a.ts", 2); !reflect.DeepEqual(got, want) {
			t.Errorf("dependents(a,2) = %v", got)
		}
	})

	t.Run("re-parses only changed files and drops deleted", func(t *testing.T) {
		workspace, store := setupImportGraphWorkspace(t)
		writeGraphFile(t, workspace, "src/a.ts", "import { b } from \"./b\";\n")
		writeGraphFile(t, workspace, "src/b.ts", "export const b = 1;\n")
		writeGraphFile(t, workspace, "src/d.ts", "import './a';\n")

		service := NewImportGraphService(workspace, store)
		if _, err := service.Refresh(ctx); err != nil {
			t.Fatalf("refresh: %v", err)
		}
		writeGraphFile(t, workspace, "src/a.ts", "import { d } from \"./d\";\n")
		second, err := service.Refresh(ctx)
		if err != nil {
			t.Fatalf("refresh2: %v", err)
		}
		if second.Parsed != 1 {
			t.Errorf("parsed = %d, want 1", second.Parsed)
		}
		if got := service.Dependencies("src/a.ts"); !reflect.DeepEqual(got, []ImportHit{{Path: "src/d.ts", Depth: 1, Via: "./d"}}) {
			t.Errorf("dependencies = %v", got)
		}
		if err := os.Remove(filepath.Join(workspace, "src", "d.ts")); err != nil {
			t.Fatalf("remove: %v", err)
		}
		if _, err := service.Refresh(ctx); err != nil {
			t.Fatalf("refresh3: %v", err)
		}
		if got := service.Dependencies("src/a.ts"); len(got) != 0 {
			t.Errorf("dependencies after delete = %v", got)
		}
	})

	t.Run("reads graph back from disk", func(t *testing.T) {
		workspace, store := setupImportGraphWorkspace(t)
		writeGraphFile(t, workspace, "src/a.ts", "import { b } from \"./b\";\n")
		writeGraphFile(t, workspace, "src/b.ts", "export const b = 1;\n")
		if _, err := NewImportGraphService(workspace, store).Refresh(ctx); err != nil {
			t.Fatalf("refresh: %v", err)
		}
		reloaded := NewImportGraphService(workspace, store)
		if got := reloaded.Dependencies("src/a.ts"); !reflect.DeepEqual(got, []ImportHit{{Path: "src/b.ts", Depth: 1, Via: "./b"}}) {
			t.Errorf("dependencies = %v", got)
		}
	})
}
