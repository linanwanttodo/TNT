// Hook 配置加载：从各层 settings 文件（~/.tnt、项目 .tnt、.claude 兼容层）
// 读取并后读追加合并 hooks，再叠加插件 hooks，并过滤掉 disabledHooks 声明的身份。
//
// 来源：core/hooks/hookConfig.ts
package hooks

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"

	"github.com/linanwanttodo/TNT/internal/core/settings"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func loadSettingsFile(filePath string) *HookSettingsFile {
	if _, err := os.Stat(filePath); err != nil {
		return nil
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		util.SessionLog.Warn(fmt.Sprintf("Failed to load hooks settings from %s:", filePath), map[string]any{"error": err.Error()})
		return nil
	}
	var parsed HookSettingsFile
	if err := json.Unmarshal(data, &parsed); err != nil {
		util.SessionLog.Warn(fmt.Sprintf("Failed to load hooks settings from %s:", filePath), map[string]any{"error": err.Error()})
		return nil
	}
	return &parsed
}

// mergeHooksConfigs 合并两份配置：后一份的条目追加而不是替换，多来源 hooks 都会运行。
func mergeHooksConfigs(base, overlay HooksConfig) HooksConfig {
	merged := make(HooksConfig, len(base)+len(overlay))
	for event, groups := range base {
		merged[event] = append([]HookMatcherGroup(nil), groups...)
	}
	for event, groups := range overlay {
		merged[event] = append(merged[event], groups...)
	}
	return merged
}

// DisabledHooksKey 是设置文件里存放操作员关闭列表的键。
// hook 没有自己的名字，身份就是声明本身：事件、matcher、类型与命令/URL/prompt。
const DisabledHooksKey = "disabledHooks"

// HookIdentity 返回一条 hook 声明的稳定身份串。
func HookIdentity(event, matcher string, handler HookHandler) string {
	if matcher == "" {
		matcher = "*"
	}
	target := handler.Prompt
	switch handler.Type {
	case "command":
		target = handler.Command
	case "http":
		target = handler.URL
	}
	return event + "|" + matcher + "|" + handler.Type + "|" + target
}

// LoadDisabledHookIdentities 收集所有设置层声明的 disabledHooks 身份。
func LoadDisabledHookIdentities(cwd, homeDir string) map[string]struct{} {
	identities := make(map[string]struct{})
	for _, filePath := range settings.GetEffectiveSettingsFilePaths(cwd, homeDir) {
		fileSettings := loadSettingsFile(filePath)
		if fileSettings == nil || len(fileSettings.DisabledHooks) == 0 {
			continue
		}
		for _, entry := range fileSettings.DisabledHooks {
			if entry != "" {
				identities[entry] = struct{}{}
			}
		}
	}
	return identities
}

func withoutDisabledHooks(hooks HooksConfig, disabledIdentities map[string]struct{}) HooksConfig {
	if len(disabledIdentities) == 0 {
		return hooks
	}
	filtered := make(HooksConfig)
	for event, groups := range hooks {
		kept := make([]HookMatcherGroup, 0, len(groups))
		for _, group := range groups {
			handlers := make([]HookHandler, 0, len(group.Hooks))
			for _, handler := range group.Hooks {
				if _, disabled := disabledIdentities[HookIdentity(event, group.Matcher, handler)]; disabled {
					continue
				}
				handlers = append(handlers, handler)
			}
			if len(handlers) > 0 {
				next := group
				next.Hooks = handlers
				kept = append(kept, next)
			}
		}
		if len(kept) > 0 {
			filtered[event] = kept
		}
	}
	return filtered
}

// PluginHooks 是插件层贡献的 hooks 与总开关。
type PluginHooks struct {
	Disabled bool
	Config   HooksConfig
}

// pluginHooksLoader 是插件 hooks 的注入点。
// shortcut: core/plugins/loader.ts（batch 16）尚未落盘，先用注入点承接插件 hooks。
var pluginHooksLoader func() (PluginHooks, error)

// SetPluginHooksLoader 注入插件 hooks 加载器。
func SetPluginHooksLoader(loader func() (PluginHooks, error)) {
	pluginHooksLoader = loader
}

// LoadedHooksConfig 是加载后的合并配置与总开关。
type LoadedHooksConfig struct {
	Hooks    HooksConfig
	Disabled bool
}

// LoadHooksConfig 从设置文件加载并合并全部 hook 配置。
func LoadHooksConfig(cwd, homeDir string) LoadedHooksConfig {
	if cwd == "" {
		if current, err := os.Getwd(); err == nil {
			cwd = current
		}
	}
	paths := settings.GetEffectiveSettingsFilePaths(cwd, homeDir)
	mergedHooks := make(HooksConfig)
	disabled := false

	for _, filePath := range paths {
		fileSettings := loadSettingsFile(filePath)
		if fileSettings == nil {
			continue
		}
		if fileSettings.DisableAllHooks {
			disabled = true
		}
		if fileSettings.Hooks != nil {
			mergedHooks = mergeHooksConfigs(mergedHooks, fileSettings.Hooks)
		}
	}

	// 插件 hooks 放在最后合并：设置来源的顺序保持权威，插件 hooks 仍会运行。
	if pluginHooksLoader != nil {
		func() {
			defer func() {
				if recovered := recover(); recovered != nil {
					util.SessionLog.Warn("Failed to load plugin hooks:", map[string]any{"error": recovered})
				}
			}()
			plugins, err := pluginHooksLoader()
			if err != nil {
				util.SessionLog.Warn("Failed to load plugin hooks:", map[string]any{"error": err.Error()})
				return
			}
			if plugins.Disabled {
				disabled = true
			}
			mergedHooks = mergeHooksConfigs(mergedHooks, plugins.Config)
		}()
	}

	return LoadedHooksConfig{
		Hooks:    withoutDisabledHooks(mergedHooks, LoadDisabledHookIdentities(cwd, homeDir)),
		Disabled: disabled,
	}
}

// GetMatchingHookGroups 返回指定事件与 matcher 值匹配的 hook 组。
// matcherValue 为 nil 表示事件无 matcher 字段，此时所有组都匹配。
func GetMatchingHookGroups(config HooksConfig, eventName string, matcherValue *string) []HookMatcherGroup {
	groups, ok := config[eventName]
	if !ok {
		return nil
	}
	matched := make([]HookMatcherGroup, 0, len(groups))
	for _, group := range groups {
		if group.Matcher == "" || group.Matcher == "*" {
			matched = append(matched, group)
			continue
		}
		if matcherValue == nil {
			matched = append(matched, group)
			continue
		}
		re, err := regexp.Compile(group.Matcher)
		if err != nil {
			util.SessionLog.Warn(fmt.Sprintf("Invalid hook matcher regex %q for event %s:", group.Matcher, eventName), map[string]any{"error": err.Error()})
			continue
		}
		if re.MatchString(*matcherValue) {
			matched = append(matched, group)
		}
	}
	return matched
}
