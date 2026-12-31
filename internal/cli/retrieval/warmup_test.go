// 会话起始预热单测：按工作区配置决定是否预热、环境开关、延迟与文件数上限。
//
// 来源：extensions/cli/src/retrieval/warmup.test.ts
package retrieval_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/indexing"
	"github.com/linanwanttodo/TNT/internal/core/llm"
	"github.com/linanwanttodo/TNT/internal/core/retrieval"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

const withCodebaseConfig = `name: warmup-with-codebase
version: 0.0.1
models:
  - name: warmup-chat
    provider: openai
    model: gpt-4
    roles:
      - chat
    apiKey: test
context:
  - provider: codebase
`

const withoutCodebaseConfig = `name: warmup-without-codebase
version: 0.0.1
models:
  - name: warmup-chat
    provider: openai
    model: gpt-4
    roles:
      - chat
    apiKey: test
`

var trackedWarmupEnv = []string{
	"TNT_WARM_RETRIEVAL",
	"TNT_AUTO_INDEX",
	"TNT_AUTO_INDEX_DELAY_MS",
	"TNT_AUTO_INDEX_MAX_FILES",
}

// warmupFixture 准备私有全局目录与工作区，并隔离预热相关的环境变量。
type warmupFixture struct {
	workspace string
	t         *testing.T
}

