// 索引与缓存两个无限增长目录的硬上限：默认值保守，可在 settings.json 或
// TNT_INDEX_MAX_BYTES / TNT_CACHE_MAX_BYTES 调整。
// 来源：core/storage/limits.ts
package storage

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// DefaultIndexMaxBytes / DefaultCacheMaxBytes 是默认上限（512 MiB）。
const (
	DefaultIndexMaxBytes int64 = 512 * 1024 * 1024
	DefaultCacheMaxBytes int64 = 512 * 1024 * 1024
)

// StorageLimits 是两个上限。
type StorageLimits struct {
	IndexMaxBytes int64 `json:"indexMaxBytes"`
	CacheMaxBytes int64 `json:"cacheMaxBytes"`
}

// StorageLimitSource 是上限来源。
type StorageLimitSource string

const (
	LimitSourceEnv      StorageLimitSource = "env"
	LimitSourceSettings StorageLimitSource = "settings"
	LimitSourceDefault  StorageLimitSource = "default"
)

// ResolvedStorageLimits 是解析后的上限、来源与错误。
type ResolvedStorageLimits struct {
	Limits  StorageLimits `json:"limits"`
	Sources struct {
		Index StorageLimitSource `json:"index"`
		Cache StorageLimitSource `json:"cache"`
	} `json:"sources"`
	Errors []string `json:"errors"`
}

var byteSizePattern = regexp.MustCompile(`(?i)^(\d+(?:\.\d+)?)\s*(b|kib|kb|mib|mb|gib|gb)?$`)

// ParseByteSize 解析正字节数（数字或 "2gb" 之类的字符串）；无效返回 nil。
func ParseByteSize(value any) *int64 {
	switch typed := value.(type) {
	case float64:
		if !math.IsNaN(typed) && !math.IsInf(typed, 0) && typed > 0 {
			bytes := int64(math.Floor(typed))
			return &bytes
		}
	case int:
		if typed > 0 {
			bytes := int64(typed)
			return &bytes
		}
	case int64:
		if typed > 0 {
			bytes := typed
			return &bytes
		}
	case json.Number:
		if parsed, err := typed.Float64(); err == nil && parsed > 0 {
			bytes := int64(math.Floor(parsed))
			return &bytes
		}
	case string:
		trimmed := strings.TrimSpace(typed)
		if trimmed == "" {
			return nil
		}
		match := byteSizePattern.FindStringSubmatch(trimmed)
		if match == nil {
			return nil
		}
		amount, err := strconv.ParseFloat(match[1], 64)
		if err != nil {
			return nil
		}
		unit := strings.ToLower(match[2])
		if unit == "" {
			unit = "b"
		}
		factor := float64(1)
		switch unit {
		case "kib", "kb":
			factor = 1024
		case "mib", "mb":
			factor = 1024 * 1024
		case "gib", "gb":
			factor = 1024 * 1024 * 1024
		}
		bytes := int64(math.Floor(amount * factor))
		if bytes > 0 {
			return &bytes
		}
	}
	return nil
}

func readStorageSettings(root string) (any, any) {
	data, err := os.ReadFile(filepath.Join(root, "settings.json"))
	if err != nil {
		return nil, nil
	}
	var parsed map[string]any
	if err := json.Unmarshal(data, &parsed); err != nil || parsed == nil {
		return nil, nil
	}
	if nested, ok := parsed["storage"].(map[string]any); ok {
		return nested["indexMaxBytes"], nested["cacheMaxBytes"]
	}
	return parsed["storage.indexMaxBytes"], parsed["storage.cacheMaxBytes"]
}

// envValue：显式传入的 env 优先；未传（nil）时回退进程环境，对应 TS 的 process.env。
func envValue(env map[string]string, name string) (string, bool) {
	if env == nil {
		return os.LookupEnv(name)
	}
	value, ok := env[name]
	return value, ok
}

// ResolveStorageLimits 解析上限：环境变量 > settings > 默认。
func ResolveStorageLimits(root string, env map[string]string) ResolvedStorageLimits {
	errorsList := []string{}
	indexSetting, cacheSetting := readStorageSettings(root)
	resolveOne := func(envName string, settingValue any, settingName string, fallback int64) (int64, StorageLimitSource) {
		if raw, ok := envValue(env, envName); ok && strings.TrimSpace(raw) != "" {
			if bytes := ParseByteSize(raw); bytes != nil {
				return *bytes, LimitSourceEnv
			}
			quoted, _ := json.Marshal(raw)
			errorsList = append(errorsList, envName+"="+string(quoted)+" is not a positive byte size; using the configured default")
		}
		if settingValue != nil {
			if bytes := ParseByteSize(settingValue); bytes != nil {
				return *bytes, LimitSourceSettings
			}
			quoted, _ := json.Marshal(settingValue)
			errorsList = append(errorsList, "storage."+settingName+"="+string(quoted)+" is not a positive byte size; using the default")
		}
		return fallback, LimitSourceDefault
	}
	indexBytes, indexSource := resolveOne("TNT_INDEX_MAX_BYTES", indexSetting, "indexMaxBytes", DefaultIndexMaxBytes)
	cacheBytes, cacheSource := resolveOne("TNT_CACHE_MAX_BYTES", cacheSetting, "cacheMaxBytes", DefaultCacheMaxBytes)
	result := ResolvedStorageLimits{
		Limits: StorageLimits{IndexMaxBytes: indexBytes, CacheMaxBytes: cacheBytes},
		Errors: errorsList,
	}
	result.Sources.Index = indexSource
	result.Sources.Cache = cacheSource
	return result
}
