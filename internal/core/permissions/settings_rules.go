// 规则仓库：从分层设置读取权限规则，“总是允许”时只向用户层追加规则。
//
// 来源：core/permissions/settingsRules.ts
package permissions

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"

	"github.com/linanwanttodo/TNT/internal/core/settings"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// RuleRepository 是权限规则仓库端口。
type RuleRepository interface {
	// LoadPolicies 返回按优先级从高到低的策略；nil 表示没有规则。
	LoadPolicies() []ToolPermissionPolicy
	// AppendAllowRule 持久化一条 allow 规则到用户设置层。
	AppendAllowRule(rule string) error
}

// WatchableRuleRepository 是可监听变化的仓库。
type WatchableRuleRepository interface {
	Watch(onChange func()) func()
}

// PermissionWriteErrorReason 是拒绝写入设置的原因。
type PermissionWriteErrorReason string

const (
	WriteErrorMalformedFile            PermissionWriteErrorReason = "malformedFile"
	WriteErrorPermissionsNotObject     PermissionWriteErrorReason = "permissionsNotObject"
	WriteErrorPermissionsAllowNotArray PermissionWriteErrorReason = "permissionsAllowNotArray"
)

// SettingsRuleLogger 是仓库日志端口；Warn 必需，Info/Error 可选。
type SettingsRuleLogger interface {
	Warn(message string, meta ...any)
}

// SettingsRuleRepositoryOptions 是仓库构造选项。
type SettingsRuleRepositoryOptions struct {
	Service          *settings.SettingsService
	GlobalDir        string
	Logger           SettingsRuleLogger
	OnLegacyYAML     func()
	OnLoadError      func(err settings.SettingsLoadError, restrictive bool)
	FormatWriteError func(reason PermissionWriteErrorReason, file string) string
}

type permissionsYAMLConfig struct {
	Allow   []string `yaml:"allow"`
	Ask     []string `yaml:"ask"`
	Exclude []string `yaml:"exclude"`
}

var (
	warnedPermissionLoadErrors   = map[string]struct{}{}
	warnedPermissionLoadErrorsMu sync.Mutex
)

func isRestrictivePermissionError(key string) bool {
	return key == "" ||
		key == "permissions" ||
		key == "permissions.deny" ||
		strings.HasPrefix(key, "permissions.deny[") ||
		key == "permissions.ask" ||
		strings.HasPrefix(key, "permissions.ask[")
}

func defaultWriteErrorMessage(reason PermissionWriteErrorReason, file string) string {
	switch reason {
	case WriteErrorMalformedFile:
		return "Refusing to overwrite malformed settings file: " + file + ". Fix the JSON and retry; the original file was left unchanged."
	case WriteErrorPermissionsNotObject:
		return "Refusing to modify permissions in " + file + ": it is not an object. Fix it by hand; the original file was left unchanged."
	default:
		return "Refusing to modify permissions.allow in " + file + ": it is not an array of strings. Fix it by hand; the original file was left unchanged."
	}
}

