// ImportGraph 工具的行为测试（用假服务替换持久化 import 图）。
//
// 来源：core/tools/importGraph.vitest.ts
package tools

import (
	"fmt"
	"strings"
	"testing"
)

type fakeImportGraph struct {
	refreshCalls    int
	dependenciesFn  func(filePath string, depth int) ([]ImportGraphHit, error)
	dependentsFn    func(filePath string, depth int) ([]ImportGraphHit, error)
	unresolvedFn    func(filePath string) ([]string, error)
	lastDepth       int
	lastDependentID string
}

func (f *fakeImportGraph) Refresh() error {
	f.refreshCalls++
	return nil
}

func (f *fakeImportGraph) Dependencies(filePath string, depth int) ([]ImportGraphHit, error) {
	f.lastDepth = depth
	if f.dependenciesFn != nil {
		return f.dependenciesFn(filePath, depth)
	}
	return []ImportGraphHit{
		{Path: "src/b.ts", Depth: 1, Via: "./b"},
		{Path: "src/c.ts", Depth: 2, Via: "./b"},
	}, nil
}

func (f *fakeImportGraph) Dependents(filePath string, depth int) ([]ImportGraphHit, error) {
	f.lastDepth = depth
	f.lastDependentID = filePath
	if f.dependentsFn != nil {
		return f.dependentsFn(filePath, depth)
	}
	return []ImportGraphHit{{Path: "src/caller.ts", Depth: 1, Via: "./a"}}, nil
}

func (f *fakeImportGraph) Unresolved(filePath string) ([]string, error) {
	if f.unresolvedFn != nil {
		return f.unresolvedFn(filePath)
	}
	return []string{"react"}, nil
}

func runImportGraphTool(t *testing.T, fake *fakeImportGraph, args map[string]any) string {
	t.Helper()
	previous := ImportGraphDeps.Service
	ImportGraphDeps.Service = func() ImportGraphService { return fake }
	defer func() { ImportGraphDeps.Service = previous }()
	result, err := ImportGraphTool.Run(args, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return fmt.Sprint(result)
}

func TestImportGraphTool(t *testing.T) {
	t.Run("is read-only and needs an action and file", func(t *testing.T) {
		if !ImportGraphTool.Readonly {
			t.Error("expected readonly")
		}
		if !ImportGraphTool.IsBuiltIn {
			t.Error("expected built-in")
		}
		required := ImportGraphTool.Parameters.Required
		if len(required) != 2 || required[0] != "action" || required[1] != "file_path" {
			t.Fatalf("unexpected required %v", required)
		}
	})

	t.Run("rejects an unknown action", func(t *testing.T) {
		result := runImportGraphTool(t, &fakeImportGraph{}, map[string]any{"action": "impact", "file_path": "src/a.ts"})
		if !strings.Contains(result, `"dependencies" or "dependents"`) {
			t.Fatalf("unexpected result %q", result)
		}
	})

	t.Run("rejects a depth outside the supported range", func(t *testing.T) {
		result := runImportGraphTool(t, &fakeImportGraph{}, map[string]any{"action": "dependencies", "file_path": "src/a.ts", "depth": float64(9)})
		if !strings.Contains(result, "between 1 and 5") {
			t.Fatalf("unexpected result %q", result)
		}
	})

	t.Run("lists resolved dependencies and external specifiers", func(t *testing.T) {
		fake := &fakeImportGraph{}
		result := runImportGraphTool(t, fake, map[string]any{"action": "dependencies", "file_path": "src/a.ts"})
		if fake.refreshCalls == 0 {
			t.Error("expected refresh to be called")
		}
		for _, want := range []string{
			"2 dependencies of src/a.ts:",
			"src/b.ts (via ./b)",
			"src/c.ts (depth 2, via ./b)",
			"External: react",
		} {
			if !strings.Contains(result, want) {
				t.Errorf("expected %q in %q", want, result)
			}
		}
	})

	t.Run("lists dependents", func(t *testing.T) {
		fake := &fakeImportGraph{}
		result := runImportGraphTool(t, fake, map[string]any{"action": "dependents", "file_path": "src/a.ts", "depth": float64(2)})
		if fake.lastDependentID != "src/a.ts" || fake.lastDepth != 2 {
			t.Fatalf("expected dependents(src/a.ts, 2), got %q, %d", fake.lastDependentID, fake.lastDepth)
		}
		if !strings.Contains(result, "1 dependent of src/a.ts:") {
			t.Errorf("expected dependent count, got %q", result)
		}
		if !strings.Contains(result, "src/caller.ts (via ./a)") {
			t.Errorf("expected caller hit, got %q", result)
		}
		if strings.Contains(result, "External:") {
			t.Errorf("expected no external line, got %q", result)
		}
	})

	t.Run("says when nothing is recorded", func(t *testing.T) {
		fake := &fakeImportGraph{
			dependenciesFn: func(string, int) ([]ImportGraphHit, error) { return []ImportGraphHit{}, nil },
			unresolvedFn:   func(string) ([]string, error) { return []string{}, nil },
		}
		result := runImportGraphTool(t, fake, map[string]any{"action": "dependencies", "file_path": "src/lonely.ts"})
		if !strings.Contains(result, "No dependencies recorded") {
			t.Fatalf("unexpected result %q", result)
		}
	})
}
