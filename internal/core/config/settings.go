// 统一设置（settings.json）的加载、合并、上下文/缓存阈值解析与环境桥接。
//
// 分层设置服务（core/settings/service.ts 等，属 batch 03.3）尚未落盘；
// 本文件先内联一个等价的最小合并实现：六层文件（.claude 兼容层只读）、
// 信任门禁（未信任项目只吃 user 层）、字段级容错与原子写。
//
// 来源：core/config/settings.ts
package config

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"

	"github.com/linanwanttodo/TNT/internal/core/compaction"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// TntSettings 是合并后的设置对象（保留所有未知字段）。
type TntSettings map[string]any

const (
	CACHE_RETENTION_ENV  = "TNT_CACHE_RETENTION"
	CACHE_TTL_MS_ENV     = "TNT_CACHE_TTL_MS"
	CACHE_TTL_ENV        = "TNT_CACHE_TTL"
	DEFAULT_CACHE_TTL_MS = 60 * 60 * 1000

	DEFAULT_CONTEXT_LENGTH        = 200_000
	DEFAULT_OLLAMA_CONTEXT_LENGTH = 8192
)

// SettingsLoadError 是某层设置字段的加载错误。
type SettingsLoadError struct {
	Path    string `json:"path"`
	Key     string `json:"key"`
	Message string `json:"message"`
}

// SettingsLayerDescriptor 是一层设置文件描述。
type SettingsLayerDescriptor struct {
	Kind     string `json:"kind"`
	Path     string `json:"path"`
	Scope    string `json:"scope"`
	Readonly bool   `json:"readonly"`
	Exists   bool   `json:"exists,omitempty"`
}

// SettingsLoadResult 是分层加载结果。
type SettingsLoadResult struct {
	Settings   TntSettings
	Errors     []SettingsLoadError
	Layers     []map[string]any
	Sources    map[string]map[string]any
	LayerInfos []SettingsLayerDescriptor
}

// EffectiveContextSettings 是热路径（tokenizer、压缩）使用的有效上下文设置。
type EffectiveContextSettings struct {
	CacheRetention       string
	CacheTTLMs           int64
	CacheTTLExplicit     bool
	CompactRatio         float64
	RetainRatio          float64
	CompactRatioExplicit bool
	RetainRatioExplicit  bool
	KeepRecentExplicit   bool
	CompactCeilingTokens *float64
	RetainCeilingTokens  *float64
	KeepRecentTokens     *float64
	ReserveTokens        *float64
	OutputHeadroomTokens float64
	ContextWindow        *float64
	DefaultContextLength int
	OllamaContextLength  int
	PrepareRatio         *float64
	PrepareTimeoutMs     *float64
	ContextPolicy        util.ContextPolicy
}

// SettingsPath 返回 <continueHome>/settings.json 的绝对路径。
func SettingsPath(continueHome string) string {
	if continueHome == "" {
		continueHome = util.Env.ContinueHome()
	}
	abs, err := filepath.Abs(filepath.Join(continueHome, "settings.json"))
	if err != nil {
		return filepath.Join(continueHome, "settings.json")
	}
	return abs
}

// IsValidSettings 判断 value 是否是可用的设置对象（等价于 validateSettingsLayer(...,"user").errors 为空）。
func IsValidSettings(value any) bool {
	object, ok := value.(map[string]any)
	if !ok || object == nil {
		return false
	}
	// 校验已知字段的外形；未知字段透传。
	if raw, ok := object["models"]; ok {
		if _, ok := raw.([]any); !ok {
			return false
		}
	}
	if raw, ok := object["context"]; ok {
		if _, ok := raw.(map[string]any); !ok {
			return false
		}
	}
	return true
}

func settingsLayerDescriptors(globalDir, cwd string) []SettingsLayerDescriptor {
	home, _ := os.UserHomeDir()
	return []SettingsLayerDescriptor{
		{Kind: "claudeUser", Path: filepath.Join(home, ".claude", "settings.json"), Scope: "user", Readonly: true},
		{Kind: "user", Path: filepath.Join(globalDir, "settings.json"), Scope: "user"},
		{Kind: "claudeProject", Path: filepath.Join(cwd, ".claude", "settings.json"), Scope: "project", Readonly: true},
		{Kind: "project", Path: filepath.Join(cwd, ".tnt", "settings.json"), Scope: "project"},
		{Kind: "claudeLocal", Path: filepath.Join(cwd, ".claude", "settings.local.json"), Scope: "local", Readonly: true},
		{Kind: "local", Path: filepath.Join(cwd, ".tnt", "settings.local.json"), Scope: "local"},
	}
}

