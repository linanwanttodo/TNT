// 插件安装次数：来自官方 Claude Code 市场仓库 stats 分支的静态 JSON，
// 每天最多抓取一次并本地缓存；网络不可用只影响按名称排序，不阻塞插件发现。
//
// 来源：core/plugins/installCounts.ts
package plugins

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

const (
	installCountsURL       = "https://raw.githubusercontent.com/anthropics/claude-plugins-official/refs/heads/stats/stats/plugin-installs.json"
	installCountsTTL       = 24 * time.Hour
	installCountsCacheFile = "install-counts-cache.json"
)

type installCountsCacheEntry struct {
	Plugin         string  `json:"plugin"`
	UniqueInstalls float64 `json:"unique_installs"`
}

type installCountsCache struct {
	FetchedAt string                    `json:"fetchedAt"`
	Counts    []installCountsCacheEntry `json:"counts"`
}

func installCountsCachePath() string {
	return filepath.Join(GetPluginsDirectory(), installCountsCacheFile)
}

func readInstallCountsCache() map[string]float64 {
	raw, err := os.ReadFile(installCountsCachePath())
	if err != nil {
		return nil
	}
	parsedAny, err := util.ParseJSONWithLimits[any](string(raw), util.JsonParseLimits{})
	if err != nil {
		return nil
	}
	parsed, ok := parsedAny.(map[string]any)
	if !ok {
		return nil
	}
	fetchedAt, ok := parsed["fetchedAt"].(string)
	if !ok {
		return nil
	}
	counts, ok := parsed["counts"].([]any)
	if !ok {
		return nil
	}
	if parsedTime, err := time.Parse(time.RFC3339, fetchedAt); err == nil && time.Since(parsedTime) > installCountsTTL {
		return nil
	}
	result := make(map[string]float64, len(counts))
	for _, item := range counts {
		record, ok := item.(map[string]any)
		if !ok {
			continue
		}
		plugin, okPlugin := record["plugin"].(string)
		installs, okInstalls := record["unique_installs"].(float64)
		if okPlugin && okInstalls {
			result[plugin] = installs
		}
	}
	return result
}

func writeInstallCountsCache(counts []installCountsCacheEntry) {
	file := installCountsCachePath()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return
	}
	payload := installCountsCache{
		FetchedAt: time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
		Counts:    counts,
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return
	}
	// 缓存写失败只意味着下次会话多抓一次。
	_ = os.WriteFile(file, encoded, 0o644)
}

// GetInstallCounts 返回插件名到安装次数的映射；无缓存时尝试抓取，失败返回空表。
func GetInstallCounts() map[string]float64 {
	if cached := readInstallCountsCache(); cached != nil {
		return cached
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, installCountsURL, nil)
	if err != nil {
		return map[string]float64{}
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return map[string]float64{}
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return map[string]float64{}
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, util.DefaultMaxJSONBytes+1))
	if err != nil {
		return map[string]float64{}
	}
	parsed, err := util.ParseJSONWithLimits[any](string(body), util.JsonParseLimits{})
	if err != nil {
		return map[string]float64{}
	}
	record, ok := parsed.(map[string]any)
	if !ok {
		return map[string]float64{}
	}
	rawPlugins, _ := record["plugins"].([]any)
	counts := make([]installCountsCacheEntry, 0, len(rawPlugins))
	for _, item := range rawPlugins {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		plugin, okPlugin := entry["plugin"].(string)
		installs, okInstalls := entry["unique_installs"].(float64)
		if okPlugin && okInstalls {
			counts = append(counts, installCountsCacheEntry{Plugin: plugin, UniqueInstalls: installs})
		}
	}
	result := make(map[string]float64, len(counts))
	for _, entry := range counts {
		result[entry.Plugin] = entry.UniqueInstalls
	}
	writeInstallCountsCache(counts)
	return result
}

// FormatInstallCount 把安装次数格式化为 1.2K / 3.4M 的紧凑文本。
func FormatInstallCount(count float64) string {
	if count < 1000 {
		return strconv.FormatFloat(count, 'f', -1, 64)
	}
	format := func(value float64, suffix string) string {
		text := strconv.FormatFloat(value, 'f', 1, 64)
		if strings.HasSuffix(text, ".0") {
			text = text[:len(text)-2]
		}
		return text + suffix
	}
	if count < 1_000_000 {
		return format(count/1000, "K")
	}
	return format(count/1_000_000, "M")
}
