// 统一设置（settings.json）的加载、合并、上下文/缓存阈值解析与环境桥接。
//
// 分层加载、别名归一、逐字段校验与合并都委托给 core/settings 的
// SettingsService；权限规则仓库委托给 core/permissions；本文件只保留
// 上下文/缓存阈值解析与热路径注册。
//
// 来源：core/config/settings.ts
package config

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core/i18n"

	"github.com/linanwanttodo/TNT/internal/core/compaction"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/settings"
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

func settingsServiceFor(cwd, globalDir string) *settings.SettingsService {
	return settings.NewSettingsService(settings.SettingsServiceOptions{
		GlobalDir:        globalDir,
		Cwd:              cwd,
		IsProjectTrusted: func(candidate string) bool { return IsProjectTrusted(candidate) },
	})
}

// loadSettingsResult 通过分层设置服务读取六层设置（信任门禁、逐字段校验、统一合并）。
func loadSettingsResult(globalDir, cwd string) SettingsLoadResult {
	loaded := settingsServiceFor(cwd, globalDir).Load()
	result := SettingsLoadResult{
		Settings:   TntSettings(loaded.Settings),
		Errors:     make([]SettingsLoadError, 0, len(loaded.Errors)),
		Layers:     make([]map[string]any, 0, len(loaded.Layers)),
		Sources:    map[string]map[string]any{},
		LayerInfos: make([]SettingsLayerDescriptor, 0, len(loaded.LayerInfos)),
	}
	for _, entry := range loaded.Errors {
		result.Errors = append(result.Errors, SettingsLoadError{Path: entry.Path, Key: entry.Key, Message: entry.Message})
	}
	for _, layer := range loaded.Layers {
		result.Layers = append(result.Layers, map[string]any{
			"descriptor": SettingsLayerDescriptor{
				Kind:     string(layer.Descriptor.Kind),
				Path:     layer.Descriptor.Path,
				Scope:    string(layer.Descriptor.Scope),
				Readonly: layer.Descriptor.Readonly,
			},
			"settings": layer.Settings,
		})
	}
	for key, source := range loaded.Sources {
		result.Sources[key] = map[string]any{"kind": string(source.Kind), "path": source.Path}
	}
	for _, info := range loaded.LayerInfos {
		result.LayerInfos = append(result.LayerInfos, SettingsLayerDescriptor{
			Kind:     string(info.Kind),
			Path:     info.Path,
			Scope:    string(info.Scope),
			Readonly: info.Readonly,
			Exists:   info.Exists,
		})
	}
	return result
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
		// 迁移失败不阻塞启动：旧文件继续生效，只记 warning。
		defer func() { _ = recover() }()
		report := settings.MigrateUnifiedSettings(settings.MigrateUnifiedSettingsOptions{
			GlobalDir:        util.Env.ContinueHome(),
			Cwd:              cwd,
			IsProjectTrusted: func(candidate string) bool { return IsProjectTrusted(candidate) },
		})
		if report.Status == "migrated" {
			util.Logger.Info("Migrated legacy configuration into settings.json", map[string]any{
				"migratedKeys": report.MigratedKeys, "dropped": report.Dropped, "backupDir": report.BackupDir,
			})
			for _, warning := range report.Warnings {
				fmt.Fprintln(os.Stderr, warning)
			}
		} else if report.Status == "failed" {
			util.Logger.Warn("Unified settings migration failed; legacy files kept", map[string]any{"error": report.Error})
		}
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
	merged := TntSettings(settings.MergeLegacyConfigModels(result.Settings, util.Env.ContinueHome()))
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
	case int:
		return ParseCacheTtlMs(float64(v))
	case int64:
		return ParseCacheTtlMs(float64(v))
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

// ToolPermissionPolicy 是权限策略条目的投影（tool/permission 两个键）。
type ToolPermissionPolicy = map[string]any

// SettingsRuleRepository 是分层设置规则仓库（用户层 append、旧 permissions.yaml 回退）。
type SettingsRuleRepository struct {
	repository *permissions.SettingsRuleRepository
}

// LoadPolicies 返回权限策略；deny 映射为 exclude。
func (r *SettingsRuleRepository) LoadPolicies() []ToolPermissionPolicy {
	policies := r.repository.LoadPolicies()
	out := make([]ToolPermissionPolicy, 0, len(policies))
	for _, policy := range policies {
		out = append(out, ToolPermissionPolicy{"tool": policy.Tool, "permission": string(policy.Permission)})
	}
	return out
}

// AppendAllowRule 只向用户层追加一条 allow 规则。
func (r *SettingsRuleRepository) AppendAllowRule(rule string) error {
	return r.repository.AppendAllowRule(rule)
}

func settingsService(cwd string) *SettingsRuleRepository {
	globalDir := util.Env.ContinueHome()
	return &SettingsRuleRepository{repository: permissions.NewSettingsRuleRepository(permissions.SettingsRuleRepositoryOptions{
		Service:   settingsServiceFor(cwd, globalDir),
		GlobalDir: globalDir,
		Logger:    util.Logger,
		OnLegacyYAML: func() {
			fmt.Fprintln(os.Stderr, i18n.T("settings.legacyPermissions", nil))
		},
		OnLoadError: func(loadErr settings.SettingsLoadError, restrictive bool) {
			util.Logger.Warn("Invalid settings field affecting permissions", map[string]any{"error": loadErr})
			key := loadErr.Key
			if key == "" {
				key = "(file)"
			}
			warning := i18n.T("settings.invalidFieldWarning", map[string]any{
				"key": key, "path": loadErr.Path, "message": loadErr.Message,
			})
			if restrictive {
				warning += i18n.T("settings.restrictivePermissionClosed", nil)
			}
			fmt.Fprintln(os.Stderr, warning)
		},
		FormatWriteError: func(reason permissions.PermissionWriteErrorReason, file string) string {
			switch reason {
			case permissions.WriteErrorMalformedFile:
				return i18n.T("settings.malformedFileRefuse", map[string]any{"path": file})
			case permissions.WriteErrorPermissionsNotObject:
				return i18n.T("settings.permissionsNotObject", map[string]any{"path": file})
			default:
				return i18n.T("settings.permissionsAllowNotArray", map[string]any{"path": file})
			}
		},
	})}
}

// SettingsPermissionsToPolicies 把 settings.permissions 转换为策略列表（deny 是 exclude 的兼容名）。
func SettingsPermissionsToPolicies(permissionsMap map[string]any) []ToolPermissionPolicy {
	converted := permissions.SettingsPermissionsToPolicies(permissionsMap, func(pattern string, err error) {
		util.Logger.Warn("Skipping an unreadable permission rule", map[string]any{"pattern": pattern, "error": err.Error()})
	})
	out := make([]ToolPermissionPolicy, 0, len(converted))
	for _, policy := range converted {
		out = append(out, ToolPermissionPolicy{"tool": policy.Tool, "permission": string(policy.Permission)})
	}
	return out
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
	target := settings.WriteLayerUser
	switch layer {
	case "project":
		target = settings.WriteLayerProject
	case "local":
		target = settings.WriteLayerLocal
	}
	if err := settingsServiceFor(cwd, util.Env.ContinueHome()).WriteValue(key, value, &settings.SettingsUpdateOptions{Layer: target}); err != nil {
		return err
	}
	LoadSettings(cwd)
	return nil
}