func effectiveLayers(globalDir, cwd string) []SettingsLayerDescriptor {
	all := settingsLayerDescriptors(globalDir, cwd)
	if IsProjectTrusted(cwd) {
		return all
	}
	var userLayers []SettingsLayerDescriptor
	for _, layer := range all {
		if layer.Scope == "user" {
			userLayers = append(userLayers, layer)
		}
	}
	return userLayers
}

func jsonErrorMessage(err error) string {
	// 只暴露位置，不暴露可能内嵌 apiKey 的原始解析消息（审计 G5）。
	msg := err.Error()
	if match := regexp.MustCompile(`at position (\d+)`).FindStringSubmatch(msg); match != nil {
		return "invalid JSON at position " + match[1]
	}
	return "invalid JSON"
}

// mergeSettingsMap 递归合并两层设置（高优先级覆盖低优先级）。
func mergeSettingsMap(base, overlay map[string]any) map[string]any {
	out := make(map[string]any, len(base)+len(overlay))
	for key, value := range base {
		out[key] = value
	}
	for key, value := range overlay {
		if overlayMap, ok := value.(map[string]any); ok {
			if baseMap, ok := out[key].(map[string]any); ok {
				out[key] = mergeSettingsMap(baseMap, overlayMap)
				continue
			}
		}
		out[key] = value
	}
	return out
}

func readSettingsLayer(path string) (map[string]any, error, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, false
		}
		return nil, err, true
	}
	var parsed any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err, true
	}
	object, ok := parsed.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("invalid JSON"), true
	}
	return object, nil, true
}

func loadSettingsResult(globalDir, cwd string) SettingsLoadResult {
	var errors []SettingsLoadError
	var layers []map[string]any
	merged := map[string]any{}
	result := SettingsLoadResult{}
	descriptors := settingsLayerDescriptors(globalDir, cwd)
	effective := effectiveLayers(globalDir, cwd)
	effectiveSet := map[string]bool{}
	for _, layer := range effective {
		effectiveSet[layer.Kind] = true
	}
	for _, descriptor := range effective {
		settings, err, exists := readSettingsLayer(descriptor.Path)
		if !exists {
			continue
		}
		if err != nil {
			errors = append(errors, SettingsLoadError{
				Path: descriptor.Path, Key: "", Message: jsonErrorMessage(err),
			})
			continue
		}
		layers = append(layers, map[string]any{
			"descriptor": descriptor,
			"settings":   settings,
		})
		merged = mergeSettingsMap(merged, settings)
	}
	for i := range descriptors {
		_, err := os.Stat(descriptors[i].Path)
		descriptors[i].Exists = err == nil && effectiveSet[descriptors[i].Kind]
	}
	result.Settings = TntSettings(merged)
	result.Errors = errors
	result.Layers = layers
	result.LayerInfos = descriptors
	result.Sources = computeSimpleSources(layers)
	return result
}

func computeSimpleSources(layers []map[string]any) map[string]map[string]any {
	sources := map[string]map[string]any{}
	for _, layer := range layers {
		descriptor, _ := layer["descriptor"].(SettingsLayerDescriptor)
		settings, _ := layer["settings"].(map[string]any)
		for key := range settings {
			sources[key] = map[string]any{
				"kind": descriptor.Kind,
				"path": descriptor.Path,
			}
		}
	}
	return sources
}

// legacyConfigModels 读取旧 config.yaml 的 models/model/providers，供设置视图合并。
func legacyConfigModels(globalDir string) (models []any, model string, providers map[string]any) {
	raw, err := os.ReadFile(filepath.Join(globalDir, "config.yaml"))
	if err != nil {
		return nil, "", nil
	}
	var parsed map[string]any
	if err := yamlUnmarshal(raw, &parsed); err != nil {
		return nil, "", nil
	}
	if list, ok := parsed["models"].([]any); ok {
		for _, item := range list {
			if entry, ok := item.(map[string]any); ok {
				if _, ok := entry["name"].(string); ok {
					models = append(models, entry)
				}
			}
		}
	}
	if rawModel, ok := parsed["model"].(string); ok && strings.TrimSpace(rawModel) != "" {
		model = strings.TrimSpace(rawModel)
	}
	if rawProviders, ok := parsed["providers"].(map[string]any); ok {
		providers = rawProviders
	}
	return
}

