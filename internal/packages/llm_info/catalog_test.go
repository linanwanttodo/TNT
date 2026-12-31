// 本文件：模型目录刷新、TTL 缓存与内置表降级的测试。
package llm_info

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const sampleCatalog = `{
  "acme": {
    "id": "acme",
    "name": "Acme",
    "models": {
      "acme-small": {"id": "acme-small", "name": "Acme Small", "limit": {"context": 64000, "output": 8000}},
      "acme-big": {"id": "acme-big", "name": "Acme Big", "limit": {"context": 300000, "output": 32000}}
    }
  }
}`

func TestParseCatalog(t *testing.T) {
	providers, err := ParseCatalog([]byte(sampleCatalog))
	if err != nil {
		t.Fatal(err)
	}
	if len(providers) != 1 || providers[0].ID != "acme" || providers[0].DisplayName != "Acme" {
		t.Fatalf("providers = %+v", providers)
	}
	if len(providers[0].Models) != 2 {
		t.Fatalf("models = %+v", providers[0].Models)
	}
	first := providers[0].Models[0]
	if first.Model != "acme-big" || first.ContextLength != 300000 || first.MaxCompletionTokens != 32000 {
		t.Fatalf("model = %+v", first)
	}
	if _, err := ParseCatalog([]byte(`{}`)); err == nil {
		t.Fatal("空目录应报错")
	}
}

func TestRefreshCatalogNetworkThenTTLCache(t *testing.T) {
	t.Cleanup(ResetCatalog)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_, _ = w.Write([]byte(sampleCatalog))
	}))
	defer server.Close()

	cachePath := filepath.Join(t.TempDir(), "models-catalog.json")
	now := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	options := CatalogRefreshOptions{
		URL:       server.URL,
		CachePath: cachePath,
		TTL:       time.Hour,
		Now:       func() time.Time { return now },
	}
	result, err := RefreshCatalog(context.Background(), options)
	if err != nil {
		t.Fatal(err)
	}
	if result.Source != "network" || result.Providers != 1 || result.Fallback {
		t.Fatalf("result = %+v", result)
	}
	if calls != 1 {
		t.Fatalf("calls = %d", calls)
	}
	if _, err := os.Stat(cachePath); err != nil {
		t.Fatalf("缓存未写入: %v", err)
	}
	info := FindLlmInfo("acme-big")
	if info == nil || info.ContextLength != 300000 || info.Provider != "acme" {
		t.Fatalf("目录未生效: %+v", info)
	}

	// TTL 内不再联网，也不需要提供 fetcher。
	now = now.Add(30 * time.Minute)
	options.Fetcher = func(ctx context.Context, url string) ([]byte, error) {
		t.Fatal("TTL 内不应联网")
		return nil, nil
	}
	result, err = RefreshCatalog(context.Background(), options)
	if err != nil {
		t.Fatal(err)
	}
	if result.Source != "cache" || calls != 1 {
		t.Fatalf("TTL 命中失败: %+v, calls=%d", result, calls)
	}
}

func TestRefreshCatalogFailureFallsBackToStaleCacheThenBuiltin(t *testing.T) {
	t.Cleanup(ResetCatalog)
	cachePath := filepath.Join(t.TempDir(), "models-catalog.json")
	now := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	base := CatalogRefreshOptions{
		URL:       "http://invalid.example",
		CachePath: cachePath,
		TTL:       time.Hour,
		Now:       func() time.Time { return now },
	}
	if _, err := RefreshCatalog(context.Background(), CatalogRefreshOptions{
		URL:       base.URL,
		CachePath: cachePath,
		TTL:       time.Hour,
		Now:       base.Now,
		Fetcher: func(ctx context.Context, url string) ([]byte, error) {
			return []byte(sampleCatalog), nil
		},
	}); err != nil {
		t.Fatal(err)
	}

	// 缓存过期且联网失败 → 继续用旧缓存。
	now = now.Add(2 * time.Hour)
	base.Fetcher = func(ctx context.Context, url string) ([]byte, error) {
		return nil, errors.New("offline")
	}
	result, err := RefreshCatalog(context.Background(), base)
	if err != nil {
		t.Fatal(err)
	}
	if result.Source != "cache" || result.Fallback {
		t.Fatalf("应退回旧缓存: %+v", result)
	}
	if info := FindLlmInfo("acme-small"); info == nil || info.ContextLength != 64000 {
		t.Fatalf("旧缓存未生效: %+v", info)
	}

	// 缓存损坏且联网失败 → 降级到内置表。
	if err := os.WriteFile(cachePath, []byte("not-json"), 0o644); err != nil {
		t.Fatal(err)
	}
	result, err = RefreshCatalog(context.Background(), base)
	if err != nil {
		t.Fatal(err)
	}
	if result.Source != "builtin" || !result.Fallback {
		t.Fatalf("应降级内置表: %+v", result)
	}
	if info := FindLlmInfo("gpt-4o"); info == nil || info.ContextLength != 128000 {
		t.Fatalf("内置表不可用: %+v", info)
	}
	if info := FindLlmInfo("acme-big"); info != nil {
		t.Fatalf("降级后不应保留外部目录: %+v", info)
	}
}

func TestLoadCachedCatalog(t *testing.T) {
	t.Cleanup(ResetCatalog)
	cachePath := filepath.Join(t.TempDir(), "models-catalog.json")
	if LoadCachedCatalog(cachePath) {
		t.Fatal("不存在的缓存不应加载成功")
	}
	if err := os.MkdirAll(filepath.Dir(cachePath), 0o755); err != nil {
		t.Fatal(err)
	}
	cache := `{"fetchedAt": 1000, "providers": [{"id":"local","displayName":"Local","models":[{"model":"local-1","contextLength":4096}]}]}`
	if err := os.WriteFile(cachePath, []byte(cache), 0o644); err != nil {
		t.Fatal(err)
	}
	if !LoadCachedCatalog(cachePath) {
		t.Fatal("缓存应加载成功")
	}
	info := FindLlmInfo("local-1", "local")
	if info == nil || info.ContextLength != 4096 || info.Provider != "local" {
		t.Fatalf("本地缓存目录未生效: %+v", info)
	}
}