func settingsStringList(value any) []string {
	list, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

// SettingsPermissionsToPolicies 把 settings 的 permissions 段转成策略；deny 是 exclude 的兼容名。
func SettingsPermissionsToPolicies(permissions map[string]any, onSkip func(pattern string, err error)) []ToolPermissionPolicy {
	lists := PermissionRuleLists{}
	if permissions != nil {
		lists.Allow = settingsStringList(permissions["allow"])
		lists.Ask = settingsStringList(permissions["ask"])
		lists.Deny = settingsStringList(permissions["deny"])
		lists.Exclude = settingsStringList(permissions["exclude"])
	}
	return RuleListsToPolicies(lists, onSkip)
}

// SettingsRuleRepository 是分层 settings 的规则仓库。
type SettingsRuleRepository struct {
	options      SettingsRuleRepositoryOptions
	warnedLegacy bool
}

// NewSettingsRuleRepository 创建仓库。
func NewSettingsRuleRepository(options SettingsRuleRepositoryOptions) *SettingsRuleRepository {
	return &SettingsRuleRepository{options: options}
}

func (r *SettingsRuleRepository) warn(message string, meta ...any) {
	if r.options.Logger != nil {
		r.options.Logger.Warn(message, meta...)
		return
	}
	if len(meta) > 0 {
		fmt.Println(message, meta[0])
		return
	}
	fmt.Println(message)
}

func (r *SettingsRuleRepository) skipLogger(pattern string, err error) {
	r.warn("Skipping an unreadable permission rule", map[string]string{
		"pattern": pattern,
		"error":   err.Error(),
	})
}

func (r *SettingsRuleRepository) writeError(reason PermissionWriteErrorReason, file string) error {
	if r.options.FormatWriteError != nil {
		return errors.New(r.options.FormatWriteError(reason, file))
	}
	return errors.New(defaultWriteErrorMessage(reason, file))
}

func (r *SettingsRuleRepository) reportLoadError(loadErr settings.SettingsLoadError, restrictive bool) {
	if r.options.OnLoadError != nil {
		r.options.OnLoadError(loadErr, restrictive)
		return
	}
	if r.options.Logger != nil {
		if errorLogger, ok := r.options.Logger.(interface {
			Error(err any, args ...any)
		}); ok {
			errorLogger.Error("Invalid settings field affecting permissions", loadErr)
		} else {
			r.warn("Invalid settings field affecting permissions", loadErr)
		}
	} else {
		r.warn("Invalid settings field affecting permissions", loadErr)
	}
	keyLabel := loadErr.Key
	if keyLabel == "" {
		keyLabel = "(file)"
	}
	message := "Warning: ignoring invalid settings field " + keyLabel + " in " + loadErr.Path + ": " + loadErr.Message
	if restrictive {
		message += " Permission rules from settings are failing closed (ask) until this is fixed."
	}
	fmt.Println(message)
}

// LoadPolicies 读取分层设置里的权限策略，优先级从高到低。
func (r *SettingsRuleRepository) LoadPolicies() []ToolPermissionPolicy {
	layered := []ToolPermissionPolicy{}
	sawPermissionsSection := false
	loaded := r.options.Service.Load()
	for i := len(loaded.Layers) - 1; i >= 0; i-- {
		layerSettings := loaded.Layers[i].Settings
		permissionsValue, present := layerSettings["permissions"]
		if present {
			sawPermissionsSection = true
			if permissions, ok := permissionsValue.(map[string]any); ok {
				layered = append(layered, SettingsPermissionsToPolicies(permissions, r.skipLogger)...)
			}
		}
	}

	restrictiveErrors := []settings.SettingsLoadError{}
	for _, loadErr := range loaded.Errors {
		if isRestrictivePermissionError(loadErr.Key) {
			restrictiveErrors = append(restrictiveErrors, loadErr)
		}
	}
	for _, loadErr := range loaded.Errors {
		if loadErr.Key != "" && !strings.HasPrefix(loadErr.Key, "permissions") {
			continue
		}
		fingerprint := loadErr.Path + "\x00" + loadErr.Key + "\x00" + loadErr.Message
		warnedPermissionLoadErrorsMu.Lock()
		_, warned := warnedPermissionLoadErrors[fingerprint]
		if !warned {
			warnedPermissionLoadErrors[fingerprint] = struct{}{}
		}
		warnedPermissionLoadErrorsMu.Unlock()
		if warned {
			continue
		}
		r.reportLoadError(loadErr, isRestrictivePermissionError(loadErr.Key))
	}
	if len(restrictiveErrors) > 0 {
		result := []ToolPermissionPolicy{}
		for _, policy := range layered {
			if policy.Permission != PermissionAllow {
				result = append(result, policy)
			}
		}
		result = append(result, ToolPermissionPolicy{Tool: "*", Permission: PermissionAsk})
		return result
	}
	if len(layered) > 0 {
		return layered
	}
	// 显式（可为空）的 permissions 段清空规则，不再回退旧 permissions.yaml。
	if sawPermissionsSection {
		return []ToolPermissionPolicy{}
	}
	legacy := r.loadLegacyYAML()
	if legacy == nil {
		return nil
	}
	if !r.warnedLegacy {
		r.warnedLegacy = true
		if r.options.OnLegacyYAML != nil {
			r.options.OnLegacyYAML()
		}
	}
	return RuleListsToPolicies(*legacy, r.skipLogger)
}

// AppendAllowRule 只向用户层追加一条 allow 规则，读改写全程持锁并原子写入。
func (r *SettingsRuleRepository) AppendAllowRule(rule string) error {
	if _, err := ParseToolPattern(rule, PermissionAllow); err != nil {
		return err
	}
	file := filepath.Join(r.options.GlobalDir, "settings.json")
	_, err := WithPermissionWriteLock(file+".lock", func() (struct{}, error) {
		parsed := settings.ReadSettingsFileSafe(file)
		if parsed == nil {
			if _, statErr := os.Stat(file); statErr == nil {
				return struct{}{}, r.writeError(WriteErrorMalformedFile, file)
			}
		}
		settingsMap := map[string]any{}
		if parsed != nil {
			settingsMap = parsed
		}
		var permissions map[string]any
		if rawPermissions, exists := settingsMap["permissions"]; exists && rawPermissions != nil {
			asMap, ok := rawPermissions.(map[string]any)
			if !ok {
				return struct{}{}, r.writeError(WriteErrorPermissionsNotObject, file)
			}
			permissions = asMap
		}
		if permissions == nil {
			permissions = map[string]any{}
		}
		allow := []string{}
		if rawAllow, exists := permissions["allow"]; exists && rawAllow != nil {
			list, ok := rawAllow.([]any)
			if !ok {
				return struct{}{}, r.writeError(WriteErrorPermissionsAllowNotArray, file)
			}
			for _, entry := range list {
				text, ok := entry.(string)
				if !ok {
					return struct{}{}, r.writeError(WriteErrorPermissionsAllowNotArray, file)
				}
				allow = append(allow, text)
			}
		}
		for _, existing := range allow {
			if existing == rule {
				return struct{}{}, nil
			}
		}
		nextPermissions := map[string]any{}
		for key, value := range permissions {
			nextPermissions[key] = value
		}
		nextPermissions["allow"] = append(append([]string{}, allow...), rule)
		nextSettings := map[string]any{}
		for key, value := range settingsMap {
			nextSettings[key] = value
		}
		nextSettings["permissions"] = nextPermissions

		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return struct{}{}, err
		}
		encoded, err := json.MarshalIndent(nextSettings, "", "  ")
		if err != nil {
			return struct{}{}, err
		}
		if err := util.WriteFileAtomically(file, string(encoded)+"\n"); err != nil {
			return struct{}{}, err
		}
		_ = os.Chmod(file, 0o600)
		if infoLogger, ok := r.options.Logger.(interface{ Info(string, ...any) }); ok {
			infoLogger.Info("Added policy rule to settings.json: " + rule)
		} else {
			fmt.Println("Added policy rule to settings.json: " + rule)
		}
		return struct{}{}, nil
	}, nil)
	if err != nil {
		return err
	}
	// 刷新服务缓存，让本进程看到自己的写入。
	r.options.Service.Load()
	return nil
}