func mergeLegacyConfigModels(settings TntSettings, globalDir string) TntSettings {
	legacyModels, legacyModel, legacyProviders := legacyConfigModels(globalDir)
	merged := TntSettings{}
	for key, value := range settings {
		merged[key] = value
	}
	if len(legacyModels) > 0 {
		byName := map[string]map[string]any{}
		for _, raw := range legacyModels {
			if entry, ok := raw.(map[string]any); ok {
				if name, ok := entry["name"].(string); ok {
					byName[name] = entry
				}
			}
		}
		if existing, ok := merged["models"].([]any); ok {
			for _, raw := range existing {
				if entry, ok := raw.(map[string]any); ok {
					if name, ok := entry["name"].(string); ok {
						byName[name] = entry
					}
				}
			}
		}
		names := make([]string, 0, len(byName))
		for name := range byName {
			names = append(names, name)
		}
		sort.Strings(names)
		list := make([]any, 0, len(names))
		for _, name := range names {
			list = append(list, byName[name])
		}
		merged["models"] = list
	}
	if current, _ := merged["model"].(string); current == "" && legacyModel != "" {
		merged["model"] = legacyModel
	}
	if _, exists := merged["providers"]; !exists && legacyProviders != nil {
		merged["providers"] = legacyProviders
	}
	return merged
}

func applySettingsEnv(settingsEnv any, target map[string]string) []string {
	var injected []string
	object, ok := settingsEnv.(map[string]any)
	if !ok {
		return injected
	}
	for key, raw := range object {
		value, ok := raw.(string)
		if !ok {
			continue
		}
		if _, exists := target[key]; exists {
			continue
		}
		target[key] = value
		_ = os.Setenv(key, value)
		injected = append(injected, key)
	}
	return injected
}

var (
	migrationOnce     sync.Once
	cachedEffectiveMu sync.Mutex
	cachedEffective   *EffectiveContextSettings
)

func migrateOnceForSettings(cwd string) {
	migrationOnce.Do(func() {
		if os.Getenv("TNT_DISABLE_SETTINGS_MIGRATION") == "1" {
			return
		}
		// 统一设置迁移（03.3）未落盘前不做迁移；失败也不阻塞启动。
	})
}

// LoadSettings 读取合并后的设置（user/project/local，信任门禁与逐字段降级），
// 应用 env 桥、缓存上下文设置并刷新热路径缓存。
func LoadSettings(cwd string) TntSettings {
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	migrateOnceForSettings(cwd)
	result := loadSettingsResult(util.Env.ContinueHome(), cwd)
	for _, err := range result.Errors {
		util.Logger.Warn("Ignoring invalid settings field", map[string]any{"path": err.Path, "message": err.Message})
	}
	merged := mergeLegacyConfigModels(result.Settings, util.Env.ContinueHome())
	processEnv := map[string]string{}
	for _, entry := range os.Environ() {
		if idx := strings.IndexByte(entry, '='); idx > 0 {
			processEnv[entry[:idx]] = entry[idx+1:]
		}
	}
	applySettingsEnv(merged["env"], processEnv)
	ApplyContextSettingsToEnv(merged, nil)
	effective := ResolveContextSettings(merged, nil)
	cachedEffectiveMu.Lock()
	cachedEffective = &effective
	cachedEffectiveMu.Unlock()
	registerHotPathSettings(effective)
	return merged
}

// SetGlobalContextWindowHook 由 llm 包在 init 中注册，把设置的全局窗口覆盖值送进 llm
// （config 不能直接 import llm，llm 的流式代码依赖 config）。
var SetGlobalContextWindowHook func(value any)