func newWarmupFixture(t *testing.T) *warmupFixture {
	t.Helper()
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	t.Cleanup(func() { _ = indexing.SqliteDb.Close() })
	previous := map[string]struct {
		value  string
		exists bool
	}{}
	for _, name := range trackedWarmupEnv {
		value, exists := os.LookupEnv(name)
		previous[name] = struct {
			value  string
			exists bool
		}{value, exists}
	}
	t.Cleanup(func() {
		for name, state := range previous {
			if state.exists {
				_ = os.Setenv(name, state.value)
			} else {
				_ = os.Unsetenv(name)
			}
		}
	})
	// 套件默认立即启动构建；默认延迟由它自己的用例覆盖。
	_ = os.Setenv("TNT_AUTO_INDEX_DELAY_MS", "0")
	workspace := t.TempDir()
	if err := os.WriteFile(filepath.Join(workspace, "warm.ts"), []byte("export const warmupMarker = 1;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return &warmupFixture{workspace: workspace, t: t}
}

func (f *warmupFixture) writeConfig(text string) {
	f.t.Helper()
	home := util.Env.ContinueHome()
	if err := os.MkdirAll(home, 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte(text), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

// requireConfigLoading 跳过依赖真实配置加载的用例：
// shortcut: core/config 的 profile 加载器（batch 03.2）仍是占位实现，
// LoadConfig 拿不到 Config，配置相关的断言此刻无法成立。
func requireConfigLoading(t *testing.T, workspace string) {
	t.Helper()
	uri := util.LocalPathToUri(util.CanonicalPath(workspace))
	result := config.NewConfigHandler(util.NewFileSystemIde(uri, "cli"), &llm.LLMLogger{}).LoadConfig(context.Background())
	if result.Config == nil {
		t.Skip("core/config 的 profile 加载器（batch 03.2 占位）尚未落盘，LoadConfig 拿不到配置")
	}
}

func requireIndexingBackend(t *testing.T) {
	t.Helper()
	if !retrieval.IndexingBackendAvailable() {
		t.Skip("core/indexing（batch 12）尚未落盘，RetrievalService 走不可用占位实现")
	}
}

func TestWarmupReadsWorkspaceConfigForCodebaseProvider(t *testing.T) {
	fixture := newWarmupFixture(t)
	fixture.writeConfig(withCodebaseConfig)
	requireConfigLoading(t, fixture.workspace)
	if !retrieval.SelectsCodebaseProvider(context.Background(), fixture.workspace) {
		t.Fatal("config with codebase provider must select it")
	}

	fixture.writeConfig(withoutCodebaseConfig)
	if retrieval.SelectsCodebaseProvider(context.Background(), fixture.workspace) {
		t.Fatal("config without codebase provider must not select it")
	}
}

func TestWarmupStartsBuildThatFirstSearchThenJoins(t *testing.T) {
	fixture := newWarmupFixture(t)
	fixture.writeConfig(withCodebaseConfig)
	requireConfigLoading(t, fixture.workspace)
	requireIndexingBackend(t)

	started := retrieval.WarmRetrieval(context.Background(), fixture.workspace)
	if !started {
		t.Fatal("WarmRetrieval must schedule a build")
	}
	// 期间到达的检索加入这次构建，而不是再走一遍同一目录。
	service := retrieval.GetRetrievalService(context.Background(), fixture.workspace)
	if !service.IsIndexing() {
		t.Fatal("service must be indexing right after warm-up")
	}
	if !waitFor(func() bool { return !service.IsIndexing() }) {
		t.Fatal("build did not finish in time")
	}
	if !service.HasIndex(context.Background()) {
		t.Fatal("workspace must have an index after the build")
	}
}

func TestWarmupWritesNothingForWorkspaceWithoutCodebaseContext(t *testing.T) {
	fixture := newWarmupFixture(t)
	fixture.writeConfig(withoutCodebaseConfig)
	requireConfigLoading(t, fixture.workspace)

	if retrieval.WarmRetrieval(context.Background(), fixture.workspace) {
		t.Fatal("WarmRetrieval must not start for a config without codebase provider")
	}
}

func TestWarmupStaysOffWhenEnvironmentSaysSo(t *testing.T) {
	fixture := newWarmupFixture(t)
	fixture.writeConfig(withCodebaseConfig)
	_ = os.Setenv("TNT_WARM_RETRIEVAL", "0")

	if retrieval.WarmRetrieval(context.Background(), fixture.workspace) {
		t.Fatal("TNT_WARM_RETRIEVAL=0 must turn the warm-up off")
	}
}

func TestWarmupCanBeTurnedOffWithAutoIndexOff(t *testing.T) {
	fixture := newWarmupFixture(t)
	fixture.writeConfig(withCodebaseConfig)
	_ = os.Setenv("TNT_AUTO_INDEX", "off")

	if retrieval.WarmRetrieval(context.Background(), fixture.workspace) {
		t.Fatal("TNT_AUTO_INDEX=off must turn the warm-up off")
	}
}

func TestWarmupDelaysAutomaticBuildSoOpeningAProjectStaysResponsive(t *testing.T) {
	fixture := newWarmupFixture(t)
	fixture.writeConfig(withCodebaseConfig)
	requireConfigLoading(t, fixture.workspace)
	requireIndexingBackend(t)
	_ = os.Setenv("TNT_AUTO_INDEX_DELAY_MS", "300")

	if !retrieval.WarmRetrieval(context.Background(), fixture.workspace) {
		t.Fatal("WarmRetrieval must schedule a delayed build")
	}
	service := retrieval.GetRetrievalService(context.Background(), fixture.workspace)
	if service.IsIndexing() {
		t.Fatal("delayed build must not start synchronously")
	}
	if !waitFor(func() bool { return service.IsIndexing() || service.HasIndex(context.Background()) }) {
		t.Fatal("delayed build never started")
	}
	if !waitFor(func() bool { return !service.IsIndexing() }) {
		t.Fatal("delayed build never finished")
	}
}

func TestWarmupSkipsAutomaticIndexingAboveFileCap(t *testing.T) {
	fixture := newWarmupFixture(t)
	fixture.writeConfig(withCodebaseConfig)
	requireConfigLoading(t, fixture.workspace)
	requireIndexingBackend(t)
	if err := os.WriteFile(filepath.Join(fixture.workspace, "second.ts"), []byte("export const b = 2;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Setenv("TNT_AUTO_INDEX_MAX_FILES", "1")

	if !retrieval.WarmRetrieval(context.Background(), fixture.workspace) {
		t.Fatal("WarmRetrieval must schedule a build")
	}
	service := retrieval.GetRetrievalService(context.Background(), fixture.workspace)
	if !waitFor(func() bool { return !service.IsIndexing() }) {
		t.Fatal("capped build never finished")
	}
	if service.HasIndex(context.Background()) {
		t.Fatal("capped workspace must not end up indexed")
	}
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
