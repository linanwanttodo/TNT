// 文件索引服务测试：索引当前目录文件、模糊筛选、忽略目录、排序、数量上限与刷新。
// 来源：extensions/cli/src/services/FileIndexService.test.ts
package services

import (
	"os"
	"path/filepath"
	"testing"

	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

func newFileIndexTestDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		real = dir
	}
	t.Chdir(real)
	return real
}

func writeFiles(t *testing.T, names ...string) {
	t.Helper()
	for _, name := range names {
		if err := os.WriteFile(name, []byte("content"), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
}

func filePaths(items []coreservices.FileItem) []string {
	paths := make([]string, len(items))
	for i, item := range items {
		paths[i] = item.Path
	}
	return paths
}

func containsPath(paths []string, want string) bool {
	for _, path := range paths {
		// 展示路径统一用正斜杠；Windows 上 filepath.Join 生成的是反斜杠。
		if path == want || filepath.ToSlash(path) == filepath.ToSlash(want) {
			return true
		}
	}
	return false
}

func TestFileIndexService(t *testing.T) {
	t.Run("should initialize and index files", func(t *testing.T) {
		newFileIndexTestDir(t)
		writeFiles(t, "test.js", "test.ts", "README.md")
		service := coreservices.NewFileIndexService()
		service.Initialize()
		paths := filePaths(service.GetFiles())
		if len(paths) == 0 {
			t.Fatal("no files indexed")
		}
		for _, want := range []string{"test.js", "test.ts", "README.md"} {
			if !containsPath(paths, want) {
				t.Errorf("missing %q in %v", want, paths)
			}
		}
	})

	t.Run("should filter files correctly with fzf", func(t *testing.T) {
		newFileIndexTestDir(t)
		writeFiles(t, "component.tsx", "utils.ts", "readme.md")
		service := coreservices.NewFileIndexService()
		service.Initialize()
		tsxFiles := filePaths(service.FilterFiles("tsx", 0))
		if !containsPath(tsxFiles, "component.tsx") || containsPath(tsxFiles, "utils.ts") || containsPath(tsxFiles, "readme.md") {
			t.Errorf("tsxFiles = %v", tsxFiles)
		}
		componentFiles := filePaths(service.FilterFiles("component", 0))
		if !containsPath(componentFiles, "component.tsx") || containsPath(componentFiles, "utils.ts") || containsPath(componentFiles, "readme.md") {
			t.Errorf("componentFiles = %v", componentFiles)
		}
	})

	t.Run("should handle empty directory", func(t *testing.T) {
		newFileIndexTestDir(t)
		service := coreservices.NewFileIndexService()
		service.Initialize()
		if len(service.GetFiles()) != 0 || service.IsIndexing() || service.GetError() != nil {
			t.Fatalf("files=%d indexing=%v err=%v", len(service.GetFiles()), service.IsIndexing(), service.GetError())
		}
	})

	t.Run("should ignore specified patterns", func(t *testing.T) {
		newFileIndexTestDir(t)
		if err := os.Mkdir("node_modules", 0o755); err != nil {
			t.Fatal(err)
		}
		writeFiles(t, filepath.Join("node_modules", "package.js"))
		if err := os.Mkdir("dist", 0o755); err != nil {
			t.Fatal(err)
		}
		writeFiles(t, filepath.Join("dist", "bundle.js"), "src.js")
		service := coreservices.NewFileIndexService()
		service.Initialize()
		paths := filePaths(service.GetFiles())
		if !containsPath(paths, "src.js") {
			t.Errorf("missing src.js: %v", paths)
		}
		for _, p := range paths {
			if containsPath([]string{p}, "node_modules/package.js") || containsPath([]string{p}, "dist/bundle.js") {
				t.Errorf("ignored file indexed: %s", p)
			}
		}
	})

	t.Run("should sort files correctly with no filter", func(t *testing.T) {
		newFileIndexTestDir(t)
		writeFiles(t, "zebra.js", "alpha.js", "beta.js")
		service := coreservices.NewFileIndexService()
		service.Initialize()
		files := service.FilterFiles("", 0)
		if len(files) < 3 {
			t.Fatalf("files = %v", files)
		}
		if files[0].Path != "alpha.js" || files[1].Path != "beta.js" || files[2].Path != "zebra.js" {
			t.Fatalf("order = %v", filePaths(files))
		}
	})

	t.Run("should include files with matching names and paths", func(t *testing.T) {
		newFileIndexTestDir(t)
		if err := os.Mkdir("src", 0o755); err != nil {
			t.Fatal(err)
		}
		writeFiles(t, filepath.Join("src", "test-helper.js"), "test.js")
		service := coreservices.NewFileIndexService()
		service.Initialize()
		paths := filePaths(service.FilterFiles("test", 0))
		if len(paths) < 2 {
			t.Fatalf("filtered = %v", paths)
		}
		if !containsPath(paths, "test.js") || !containsPath(paths, filepath.Join("src", "test-helper.js")) {
			t.Fatalf("filtered = %v", paths)
		}
	})

	t.Run("should respect limit parameter", func(t *testing.T) {
		newFileIndexTestDir(t)
		for i := 0; i < 20; i++ {
			writeFiles(t, "file"+itoaTest(i)+".js")
		}
		service := coreservices.NewFileIndexService()
		service.Initialize()
		files := service.FilterFiles("", 5)
		if len(files) != 5 {
			t.Fatalf("len = %d, want 5", len(files))
		}
	})

	t.Run("should handle refresh correctly", func(t *testing.T) {
		newFileIndexTestDir(t)
		writeFiles(t, "initial.js")
		service := coreservices.NewFileIndexService()
		service.Initialize()
		if len(service.GetFiles()) != 1 {
			t.Fatalf("files = %d", len(service.GetFiles()))
		}
		writeFiles(t, "added.js")
		service.RefreshIndex(false)
		if len(service.GetFiles()) != 2 {
			t.Fatalf("files after refresh = %d", len(service.GetFiles()))
		}
	})

	t.Run("should handle fuzzy search with AsyncFzf", func(t *testing.T) {
		newFileIndexTestDir(t)
		writeFiles(t, "user-service.ts", "user-model.ts", "config.json")
		service := coreservices.NewFileIndexService()
		service.Initialize()
		userFiles := filePaths(service.FilterFiles("usmo", 0))
		if len(userFiles) != 1 || userFiles[0] != "user-model.ts" {
			t.Fatalf("userFiles = %v", userFiles)
		}
	})

	t.Run("should find files with @ symbols when searched with @ pattern", func(t *testing.T) {
		newFileIndexTestDir(t)
		writeFiles(t, "test@123.txt", "regular-file.js", "other@456.md")
		service := coreservices.NewFileIndexService()
		service.Initialize()
		results := filePaths(service.FilterFiles("test@123", 0))
		if len(results) != 1 || results[0] != "test@123.txt" {
			t.Fatalf("results = %v", results)
		}
	})
}

func itoaTest(value int) string {
	if value == 0 {
		return "0"
	}
	digits := ""
	for value > 0 {
		digits = string(rune('0'+value%10)) + digits
		value /= 10
	}
	return digits
}
