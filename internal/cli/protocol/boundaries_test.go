// 引擎与界面边界守卫：只有控制器与摘要器可以导入流式循环，界面不碰引擎循环，
// 引擎也不碰界面。TS 测试扫描 TS 源码的 import；Go 版扫描 Go 源码的 import。
//
// 来源：extensions/cli/src/protocol/boundaries.test.ts
package protocol

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func collectGoSourceFiles(t *testing.T, dir string, found *[]string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		full := filepath.Join(dir, entry.Name())
		if entry.IsDir() {
			switch entry.Name() {
			case "node_modules", "dist", "test-fixtures", "testdata":
				continue
			}
			collectGoSourceFiles(t, full, found)
			continue
		}
		name := entry.Name()
		if strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") {
			*found = append(*found, full)
		}
	}
}

func readSource(t *testing.T, file string) string {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestEngineAndSurfaceBoundaries(t *testing.T) {
	coreRoot := filepath.Join("..", "..", "core")
	cliRoot := filepath.Join("..", "..", "cli")
	var files []string
	collectGoSourceFiles(t, coreRoot, &files)
	collectGoSourceFiles(t, cliRoot, &files)

	rel := func(file string) string {
		for _, root := range []string{coreRoot, cliRoot} {
			if strings.HasPrefix(file, root+string(filepath.Separator)) {
				value, err := filepath.Rel(root, file)
				if err == nil {
					return filepath.ToSlash(value)
				}
			}
		}
		return filepath.ToSlash(file)
	}

	t.Run("lets only the controller and the summarizer import the stream loop", func(t *testing.T) {
		allowed := map[string]bool{
			"session/controller.go":           true,
			"stream/summarize_with_engine.go": true,
		}
		for _, file := range files {
			name := rel(file)
			if name == "stream/stream_chat_response.go" {
				continue // 定义自身，不是导入方
			}
			if !strings.Contains(readSource(t, file), "StreamChatResponse") {
				continue
			}
			if !allowed[name] {
				t.Errorf("unexpected importer of the stream loop: %s", name)
			}
		}
	})

	t.Run("keeps the UI out of the engine's loop module", func(t *testing.T) {
		for _, file := range files {
			name := rel(file)
			if !strings.HasPrefix(name, "ui/") {
				continue
			}
			if strings.Contains(readSource(t, file), "StreamChatResponse") {
				t.Errorf("UI file imports the stream loop: %s", name)
			}
		}
	})

	t.Run("keeps the engine out of the UI", func(t *testing.T) {
		for _, file := range files {
			name := rel(file)
			if !strings.HasPrefix(name, "stream/") && !strings.HasPrefix(name, "loop/") {
				continue
			}
			if strings.Contains(readSource(t, file), "\"/ui/") {
				t.Errorf("engine file imports the UI: %s", name)
			}
		}
	})
}
