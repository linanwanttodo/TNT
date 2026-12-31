// 本文件：模型目录的远程刷新、TTL 缓存与内置表降级。
// 用途：从模型目录服务拉取最新元数据写入本地缓存，查询时优先使用合并后的目录。
package llm_info

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// DefaultCatalogURL 是模型目录服务的默认地址。
const DefaultCatalogURL = "https://models.dev/api.json"

// DefaultCatalogTTL 是缓存的有效期。
const DefaultCatalogTTL = 24 * time.Hour

// CatalogCacheFile 是本地缓存文件名。
const CatalogCacheFile = "models-catalog.json"

// CatalogRefreshOptions 是刷新目录的可选参数。
type CatalogRefreshOptions struct {
	URL       string
	CachePath string
	TTL       time.Duration
	// Fetcher 可注入拉取实现；为空时使用 HTTP 客户端请求 URL。
	Fetcher func(ctx context.Context, url string) ([]byte, error)
	Now     func() time.Time
}

// CatalogRefreshResult 描述一次刷新的结果来源。
type CatalogRefreshResult struct {
	// Source 取值为 "cache"、"network" 或 "builtin"。
	Source    string
	Providers int
	FetchedAt time.Time
	// Fallback 表示远程与缓存都不可用，已退回内置表。
	Fallback bool
}

type catalogCache struct {
	FetchedAt int64           `json:"fetchedAt"`
	URL       string          `json:"url,omitempty"`
	Providers []ModelProvider `json:"providers"`
}

var (
	catalogMu       sync.RWMutex
	catalogOverlay  []ModelProvider
	catalogMerged   []ModelProvider
	catalogMergedOK bool
)

// CatalogCachePath 返回目录缓存文件路径。
func CatalogCachePath(home string) string {
	return filepath.Join(util.GlobalDir(home), CatalogCacheFile)
}

// SetCatalogProviders 用外部目录覆盖内置表（按 provider id 与模型名合并，保留内置的匹配规则）。
func SetCatalogProviders(providers []ModelProvider) {
	catalogMu.Lock()
	defer catalogMu.Unlock()
	catalogOverlay = cloneProviders(providers)
	catalogMergedOK = false
}

// ResetCatalog 丢弃已加载的外部目录，回到纯内置表。
func ResetCatalog() {
	SetCatalogProviders(nil)
}

func cloneProviders(in []ModelProvider) []ModelProvider {
	if len(in) == 0 {
		return nil
	}
	out := make([]ModelProvider, len(in))
	for i, p := range in {
		out[i] = p
		out[i].Models = append([]LlmInfo(nil), p.Models...)
	}
	return out
}

// activeProviders 返回内置表与外部目录合并后的提供商列表。
func activeProviders() []ModelProvider {
	catalogMu.RLock()
	if catalogMergedOK && catalogOverlay != nil {
		merged := catalogMerged
		catalogMu.RUnlock()
		return merged
	}
	overlay := catalogOverlay
	catalogMu.RUnlock()
	if len(overlay) == 0 {
		return AllModelProviders
	}
	merged := mergeProviders(AllModelProviders, overlay)
	catalogMu.Lock()
	catalogOverlay = overlay
	catalogMerged = merged
	catalogMergedOK = true
	catalogMu.Unlock()
	return merged
}

// mergeProviders 把目录条目并入内置表：同 provider 同模型时只补齐内置缺失字段。
func mergeProviders(builtin, catalog []ModelProvider) []ModelProvider {
	out := cloneProviders(builtin)
	index := make(map[string]int, len(out))
	for i := range out {
		index[out[i].ID] = i
	}
	for _, p := range catalog {
		at, ok := index[p.ID]
		if !ok {
			index[p.ID] = len(out)
			out = append(out, ModelProvider{ID: p.ID, DisplayName: p.DisplayName, Models: append([]LlmInfo(nil), p.Models...), ExtraParameters: p.ExtraParameters})
			continue
		}
		existing := &out[at]
		if existing.DisplayName == "" {
			existing.DisplayName = p.DisplayName
		}
		byModel := make(map[string]int, len(existing.Models))
		for i, m := range existing.Models {
			byModel[m.Model] = i
		}
		for _, m := range p.Models {
			if i, exists := byModel[m.Model]; exists {
				target := &existing.Models[i]
				if target.ContextLength == 0 {
					target.ContextLength = m.ContextLength
				}
				if target.MaxCompletionTokens == 0 {
					target.MaxCompletionTokens = m.MaxCompletionTokens
				}
				if target.DisplayName == "" {
					target.DisplayName = m.DisplayName
				}
				continue
			}
			existing.Models = append(existing.Models, m)
			byModel[m.Model] = len(existing.Models) - 1
		}
	}
	return out
}