// Watch 监听 permissions/defaultMode 变化。
func (r *SettingsRuleRepository) Watch(onChange func()) func() {
	return r.options.Service.Watch(func(_ map[string]any, changedKeys []string, _ map[string]settings.SettingsSourceInfo) {
		for _, key := range changedKeys {
			if key == "permissions" || key == "defaultMode" {
				onChange()
				return
			}
		}
	})
}

func (r *SettingsRuleRepository) loadLegacyYAML() *PermissionRuleLists {
	filePath := filepath.Join(r.options.GlobalDir, "permissions.yaml")
	if _, err := os.Stat(filePath); err != nil {
		return nil
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil
	}
	var raw any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		r.warn("Failed to load permissions YAML", map[string]string{
			"error": err.Error(),
			"path":  filePath,
		})
		return nil
	}
	record, ok := raw.(map[string]any)
	if !ok || record == nil {
		return nil
	}
	validKeys := map[string]struct{}{"allow": {}, "ask": {}, "exclude": {}}
	for key, value := range record {
		if _, ok := validKeys[key]; !ok {
			return nil
		}
		if value == nil {
			continue
		}
		if b, ok := value.(bool); ok && !b {
			continue
		}
		if _, ok := value.([]any); !ok {
			return nil
		}
	}
	lists := &PermissionRuleLists{}
	for key, value := range record {
		list := settingsStringList(value)
		switch key {
		case "allow":
			lists.Allow = list
		case "ask":
			lists.Ask = list
		case "exclude":
			lists.Exclude = list
		}
	}
	return lists
}