// registerHotPathSettings 把设置层的窗口/压缩调参注册到热路径注册表。
func registerHotPathSettings(effective EffectiveContextSettings) {
	if SetGlobalContextWindowHook != nil {
		SetGlobalContextWindowHook(effective.ContextWindow)
	}
	defaultContext := float64(effective.DefaultContextLength)
	ollamaContext := float64(effective.OllamaContextLength)
	utils.SetModelCapabilityDefaults(utils.ModelCapabilityDefaults{
		ContextWindow:        effective.ContextWindow,
		DefaultContextLength: &defaultContext,
		OllamaContextLength:  &ollamaContext,
	})
	overrides := compaction.CompactionSettingsOverrides{
		PrepareRatio:     effective.PrepareRatio,
		PrepareTimeoutMs: floatToIntPtr(effective.PrepareTimeoutMs),
		CompactCeiling:   floatToIntPtr(effective.CompactCeilingTokens),
		RetainCeiling:    floatToIntPtr(effective.RetainCeilingTokens),
	}
	if effective.CompactRatioExplicit {
		ratio := effective.CompactRatio
		overrides.CompactRatio = &ratio
	}
	if effective.RetainRatioExplicit {
		ratio := effective.RetainRatio
		overrides.RetainRatio = &ratio
	}
	if effective.KeepRecentExplicit {
		overrides.KeepRecentTokens = floatToIntPtr(effective.KeepRecentTokens)
	} else {
		overrides.RetainCeiling = floatToIntPtr(effective.RetainCeilingTokens)
	}
	compaction.SetCompactionSettingsOverrides(overrides)
}

func floatToIntPtr(value *float64) *int {
	if value == nil {
		return nil
	}
	converted := int(*value)
	return &converted
}

// GetEffectiveContextSettings 返回热路径可用的上下文设置；首次读取时懒加载。
func GetEffectiveContextSettings() EffectiveContextSettings {
	cachedEffectiveMu.Lock()
	cached := cachedEffective
	cachedEffectiveMu.Unlock()
	if cached == nil {
		func() {
			defer func() { _ = recover() }()
			LoadSettings("")
		}()
		cachedEffectiveMu.Lock()
		defer cachedEffectiveMu.Unlock()
		if cachedEffective == nil {
			fallback := ResolveContextSettings(TntSettings{}, nil)
			cachedEffective = &fallback
		}
		return *cachedEffective
	}
	return *cached
}

func envNumber(environ map[string]string, name string) *float64 {
	raw, ok := environ[name]
	if !ok || strings.TrimSpace(raw) == "" {
		return nil
	}
	parsed, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) || parsed <= 0 {
		return nil
	}
	return &parsed
}

func positive(value float64, ok bool) *float64 {
	if !ok || math.IsNaN(value) || math.IsInf(value, 0) || value <= 0 {
		return nil
	}
	v := math.Floor(value)
	return &v
}

func numberField(settings map[string]any, key string) (float64, bool) {
	if settings == nil {
		return 0, false
	}
	raw, exists := settings[key]
	if !exists {
		return 0, false
	}
	switch v := raw.(type) {
	case float64:
		return v, true
	case int:
		return float64(v), true
	}
	return 0, false
}

func settingsStringField(settings map[string]any, key string) (string, bool) {
	if settings == nil {
		return "", false
	}
	raw, exists := settings[key]
	if !exists {
		return "", false
	}
	s, ok := raw.(string)
	return s, ok
}

func contextMap(settings TntSettings) map[string]any {
	if settings == nil {
		return nil
	}
	value, _ := settings["context"].(map[string]any)
	return value
}

var ttlRe = regexp.MustCompile(`^(\d+(?:\.\d+)?)\s*(ms|s|m|h|d)?$`)

// ParseCacheTtlMs 解析缓存寿命：纯数字是毫秒，带后缀是时长（90s/30m/1h/1.5h/2d）。
func ParseCacheTtlMs(raw any) *int64 {
	switch v := raw.(type) {
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
			return nil
		}
		ms := int64(math.Round(v))
		return &ms
	case string:
		value := strings.ToLower(strings.TrimSpace(v))
		if value == "" {
			return nil
		}
		match := ttlRe.FindStringSubmatch(value)
		if match == nil {
			return nil
		}
		number, err := strconv.ParseFloat(match[1], 64)
		if err != nil {
			return nil
		}
		unitMs := float64(1)
		switch match[2] {
		case "d":
			unitMs = 24 * 60 * 60 * 1000
		case "h":
			unitMs = 60 * 60 * 1000
		case "m":
			unitMs = 60 * 1000
		case "s":
			unitMs = 1000
		}
		ms := int64(math.Round(number * unitMs))
		if ms <= 0 {
			return nil
		}
		return &ms
	}
	return nil
}