// ParseCatalog 解析模型目录服务的 api.json，转换为按住处排序的提供商列表。
func ParseCatalog(raw []byte) ([]ModelProvider, error) {
	var root map[string]struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Models map[string]struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			DisplayName string `json:"displayName"`
			Limit       struct {
				Context int `json:"context"`
				Output  int `json:"output"`
			} `json:"limit"`
		} `json:"models"`
	}
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, err
	}
	providers := make([]ModelProvider, 0, len(root))
	for key, entry := range root {
		id := entry.ID
		if id == "" {
			id = key
		}
		provider := ModelProvider{ID: id, DisplayName: entry.Name}
		if provider.DisplayName == "" {
			provider.DisplayName = id
		}
		for modelKey, model := range entry.Models {
			modelID := model.ID
			if modelID == "" {
				modelID = modelKey
			}
			display := model.DisplayName
			if display == "" {
				display = model.Name
			}
			if display == "" {
				display = modelID
			}
			provider.Models = append(provider.Models, LlmInfo{
				Model:               modelID,
				DisplayName:         display,
				ContextLength:       model.Limit.Context,
				MaxCompletionTokens: model.Limit.Output,
			})
		}
		sort.Slice(provider.Models, func(i, j int) bool { return provider.Models[i].Model < provider.Models[j].Model })
		if len(provider.Models) == 0 {
			continue
		}
		providers = append(providers, provider)
	}
	if len(providers) == 0 {
		return nil, errors.New("模型目录为空")
	}
	sort.Slice(providers, func(i, j int) bool { return providers[i].ID < providers[j].ID })
	return providers, nil
}

func readCatalogCache(path string) (catalogCache, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return catalogCache{}, false
	}
	var cached catalogCache
	if err := json.Unmarshal(raw, &cached); err != nil || len(cached.Providers) == 0 {
		return catalogCache{}, false
	}
	return cached, true
}

func fetchCatalogBytes(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, errors.New("模型目录请求失败: " + resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 8<<20))
}

// RefreshCatalog 刷新模型目录：TTL 内直接用缓存，过期则联网拉取；
// 联网失败时退回旧缓存，缓存也没有时降级到内置表（不返回错误）。
func RefreshCatalog(ctx context.Context, options CatalogRefreshOptions) (CatalogRefreshResult, error) {
	url := strings.TrimSpace(options.URL)
	if url == "" {
		url = DefaultCatalogURL
	}
	cachePath := options.CachePath
	if cachePath == "" {
		cachePath = CatalogCachePath("")
	}
	ttl := options.TTL
	if ttl <= 0 {
		ttl = DefaultCatalogTTL
	}
	now := time.Now
	if options.Now != nil {
		now = options.Now
	}
	fetcher := options.Fetcher
	if fetcher == nil {
		fetcher = fetchCatalogBytes
	}

	cached, hasCache := readCatalogCache(cachePath)
	if hasCache {
		fetchedAt := time.UnixMilli(cached.FetchedAt)
		if now().Sub(fetchedAt) < ttl {
			SetCatalogProviders(cached.Providers)
			return CatalogRefreshResult{Source: "cache", Providers: len(cached.Providers), FetchedAt: fetchedAt}, nil
		}
	}

	raw, err := fetcher(ctx, url)
	if err == nil {
		var providers []ModelProvider
		providers, err = ParseCatalog(raw)
		if err == nil {
			fetchedAt := now()
			cache := catalogCache{FetchedAt: fetchedAt.UnixMilli(), URL: url, Providers: providers}
			if encoded, marshalErr := json.Marshal(cache); marshalErr == nil {
				if mkErr := os.MkdirAll(filepath.Dir(cachePath), 0o755); mkErr == nil {
					_ = util.WriteFileAtomically(cachePath, string(encoded))
				}
			}
			SetCatalogProviders(providers)
			return CatalogRefreshResult{Source: "network", Providers: len(providers), FetchedAt: fetchedAt}, nil
		}
	}
	if hasCache {
		SetCatalogProviders(cached.Providers)
		return CatalogRefreshResult{Source: "cache", Providers: len(cached.Providers), FetchedAt: time.UnixMilli(cached.FetchedAt)}, nil
	}
	ResetCatalog()
	return CatalogRefreshResult{Source: "builtin", Providers: len(AllModelProviders), Fallback: true}, nil
}

// LoadCachedCatalog 只读取本地缓存并应用（不联网）；缓存缺失或损坏时不改变当前目录。
func LoadCachedCatalog(cachePath string) bool {
	if cachePath == "" {
		cachePath = CatalogCachePath("")
	}
	cached, ok := readCatalogCache(cachePath)
	if !ok {
		return false
	}
	SetCatalogProviders(cached.Providers)
	return true
}
