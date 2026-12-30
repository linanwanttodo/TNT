// 操作者对每个子 agent 的偏好：是否允许派发、运行在哪个配置模型上、思考等级。
// 引擎（派发、列表）和设置页读同一份统一设置，所以界面上的开关真正改变一轮的行为。
// key 含来源以防同名冲突：builtin:<name>、plugin:<id>、markdown:<scope>:<name>。
//
// 来源：core/subagent/agentState.ts
package subagent

import (
	"sort"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/config"
)

// SubagentPreference 是单个子 agent 的偏好。
type SubagentPreference struct {
	Enabled      *bool   `json:"enabled,omitempty"`
	Model        *string `json:"model,omitempty"`
	ThoughtLevel *string `json:"thoughtLevel,omitempty"`
}

const MAX_ENTRIES = 500

type subagentStateFile struct {
	agents map[string]SubagentPreference
}

func readSubagentState() subagentStateFile {
	state := subagentStateFile{agents: map[string]SubagentPreference{}}
	raw, ok := config.ReadSettingsSection("subagents")
	if !ok || raw == nil {
		return state
	}
	agentsMap, ok := raw.(map[string]any)
	if !ok {
		return state
	}
	for key, value := range agentsMap {
		entry, ok := value.(map[string]any)
		if !ok {
			continue
		}
		preference := SubagentPreference{}
		if enabled, ok := entry["enabled"].(bool); ok {
			preference.Enabled = &enabled
		}
		if model, ok := entry["model"].(string); ok && model != "" {
			preference.Model = &model
		}
		if level, ok := entry["thoughtLevel"].(string); ok && level != "" {
			preference.ThoughtLevel = &level
		}
		state.agents[key] = preference
	}
	return state
}

func writeSubagentState(state subagentStateFile) {
	keys := make([]string, 0, len(state.agents))
	for key := range state.agents {
		keys = append(keys, key)
	}
	// TS 保留插入顺序并 slice(-MAX_ENTRIES)；Go map 无序，按 key 排序取最后 500 条保持确定性。
	sort.Strings(keys)
	if len(keys) > MAX_ENTRIES {
		keys = keys[len(keys)-MAX_ENTRIES:]
	}
	out := make(map[string]any, len(keys))
	for _, key := range keys {
		preference := state.agents[key]
		entry := map[string]any{}
		if preference.Enabled != nil {
			entry["enabled"] = *preference.Enabled
		}
		if preference.Model != nil && *preference.Model != "" {
			entry["model"] = *preference.Model
		}
		if preference.ThoughtLevel != nil && *preference.ThoughtLevel != "" {
			entry["thoughtLevel"] = *preference.ThoughtLevel
		}
		out[key] = entry
	}
	config.WriteSettingsSection("subagents", out)
}

// GetSubagentPreference 返回某子 agent 的偏好。
func GetSubagentPreference(key string) SubagentPreference {
	return readSubagentState().agents[key]
}

// IsSubagentEnabled 报告子 agent 是否启用（默认启用）。
func IsSubagentEnabled(key string) bool {
	preference, ok := readSubagentState().agents[key]
	if !ok || preference.Enabled == nil {
		return true
	}
	return *preference.Enabled
}

// SetSubagentEnabled 设置子 agent 启用开关。
func SetSubagentEnabled(key string, enabled bool) {
	state := readSubagentState()
	preference := state.agents[key]
	preference.Enabled = &enabled
	state.agents[key] = preference
	writeSubagentState(state)
}

// RemoveSubagentPreference 删除某子 agent 的偏好。
func RemoveSubagentPreference(key string) {
	state := readSubagentState()
	if _, ok := state.agents[key]; !ok {
		return
	}
	delete(state.agents, key)
	writeSubagentState(state)
}

// SubagentModelOverride 是模型覆盖输入。
type SubagentModelOverride struct {
	Model        string
	ThoughtLevel string
}

// SetSubagentModelOverride 设置或清除子 agent 的模型/思考等级覆盖。
func SetSubagentModelOverride(key string, override *SubagentModelOverride) {
	state := readSubagentState()
	existing := state.agents[key]
	next := SubagentPreference{Enabled: existing.Enabled}
	if override != nil {
		if override.Model != "" {
			model := override.Model
			next.Model = &model
		}
		if override.ThoughtLevel != "" {
			level := override.ThoughtLevel
			next.ThoughtLevel = &level
		}
	}
	if next.Enabled == nil && next.Model == nil && next.ThoughtLevel == nil {
		delete(state.agents, key)
	} else {
		state.agents[key] = next
	}
	writeSubagentState(state)
}

// SubagentStateKey 生成偏好 key。
func SubagentStateKey(source, name string, scope ...string) string {
	switch source {
	case "builtin":
		return "builtin:" + strings.ToLower(name)
	case "plugin":
		return "plugin:" + name
	default:
		scopeValue := "user"
		if len(scope) > 0 && scope[0] != "" {
			scopeValue = scope[0]
		}
		return "markdown:" + scopeValue + ":" + strings.ToLower(name)
	}
}