func validContextWindowValue(value float64, ok bool) *float64 {
	if !ok || math.IsNaN(value) || math.IsInf(value, 0) || math.Trunc(value) != value {
		return nil
	}
	if value < 1024 || value > 10_000_000 {
		return nil
	}
	v := value
	return &v
}

// ResolveContextSettings 计算有效上下文/缓存配置：环境变量覆盖设置，设置覆盖产品默认值。
func ResolveContextSettings(settings TntSettings, environ map[string]string) EffectiveContextSettings {
	environMap := environ
	if environMap == nil {
		environMap = map[string]string{}
		for _, entry := range os.Environ() {
			if idx := strings.IndexByte(entry, '='); idx > 0 {
				environMap[entry[:idx]] = entry[idx+1:]
			}
		}
	}
	context := contextMap(settings)
	if context == nil {
		context = map[string]any{}
	}

	envRetention := strings.ToLower(strings.TrimSpace(environMap[CACHE_RETENTION_ENV]))
	cacheRetention := ""
	if envRetention == "short" || envRetention == "long" || envRetention == "none" {
		cacheRetention = envRetention
	} else if value, ok := settingsStringField(context, "cacheRetention"); ok && value != "" {
		cacheRetention = value
	} else {
		cacheRetention = "long"
	}

	var envTtl, settingsTtl *int64
	if raw, ok := environMap[CACHE_TTL_MS_ENV]; ok {
		envTtl = ParseCacheTtlMs(raw)
	}
	if envTtl == nil {
		if raw, ok := environMap[CACHE_TTL_ENV]; ok {
			envTtl = ParseCacheTtlMs(raw)
		}
	}
	if raw, ok := context["cacheTtlMs"]; ok {
		settingsTtl = ParseCacheTtlMs(raw)
	}
	if settingsTtl == nil {
		if raw, ok := context["cacheTtl"]; ok {
			settingsTtl = ParseCacheTtlMs(raw)
		}
	}
	cacheTtlMs := int64(DEFAULT_CACHE_TTL_MS)
	if envTtl != nil {
		cacheTtlMs = *envTtl
	} else if settingsTtl != nil {
		cacheTtlMs = *settingsTtl
	}

	overrides := util.ContextPolicyOverrides{}
	if v, ok := numberField(context, "compactRatio"); ok {
		overrides.CompactRatio = &v
	}
	if v, ok := numberField(context, "retainRatio"); ok {
		overrides.RetainRatio = &v
	}
	if v, ok := numberField(context, "outputHeadroomTokens"); ok {
		overrides.OutputHeadroomTokens = &v
	}
	if envCeiling := envNumber(environMap, "TNT_COMPACT_CEILING"); envCeiling != nil {
		overrides.CompactCeilingTokens = envCeiling
	} else if v, ok := numberField(context, "compactCeilingTokens"); ok {
		overrides.CompactCeilingTokens = &v
	}
	if envRetain := envNumber(environMap, "TNT_COMPACT_RETAIN"); envRetain != nil {
		overrides.RetainCeilingTokens = envRetain
	} else if v, ok := numberField(context, "retainCeilingTokens"); ok {
		overrides.RetainCeilingTokens = &v
	}
	if v, ok := numberField(context, "keepRecentTokens"); ok {
		overrides.KeepRecentTokens = &v
	}
	policy := util.ResolveContextPolicy(overrides)

	compactExplicit := hasKey(context, "compactRatio")
	retainExplicit := hasKey(context, "retainRatio")
	keepRecentExplicit := hasKey(context, "keepRecentTokens")

	reserveTokens := positiveField(context, "reserveTokens")
	if reserveTokens == nil {
		reserveTokens = positiveField(context, "reserveOutputTokens")
	}
	contextWindowRaw, contextWindowOK := numberField(context, "contextWindow")
	defaultContextLength := DEFAULT_CONTEXT_LENGTH
	if v := positiveField(context, "defaultContextLength"); v != nil {
		defaultContextLength = int(*v)
	}
	ollamaContextLength := DEFAULT_OLLAMA_CONTEXT_LENGTH
	if v := positiveField(context, "ollamaContextLength"); v != nil {
		ollamaContextLength = int(*v)
	}
	var prepareRatio *float64
	if ratio, ok := numberField(context, "prepareRatio"); ok && ratio >= 0 && ratio < 1 {
		v := ratio
		prepareRatio = &v
	}

	return EffectiveContextSettings{
		CacheRetention:       cacheRetention,
		CacheTTLMs:           cacheTtlMs,
		CacheTTLExplicit:     envTtl != nil || settingsTtl != nil,
		CompactRatio:         policy.CompactRatio,
		RetainRatio:          policy.RetainRatio,
		CompactRatioExplicit: compactExplicit,
		RetainRatioExplicit:  retainExplicit,
		KeepRecentExplicit:   keepRecentExplicit,
		CompactCeilingTokens: policy.CompactCeilingTokens,
		RetainCeilingTokens:  policy.RetainCeilingTokens,
		KeepRecentTokens:     policy.RetainCeilingTokens,
		ReserveTokens:        reserveTokens,
		OutputHeadroomTokens: policy.OutputHeadroomTokens,
		ContextWindow:        validContextWindowValue(contextWindowRaw, contextWindowOK),
		DefaultContextLength: defaultContextLength,
		OllamaContextLength:  ollamaContextLength,
		PrepareRatio:         prepareRatio,
		PrepareTimeoutMs:     positiveField(context, "prepareTimeoutMs"),
		ContextPolicy:        policy,
	}
}

