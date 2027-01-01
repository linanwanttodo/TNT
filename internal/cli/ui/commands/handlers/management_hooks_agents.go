// /hooks 与 /agents：列出来自 settings 与插件的 hooks，按编号启用/禁用；
// 列出内置、markdown 与插件 agents。
//
// 来源：extensions/cli/src/ui/commands/handlers/managementHooksAgents.ts
package handlers

import (
	"encoding/json"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/hooks"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/plugins"
	"github.com/linanwanttodo/TNT/internal/core/settings"
	"github.com/linanwanttodo/TNT/internal/core/subagent"
)

// ---------------------------------------------------------------------------
// /hooks
// ---------------------------------------------------------------------------

// ListedHook 是列表里的一条 hook（对应 TS ListedHook）。
type ListedHook struct {
	Event       string
	Matcher     string
	Handler     hooks.HookHandler
	Source      string
	Identity    string
	Disabled    bool
	DeclaredOff bool
}

func hookTarget(handler hooks.HookHandler) string {
	switch handler.Type {
	case "command":
		return handler.Command
	case "http":
		return handler.URL
	default:
		return handler.Prompt
	}
}

func handlerFromMap(raw map[string]any) (hooks.HookHandler, bool) {
	encoded, err := json.Marshal(raw)
	if err != nil {
		return hooks.HookHandler{}, false
	}
	var handler hooks.HookHandler
	if err := json.Unmarshal(encoded, &handler); err != nil {
		return hooks.HookHandler{}, false
	}
	return handler, true
}

// ListHooks 返回加载器会合并的全部 hook（按加载顺序）及其来源。
func ListHooks(deps ManagementDeps) []ListedHook {
	cwd := CwdOf(deps)
	disabledIdentities := hooks.LoadDisabledHookIdentities(cwd, deps.HomeDir)
	listed := []ListedHook{}
	collect := func(rawHooks map[string]any, source string) {
		if rawHooks == nil {
			return
		}
		events := []string{}
		seen := map[string]bool{}
		for _, eventName := range hooks.HookEventNames {
			event := string(eventName)
			if _, ok := rawHooks[event]; ok {
				events = append(events, event)
				seen[event] = true
			}
		}
		for event := range rawHooks {
			if !seen[event] {
				events = append(events, event)
			}
		}
		for _, event := range events {
			groups, ok := rawHooks[event].([]any)
			if !ok {
				continue
			}
			for _, rawGroup := range groups {
				group, ok := rawGroup.(map[string]any)
				if !ok {
					continue
				}
				matcher, _ := group["matcher"].(string)
				handlers, _ := group["hooks"].([]any)
				for _, rawHandler := range handlers {
					handlerMap, ok := rawHandler.(map[string]any)
					if !ok {
						continue
					}
					handler, ok := handlerFromMap(handlerMap)
					if !ok {
						continue
					}
					identity := hooks.HookIdentity(event, matcher, handler)
					_, disabled := disabledIdentities[identity]
					listed = append(listed, ListedHook{
						Event:       event,
						Matcher:     matcher,
						Handler:     handler,
						Source:      source,
						Identity:    identity,
						Disabled:    disabled,
						DeclaredOff: handler.Enabled != nil && !*handler.Enabled,
					})
				}
			}
		}
	}

	for _, file := range settings.GetEffectiveSettingsFilePaths(cwd, deps.HomeDir) {
		loaded := settings.ReadSettingsFile(file)
		if loaded == nil {
			continue
		}
		rawHooks, _ := loaded["hooks"].(map[string]any)
		collect(rawHooks, LayerLabel(file, cwd)+": "+file)
	}
	// 坏掉的插件树不应把整个列表带倒。
	if pluginResult, err := loadAllPluginsSafe(); err == nil {
		collect(pluginHooksConfigMap(pluginResult.Hooks.Config), "plugin")
	}
	return listed
}

func loadAllPluginsSafe() (result plugins.PluginLoadResult, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = recoveredError{}
		}
	}()
	return plugins.LoadAllPlugins(), nil
}

type recoveredError struct{}

func (recoveredError) Error() string { return "plugin load panicked" }

// pluginHooksConfigMap 把插件 hooks 配置投影成 settings 风格 map。
func pluginHooksConfigMap(config hooks.HooksConfig) map[string]any {
	encoded, err := json.Marshal(config)
	if err != nil {
		return nil
	}
	var decoded map[string]any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		return nil
	}
	return decoded
}

