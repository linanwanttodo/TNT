// 仓库地图测试：清单跳过依赖/构建目录、指纹随触碰变化、渲染只含路径、
// 缓存只在清单变化时重建、写入失败仍返回地图、大工作区阈值。
//
// 来源：extensions/cli/src/agent/repoMap.test.ts
package agent_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli/agent"
)

func writeRepoFile(t *testing.T, root, relative, content string) {
	t.Helper()
	target := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatalf("mkdir fixture: %v", err)
	}
	if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
}

func TestInventoryWorkspace(t *testing.T) {
	t.Run("skips dependency and build directories, and stays relative", func(t *testing.T) {
		root := t.TempDir()
		t.Setenv("TNT_GLOBAL_DIR", filepath.Join(root, "state"))
		writeRepoFile(t, root, "README.md", "hello")
		writeRepoFile(t, root, "src/main.ts", "package main")
		writeRepoFile(t, root, "node_modules/pkg/index.js", "ignored")
		writeRepoFile(t, root, "dist/bundle.js", "ignored")

		entries := agent.InventoryWorkspace(root)
		paths := make([]string, len(entries))
		for i, entry := range entries {
			paths[i] = entry.Path
		}
		want := []string{"README.md", "src/main.ts"}
		if strings.Join(paths, ",") != strings.Join(want, ",") {
			t.Fatalf("paths = %v, want %v", paths, want)
		}
	})

	t.Run("changes the fingerprint when a file is touched, and only then", func(t *testing.T) {
		root := t.TempDir()
		t.Setenv("TNT_GLOBAL_DIR", filepath.Join(root, "state"))
		writeRepoFile(t, root, "src/a.ts", "x")
		first := agent.InventoryFingerprint(agent.InventoryWorkspace(root))
		if again := agent.InventoryFingerprint(agent.InventoryWorkspace(root)); again != first {
			t.Fatalf("fingerprint moved: %s vs %s", first, again)
		}
		writeRepoFile(t, root, "src/a.ts", "a longer content so size changes")
		if next := agent.InventoryFingerprint(agent.InventoryWorkspace(root)); next == first {
			t.Fatalf("fingerprint should change after edit: %s", next)
		}
	})
}

func TestRenderRepoMap(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", filepath.Join(root, "state"))
	writeRepoFile(t, root, "README.md", "x")
	writeRepoFile(t, root, "package.json", "{}")
	writeRepoFile(t, root, "src/index.ts", "x")
	rendered := agent.RenderRepoMap(root, agent.InventoryWorkspace(root))
	for _, want := range []string{"Entry points: README.md, package.json", "src/ 1 files: index.ts"} {
		if !strings.Contains(rendered, want) {
			t.Errorf("map missing %q:\n%s", want, rendered)
		}
	}
	if strings.Contains(rendered, "package main") {
		t.Errorf("map should not carry file contents:\n%s", rendered)
	}
}

func TestLocalRepoMap(t *testing.T) {
	t.Run("builds once, then reads the cache until the inventory changes", func(t *testing.T) {
		root := t.TempDir()
		t.Setenv("TNT_GLOBAL_DIR", filepath.Join(root, "state"))
		agent.ForgetRepoMap(root)
		writeRepoFile(t, root, "src/index.ts", "x")
		first := agent.LocalRepoMap(root)
		if !first.Rebuilt {
			t.Fatal("first build should rebuild")
		}
		if !strings.Contains(first.Map, "Workspace:") {
			t.Fatalf("map missing header:\n%s", first.Map)
		}
		cached := agent.LocalRepoMap(root)
		if cached.Rebuilt {
			t.Fatal("second call should use cache")
		}
		if cached.Map != first.Map {
			t.Fatalf("cached map differs:\n%s\nvs\n%s", cached.Map, first.Map)
		}
		writeRepoFile(t, root, "src/new.ts", "x")
		rebuilt := agent.LocalRepoMap(root)
		if !rebuilt.Rebuilt {
			t.Fatal("inventory change should rebuild")
		}
		if !strings.Contains(rebuilt.Map, "new.ts") {
			t.Fatalf("rebuilt map missing new file:\n%s", rebuilt.Map)
		}
	})

	t.Run("still returns a map when the state directory cannot be written", func(t *testing.T) {
		root := t.TempDir()
		t.Setenv("TNT_GLOBAL_DIR", filepath.Join(root, "state"))
		agent.ForgetRepoMap(root)
		writeRepoFile(t, root, "src/index.ts", "x")
		t.Setenv("TNT_GLOBAL_DIR", filepath.Join(root, "src", "index.ts"))
		if rendered := agent.LocalRepoMap(root).Map; !strings.Contains(rendered, "Workspace:") {
			t.Fatalf("map missing header:\n%s", rendered)
		}
	})
}

func TestIsLargeWorkspace(t *testing.T) {
	t.Run("is false for a handful of files", func(t *testing.T) {
		root := t.TempDir()
		t.Setenv("TNT_GLOBAL_DIR", filepath.Join(root, "state"))
		writeRepoFile(t, root, "README.md", "x")
		if agent.IsLargeWorkspace(root) {
			t.Fatal("small workspace should not be large")
		}
	})

	t.Run("is true past the threshold", func(t *testing.T) {
		root := t.TempDir()
		t.Setenv("TNT_GLOBAL_DIR", filepath.Join(root, "state"))
		for i := 0; i < 210; i++ {
			writeRepoFile(t, root, "src/f"+itoa(i)+".ts", "x")
		}
		if !agent.IsLargeWorkspace(root) {
			t.Fatal("210 files should be a large workspace")
		}
	})
}
