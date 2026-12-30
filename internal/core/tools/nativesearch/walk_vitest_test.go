// walkFiles deniedGlobs 测试：被拒绝的目录在遍历时剪枝。
// 来源：core/tools/nativeSearch/walk.vitest.ts
package nativesearch

import (
	"os"
	"path/filepath"
	"testing"
)

func setupWalkDeniedFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".secrets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".secrets", "key.txt"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "src", "a.ts"), []byte("export const a = 1;"), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func walkRelatives(root string, denied []string) map[string]bool {
	files := WalkFiles(WalkOptions{
		Root:              root,
		IncludeHiddenDirs: true,
		DeniedGlobs:       denied,
	})
	result := make(map[string]bool, len(files))
	for _, file := range files {
		result[file.Relative] = true
	}
	return result
}

func TestWalkFilesDeniedGlobsPrunesSlashGlob(t *testing.T) {
	root := setupWalkDeniedFixture(t)
	files := walkRelatives(root, []string{"**/.secrets"})
	if !files["src/a.ts"] {
		t.Fatalf("expected src/a.ts in %v", files)
	}
	if files[".secrets/key.txt"] {
		t.Fatalf("expected .secrets/key.txt to be pruned, got %v", files)
	}
}

func TestWalkFilesDeniedGlobsPrunesBareNameGlob(t *testing.T) {
	root := setupWalkDeniedFixture(t)
	files := walkRelatives(root, []string{".secrets"})
	if files[".secrets/key.txt"] {
		t.Fatalf("expected .secrets/key.txt to be pruned, got %v", files)
	}
}

func TestWalkFilesDeniedGlobsKeepsDirectoryWhenOnlyChildrenDenied(t *testing.T) {
	root := setupWalkDeniedFixture(t)
	files := walkRelatives(root, []string{".secrets/*"})
	if files[".secrets/key.txt"] {
		t.Fatalf("expected .secrets/key.txt to be pruned, got %v", files)
	}
	if !files["src/a.ts"] {
		t.Fatalf("expected src/a.ts in %v", files)
	}
}