// HandleHooks 处理 /hooks list|enable|disable。
func HandleHooks(args []string, depsArgs ...ManagementDeps) SlashCommandResult {
	deps := firstDeps(depsArgs)
	sub := "list"
	if len(args) > 0 && args[0] != "" {
		sub = strings.ToLower(strings.TrimSpace(args[0]))
	}
	listed := ListHooks(deps)

	if sub == "enable" || sub == "disable" {
		rawIndex := ""
		if len(args) > 1 {
			rawIndex = args[1]
		}
		index, ok := jsParseInt(rawIndex)
		var hook *ListedHook
		if ok && index >= 1 && index <= len(listed) {
			hook = &listed[index-1]
		}
		if hook == nil {
			return SlashCommandResult{
				Output:    i18n.T("hooks.toggleUsage", map[string]any{"sub": sub}),
				LocalOnly: true,
			}
		}
		if sub == "enable" && hook.DeclaredOff && !hook.Disabled {
			return SlashCommandResult{
				Output:    i18n.T("hooks.declaredOff", map[string]any{"index": index, "source": hook.Source}),
				LocalOnly: true,
			}
		}
		file := settings.GetUserSettingsPath(deps.HomeDir)
		loaded := settings.ReadSettingsFile(file)
		if loaded == nil {
			loaded = map[string]any{}
		}
		current := []string{}
		if existing, ok := loaded[hooks.DisabledHooksKey].([]any); ok {
			for _, entry := range existing {
				if text, ok := entry.(string); ok {
					current = append(current, text)
				}
			}
		}
		next := []string{}
		if sub == "disable" {
			seen := map[string]bool{}
			for _, entry := range append(append([]string{}, current...), hook.Identity) {
				if !seen[entry] {
					seen[entry] = true
					next = append(next, entry)
				}
			}
		} else {
			for _, entry := range current {
				if entry != hook.Identity {
					next = append(next, entry)
				}
			}
		}
		_ = settings.WriteSettingsValue(file, hooks.DisabledHooksKey, next)
		actionKey := "hooks.action.enabled"
		if sub == "disable" {
			actionKey = "hooks.action.disabled"
		}
		return SlashCommandResult{
			Output: i18n.T("hooks.toggled", map[string]any{
				"action": i18n.T(actionKey, nil),
				"index":  index,
				"event":  hook.Event,
				"target": hookTarget(hook.Handler),
			}),
			LocalOnly: true,
		}
	}

	if len(listed) == 0 {
		return SlashCommandResult{Output: i18n.T("hooks.none", nil), LocalOnly: true}
	}
	lines := make([]string, 0, len(listed))
	for i, hook := range listed {
		stateKey := "hooks.state.enabled"
		if hook.Disabled || hook.DeclaredOff {
			stateKey = "hooks.state.disabled"
		}
		matcher := ""
		if hook.Matcher != "" {
			matcher = " [" + hook.Matcher + "]"
		}
		lines = append(lines, i18n.T("hooks.row", map[string]any{
			"index":   i + 1,
			"event":   hook.Event,
			"matcher": matcher,
			"type":    hook.Handler.Type,
			"target":  hookTarget(hook.Handler),
			"state":   i18n.T(stateKey, nil),
			"source":  hook.Source,
		}))
	}
	out := []string{i18n.T("cmd.hooks.list", nil)}
	out = append(out, lines...)
	out = append(out, i18n.T("hooks.toggleHint", nil))
	return SlashCommandResult{Output: strings.Join(out, "\n"), LocalOnly: true}
}

// ---------------------------------------------------------------------------
// /agents
// ---------------------------------------------------------------------------

// HandleAgents 列出内置、markdown 与插件 agents。
func HandleAgents(_ []string, depsArgs ...ManagementDeps) SlashCommandResult {
	deps := firstDeps(depsArgs)
	cwd := CwdOf(deps)
	lines := []string{}

	for _, agent := range subagent.BUILT_IN_AGENTS {
		enabled := subagent.IsSubagentEnabled(subagent.SubagentStateKey("builtin", agent.Name))
		disabled := ""
		if !enabled {
			disabled = i18n.T("agents.disabled", nil)
		}
		lines = append(lines, i18n.T("agents.builtin", map[string]any{
			"name":        agent.Name,
			"disabled":    disabled,
			"description": agent.Description,
		}))
	}
	for _, agent := range subagent.LoadMarkdownAgents(cwd, deps.HomeDir) {
		enabled := subagent.MarkdownAgentIsEnabled(&agent)
		disabled := ""
		if !enabled {
			disabled = i18n.T("agents.disabled", nil)
		}
		lines = append(lines, i18n.T("agents.markdown", map[string]any{
			"name":        agent.Name,
			"scope":       agent.Scope,
			"disabled":    disabled,
			"description": agent.Description,
			"path":        agent.Path,
		}))
	}
	// 插件 agents 是三个来源之一；坏掉的树保留其余两个。
	if pluginResult, err := loadAllPluginsSafe(); err == nil {
		for _, agent := range pluginResult.Agents {
			lines = append(lines, i18n.T("agents.plugin", map[string]any{
				"name":        agent.Name,
				"description": agent.Description,
			}))
		}
	}
	return SlashCommandResult{Output: strings.Join(lines, "\n"), OpenReport: true, ReportTitle: i18n.T("agents.title", nil)}
}