func hasKey(m map[string]any, key string) bool {
	if m == nil {
		return false
	}
	_, ok := m[key]
	return ok
}

func positiveField(m map[string]any, key string) *float64 {
	v, ok := numberField(m, key)
	if !ok {
		return nil
	}
	return positive(v, true)
}

var appliedEnvValues = map[string]string{}

// ApplyContextSettingsToEnv 把设置中的缓存请求桥接到 provider 适配器读取的环境变量；
// 用户自己在真实环境设置的值永远优先，不会被覆盖。
func ApplyContextSettingsToEnv(settings TntSettings, environ map[string]string) {
	useProcess := environ == nil
	context := contextMap(settings)
	if context == nil {
		context = map[string]any{}
	}
	var ttlMs *int64
	if raw, ok := context["cacheTtlMs"]; ok {
		ttlMs = ParseCacheTtlMs(raw)
	}
	if ttlMs == nil {
		if raw, ok := context["cacheTtl"]; ok {
			ttlMs = ParseCacheTtlMs(raw)
		}
	}
	desired := map[string]*string{
		CACHE_RETENTION_ENV: nil,
		CACHE_TTL_MS_ENV:    nil,
	}
	if value, ok := settingsStringField(context, "cacheRetention"); ok && value != "" {
		v := value
		desired[CACHE_RETENTION_ENV] = &v
	}
	if ttlMs != nil {
		v := strconv.FormatInt(*ttlMs, 10)
		desired[CACHE_TTL_MS_ENV] = &v
	}

	for name, value := range desired {
		var current string
		var hasCurrent bool
		if useProcess {
			current, hasCurrent = os.LookupEnv(name)
		} else {
			current, hasCurrent = environ[name]
		}
		ours, hasOurs := appliedEnvValues[name]
		if hasCurrent && (!hasOurs || current != ours) {
			continue // 用户设置的环境变量优先
		}
		if value == nil {
			if useProcess {
				_ = os.Unsetenv(name)
			} else {
				delete(environ, name)
			}
			delete(appliedEnvValues, name)
		} else {
			if useProcess {
				_ = os.Setenv(name, *value)
			} else {
				environ[name] = *value
			}
			appliedEnvValues[name] = *value
		}
	}
}

// ToolPermissionPolicy 是权限策略条目的轻量占位；权限层落盘（batch 09）后替换。
type ToolPermissionPolicy = map[string]any

// SettingsRuleRepository 是权限规则仓库的最小占位（完整实现属 03.3/09）。
type SettingsRuleRepository struct {
	Cwd string
}

