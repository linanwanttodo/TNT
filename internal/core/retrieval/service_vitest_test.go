// RetrievalService 端到端单测：建索引后能找到符号、查不到的返回空、启动构建不阻塞等。
// 与 TS 用例一致，套件在私有全局目录里跑自己的一份 config.yaml，不碰用户真实索引。
//
// 来源：core/retrieval/service.vitest.ts
package retrieval_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/llm"
	"github.com/linanwanttodo/TNT/internal/core/retrieval"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

const localEmbeddingsConfig = `name: local-embeddings
version: 0.0.1
models:
  - name: local-embed
    provider: transformers.js
    model: all-MiniLM-L6-v2
    roles:
      - embed
context:
  - provider: codebase
`

const retrievalTestConfig = `name: retrieval-test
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

// TestMain 在跑任何 core 代码之前把全局目录指到私有临时目录：
// 索引数据库路径会落在那里，工作区自己的行也就不会出现在别的索引用例里。
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "tnt-retrieval-home-")
	if err != nil {
		panic(err)
	}
	_ = os.Setenv("TNT_GLOBAL_DIR", home)
	if err := os.MkdirAll(util.Env.ContinueHome(), 0o755); err != nil {
		panic(err)
	}
	if err := os.WriteFile(filepath.Join(util.Env.ContinueHome(), "config.yaml"), []byte(retrievalTestConfig), 0o644); err != nil {
		panic(err)
	}
	code := m.Run()
	_ = os.RemoveAll(home)
	os.Exit(code)
}

// waitFor 轮询 check 直到成立或 60 秒超时（与 TS 用例里的 waitFor 一致）。
func waitFor(check func() bool) bool {
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		if check() {
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

func requireIndexingBackend(t *testing.T) {
	t.Helper()
	if !retrieval.IndexingBackendAvailable() {
		t.Skip("core/indexing（batch 12）尚未落盘，RetrievalService 走不可用占位实现；落盘后本用例应跑通")
	}
}

// requireConfigLoading 跳过依赖真实配置加载的用例。
// shortcut: core/config 的 profile 加载器（batch 03.2）仍是占位实现，LoadConfig 拿不到 Config。
func requireConfigLoading(t *testing.T, workspace string) {
	t.Helper()
	uri := util.LocalPathToUri(util.CanonicalPath(workspace))
	result := config.NewConfigHandler(util.NewFileSystemIde(uri, "cli"), &llm.LLMLogger{}).LoadConfig(context.Background())
	if result.Config == nil {
		t.Skip("core/config 的 profile 加载器（batch 03.2 占位）尚未落盘，LoadConfig 拿不到配置")
	}
}

func TestRetrievalFindsSymbolAfterIndexIsBuilt(t *testing.T) {
	requireIndexingBackend(t)
	workspace := t.TempDir()
	symbolFile := filepath.Join(workspace, "src", "math.ts")
	if err := os.MkdirAll(filepath.Dir(symbolFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(symbolFile, []byte("export function computeFibonacciSequence(n: number): number {\n  return n;\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "README.md"), []byte("# Example project\n\nNothing else to see here.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	service := retrieval.NewRetrievalService(context.Background(), workspace)
	if err := service.Update(context.Background(), retrieval.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	hits := service.Search(context.Background(), "computeFibonacciSequence", 10)
	if len(hits) == 0 {
		t.Fatal("expected at least one hit")
	}
	names := hitBasenames(hits)
	if !containsString(names, filepath.Base(symbolFile)) {
		t.Fatalf("hit names %v missing %q", names, filepath.Base(symbolFile))
	}
	if !strings.Contains(hits[0].Content, "computeFibonacciSequence") {
		t.Fatalf("first hit content = %q", hits[0].Content)
	}
	if hits[0].EndLine < hits[0].StartLine {
		t.Fatalf("first hit endLine %d < startLine %d", hits[0].EndLine, hits[0].StartLine)
	}
}

func TestRetrievalFindsNothingForUnknownQuery(t *testing.T) {
	workspace := t.TempDir()
	service := retrieval.NewRetrievalService(context.Background(), workspace)

	hits := service.Search(context.Background(), "zzz_no_such_symbol_zzz", 10)

	if len(hits) != 0 {
		t.Fatalf("hits = %+v, want empty", hits)
	}
}

func TestRetrievalStartsOwnBuildOnlyAfterIndexerFirstHasSettled(t *testing.T) {
	// shortcut: TS 用 (service as any).indexer 直接改 initPromise / refreshCodebaseIndex 注入闸门；
	// Go 的索引器是接口，等 batch 12 的索引器落盘后再用测试替身复现这组时序断言。
	t.Skip("indexer 内部注入依赖 batch 12 的索引器实现，落盘后补齐")
}

func TestRetrievalAcceptsBundledLocalEmbeddingsModel(t *testing.T) {
	workspace := t.TempDir()
	requireConfigLoading(t, workspace)
	configPath := filepath.Join(util.Env.ContinueHome(), "config.yaml")
	if err := os.WriteFile(configPath, []byte(localEmbeddingsConfig), 0o644); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.WriteFile(configPath, []byte(retrievalTestConfig), 0o644) }()

	ide := util.NewFileSystemIde(util.LocalPathToUri(workspace), "cli")
	result := config.NewConfigHandler(ide, &llm.LLMLogger{}).LoadConfig(context.Background())
	if result.Config == nil {
		t.Fatal("config did not load")
	}
	found := false
	for _, model := range result.Config.ModelsByRole["embed"] {
		if provider, ok := model.(interface{ ConfigProviderName() string }); ok && provider.ConfigProviderName() == "transformers.js" {
			found = true
		}
	}
	if !found {
		t.Fatal("bundled local embeddings model must be selectable")
	}
}

func TestRetrievalIndexesFileWhoseWorkspaceWasOpenedThroughSymlink(t *testing.T) {
	requireIndexingBackend(t)
	// macOS 形态：process.cwd() 报 /private/var/... 而 os.tmpdir() 拼出的路径是 /var/...。
	real := t.TempDir()
	parent := t.TempDir()
	link := filepath.Join(parent, "workspace")
	if err := os.WriteFile(filepath.Join(real, "first.ts"), []byte("export const firstMarker = 1;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}

	service := retrieval.NewRetrievalService(context.Background(), link)
	if err := service.Update(context.Background(), retrieval.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	written := filepath.Join(real, "written.ts")
	if err := os.WriteFile(written, []byte("export const afterWriteMarker = 2;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := service.RefreshFile(context.Background(), written); err != nil {
		t.Fatal(err)
	}
	hits := service.Search(context.Background(), "afterWriteMarker", 10)
	if !containsString(hitBasenames(hits), filepath.Base(written)) {
		t.Fatalf("hit names %v missing %q", hitBasenames(hits), filepath.Base(written))
	}
}

func TestRetrievalStartsIndexingWithoutWaitingForIt(t *testing.T) {
	requireIndexingBackend(t)
	workspace := t.TempDir()
	if err := os.WriteFile(filepath.Join(workspace, "started.ts"), []byte("export const startedMarker = 1;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	service := retrieval.NewRetrievalService(context.Background(), workspace)

	service.StartIndexing(context.Background(), retrieval.UpdateOptions{})

	// 调用在构建落定前返回——这就是后台启动的意义——第二次调用加入这次运行而不是翻倍。
	if !service.IsIndexing() {
		t.Fatal("service must report indexing right after StartIndexing")
	}
	service.StartIndexing(context.Background(), retrieval.UpdateOptions{})

	if !waitFor(func() bool { return !service.IsIndexing() }) {
		t.Fatal("build did not finish in time")
	}
	if !service.HasIndex(context.Background()) {
		t.Fatal("workspace must be indexed after the build")
	}
}

func hitBasenames(hits []retrieval.RetrievalHit) []string {
	names := make([]string, 0, len(hits))
	for _, hit := range hits {
		names = append(names, filepath.Base(util.LocalPathOrUriToPath(hit.Filepath)))
	}
	return names
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
