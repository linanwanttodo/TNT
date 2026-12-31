// /index 命令测试：未知子命令、无索引状态、后台构建启动与落地、embeddings 模型选择。
// 测试自带独立的全局目录与临时工作区，不碰真实的 ~/.tnt。
//
// 来源：extensions/cli/src/ui/commands/handlers/codebaseIndex.test.ts
package handlers

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/indexing"
	"github.com/linanwanttodo/TNT/internal/core/retrieval"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

const codebaseIndexConfig = `name: index-command-test
version: 0.0.1
models:
  - name: test-chat
    provider: openai
    model: gpt-4
    roles:
      - chat
    apiKey: test
context:
  - provider: codebase
`

const codebaseIndexEmbeddingsConfig = `name: embeddings-test
version: 0.0.1
models:
  - name: first-embed
    provider: transformers.js
    model: all-MiniLM-L6-v2
    roles:
      - embed
  - name: second-embed
    provider: transformers.js
    model: bge-small-en
    roles:
      - embed
context:
  - provider: codebase
`

func TestHandleIndex(t *testing.T) {
	globalDir := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", globalDir)
	t.Setenv("HOME", globalDir)
	t.Setenv("USERPROFILE", globalDir)
	previousLocale := i18n.GetLocale()
	t.Cleanup(func() { i18n.SetLocale(previousLocale) })
	// 改配置会触发后台重建：等它在飞结束再关连接、删临时目录，
	// 否则 Windows 上 sqlite 句柄/新建的索引文件会撞上目录清理。
	t.Cleanup(func() {
		service := retrieval.GetRetrievalService(context.Background(), "")
		deadline := time.Now().Add(30 * time.Second)
		for time.Now().Before(deadline) && service.IsIndexing() {
			time.Sleep(50 * time.Millisecond)
		}
		_ = indexing.SqliteDb.Close()
	})

	workspace := t.TempDir()
	if err := os.MkdirAll(filepath.Join(workspace, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "src", "first.ts"),
		[]byte("export const commandMarker = 1;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(util.Env.ContinueHome(), "config.yaml")
	if err := os.WriteFile(configPath, []byte(codebaseIndexConfig), 0o644); err != nil {
		t.Fatal(err)
	}
	originalCwd, _ := os.Getwd()
	t.Cleanup(func() { _ = os.Chdir(originalCwd) })

	t.Run("refuses an unknown subcommand", func(t *testing.T) {
		result := HandleIndex([]string{"wat"})
		if !strings.Contains(result.Output, "/index [status]") {
			t.Fatalf("unexpected output: %q", result.Output)
		}
	})

	t.Run("reports that no index exists yet", func(t *testing.T) {
		result := HandleIndex([]string{"status"})
		if !strings.Contains(result.Output, "No codebase index") {
			t.Fatalf("unexpected output: %q", result.Output)
		}
	})

	t.Run("starts the build and reports progress until it lands", func(t *testing.T) {
		if err := os.Chdir(workspace); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chdir(originalCwd) })
		started := HandleIndex(nil)
		if !strings.Contains(started.Output, "background") {
			t.Fatalf("unexpected start output: %q", started.Output)
		}
		running := HandleIndex([]string{"status"})
		if strings.Contains(running.Output, "No codebase index") ||
			strings.Contains(running.Output, "还没有代码库索引") {
			t.Fatalf("status should report live build: %q", running.Output)
		}
		service := retrieval.GetRetrievalService(context.Background(), "")
		deadline := time.Now().Add(60 * time.Second)
		landed := false
		for time.Now().Before(deadline) {
			status := HandleIndex([]string{"status"})
			// 进度先报 done，构建协程还要收尾（写索引锁/关闭定时器）；
			// 等它真正退出再进清理，否则 Windows 上临时目录仍被 sqlite 句柄占着。
			if (strings.Contains(status.Output, "full text only") || strings.Contains(status.Output, "is built")) && !service.IsIndexing() {
				landed = true
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if !landed {
			t.Fatal("index build did not land in time")
		}
		finalOutput := HandleIndex([]string{"status"}).Output
		if !strings.Contains(finalOutput, "full text only") || !strings.Contains(finalOutput, "transformers.js") {
			t.Fatalf("unexpected final output: %q", finalOutput)
		}
	})

	t.Run("answers in the active locale", func(t *testing.T) {
		i18n.SetLocale(i18n.LocaleZhCN)
		t.Cleanup(func() { i18n.SetLocale(previousLocale) })
		result := HandleIndex([]string{"status"})
		if !strings.Contains(result.Output, "代码库索引") && !strings.Contains(result.Output, "正在索引") {
			t.Fatalf("unexpected localized output: %q", result.Output)
		}
	})

	t.Run("explains when no embeddings model is configured", func(t *testing.T) {
		result := HandleIndex([]string{"embed"})
		if !strings.Contains(result.Output, "No embeddings model") {
			t.Fatalf("unexpected output: %q", result.Output)
		}
	})

	t.Run("lists embeddings models and applies the chosen one", func(t *testing.T) {
		if err := os.WriteFile(configPath, []byte(codebaseIndexEmbeddingsConfig), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.WriteFile(configPath, []byte(codebaseIndexConfig), 0o644) })
		listed := HandleIndex([]string{"embed"})
		if !strings.Contains(listed.Output, "first-embed") || !strings.Contains(listed.Output, "second-embed") {
			t.Fatalf("unexpected list output: %q", listed.Output)
		}
		selected := HandleIndex([]string{"embed", "second-embed"})
		if !strings.Contains(selected.Output, "second-embed") {
			t.Fatalf("unexpected select output: %q", selected.Output)
		}
		fresh := retrieval.NewRetrievalService(context.Background(), workspace)
		current := fresh.SelectedEmbeddingModel(context.Background())
		if current == nil || *current != "second-embed" {
			t.Fatalf("selected embedding model = %v", current)
		}
	})

	t.Run("refuses an embeddings model that is not configured", func(t *testing.T) {
		if err := os.WriteFile(configPath, []byte(codebaseIndexEmbeddingsConfig), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.WriteFile(configPath, []byte(codebaseIndexConfig), 0o644) })
		result := HandleIndex([]string{"embed", "missing-embed"})
		if !strings.Contains(result.Output, "No embeddings model named") {
			t.Fatalf("unexpected output: %q", result.Output)
		}
	})
}