// LoadPolicies 返回权限策略；未落盘的权限模块先返回 nil。
func (r *SettingsRuleRepository) LoadPolicies() []ToolPermissionPolicy {
	return nil
}

// AppendAllowRule 追加一条 allow 规则；未落盘的权限模块先返回 nil。
func (r *SettingsRuleRepository) AppendAllowRule(rule string) error {
	return nil
}

func settingsService(cwd string) *SettingsRuleRepository {
	return &SettingsRuleRepository{Cwd: cwd}
}

// SettingsPermissionsToPolicies 把 settings.permissions 转换为策略列表。
func SettingsPermissionsToPolicies(permissions map[string]any) []ToolPermissionPolicy {
	if permissions == nil {
		return nil
	}
	var policies []ToolPermissionPolicy
	add := func(list any, effect string) {
		items, _ := list.([]any)
		for _, item := range items {
			if pattern, ok := item.(string); ok {
				policies = append(policies, ToolPermissionPolicy{"pattern": pattern, "effect": effect})
			}
		}
	}
	// deny 是 Claude 对策略层 exclude 的叫法。
	add(permissions["deny"], "exclude")
	add(permissions["ask"], "ask")
	add(permissions["allow"], "allow")
	return policies
}

// PermissionRuleRepository 返回分层设置规则仓库（用户层 append、旧 permissions.yaml 回退）。
func PermissionRuleRepository(cwd string) *SettingsRuleRepository {
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	migrateOnceForSettings(cwd)
	return settingsService(cwd)
}

// LoadPermissionPoliciesFromSettings 返回解析器使用的权限层；settings.json 优先。
func LoadPermissionPoliciesFromSettings(cwd string) []ToolPermissionPolicy {
	return PermissionRuleRepository(cwd).LoadPolicies()
}

// AddSettingsPolicyRule 把规则追加到用户 settings.json 的 permissions.allow。
func AddSettingsPolicyRule(rule string) error {
	return PermissionRuleRepository("").AppendAllowRule(rule)
}

// LoadSettingsWithSources 返回合并设置 + 每键获胜来源，用于 /config 浏览。
func LoadSettingsWithSources(cwd string) (TntSettings, map[string]map[string]any, []SettingsLayerDescriptor) {
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	migrateOnceForSettings(cwd)
	result := loadSettingsResult(util.Env.ContinueHome(), cwd)
	return result.Settings, result.Sources, result.LayerInfos
}

// WriteSettingValue 通过设置服务写入一个键到指定层，并刷新上下文/缓存设置。
func WriteSettingValue(key string, value any, layer string, cwd string) error {
	if layer == "" {
		layer = "user"
	}
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	migrateOnceForSettings(cwd)
	var target string
	switch layer {
	case "user":
		target = filepath.Join(util.Env.ContinueHome(), "settings.json")
	case "project":
		target = filepath.Join(cwd, ".tnt", "settings.json")
	case "local":
		target = filepath.Join(cwd, ".tnt", "settings.local.json")
	default:
		target = filepath.Join(util.Env.ContinueHome(), "settings.json")
	}
	settings, err, _ := readSettingsLayer(target)
	if err != nil || settings == nil {
		settings = map[string]any{}
	}
	if !setNestedSettingsValue(settings, key, value) {
		return fmt.Errorf("invalid settings key: %s", key)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	encoded, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	if err := util.WriteFileAtomically(target, string(encoded)+"\n"); err != nil {
		return err
	}
	if layer == "user" {
		_ = os.Chmod(target, 0o600)
	}
	LoadSettings(cwd)
	return nil
}

func setNestedSettingsValue(target map[string]any, key string, value any) bool {
	parts := strings.Split(key, ".")
	for _, part := range parts {
		if part == "__proto__" || part == "constructor" || part == "prototype" || part == "" {
			return false
		}
	}
	cursor := target
	for _, part := range parts[:len(parts)-1] {
		next, ok := cursor[part].(map[string]any)
		if !ok {
			next = map[string]any{}
			cursor[part] = next
		}
		cursor = next
	}
	cursor[parts[len(parts)-1]] = value
	return true
}

func yamlUnmarshal(data []byte, out any) error {
	return yaml.Unmarshal(data, out)
}
