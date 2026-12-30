// ACP 会话配置项：模型、权限模式与思考深度的下拉选项及其校验/应用；
// 模式与思考深度与 /think、session/set_mode 共用同一来源。
// 来源：extensions/cli/src/acp/configOptions.ts
package acp

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/settings"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
)

// ACPMode 是可选权限模式条目。
type ACPMode struct {
	ID   permissions.PermissionMode `json:"id"`
	Name string                     `json:"name"`
}

// ACPModes 是 ACP 客户端可选的权限模式（选择器顺序）。
var ACPModes = []ACPMode{
	{ID: permissions.PermissionModeDefault, Name: "Ask"},
	{ID: permissions.PermissionModePlan, Name: "Plan"},
	{ID: permissions.PermissionModeAuto, Name: "Auto"},
	{ID: permissions.PermissionModeBypassPermissions, Name: "YOLO"},
}

// ACPModeIDs 是 ACP 模式 id 集合。
var ACPModeIDs = func() map[permissions.PermissionMode]bool {
	set := map[permissions.PermissionMode]bool{}
	for _, mode := range ACPModes {
		set[mode.ID] = true
	}
	return set
}()

// SessionMode 是一个模式条目。
type SessionMode struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// SessionModeState 是会话模式状态。
type SessionModeState struct {
	CurrentModeID  string        `json:"currentModeId"`
	AvailableModes []SessionMode `json:"availableModes"`
}

// ModeState 返回模式状态（未知模式回退 default）。
func ModeState(mode permissions.PermissionMode) SessionModeState {
	current := "default"
	if ACPModeIDs[mode] {
		current = string(mode)
	}
	available := make([]SessionMode, 0, len(ACPModes))
	for _, entry := range ACPModes {
		available = append(available, SessionMode{ID: string(entry.ID), Name: entry.Name})
	}
	return SessionModeState{CurrentModeID: current, AvailableModes: available}
}

// ParseModeID 校验来自 session/set_mode 或配置项的模式 id。
func ParseModeID(value any) (permissions.PermissionMode, error) {
	normalized := permissions.NormalizePermissionMode(value)
	if normalized != nil && ACPModeIDs[*normalized] {
		return *normalized, nil
	}
	return "", InvalidParams(fmt.Sprintf("Unknown mode: %v", value))
}

var thoughtLevelNames = map[session.ReasoningDepth]string{
	session.ReasoningDefault: "Default",
	session.ReasoningOff:     "Off",
	session.ReasoningLow:     "Low",
	session.ReasoningMedium:  "Medium",
	session.ReasoningHigh:    "High",
	session.ReasoningXHigh:   "Extra high",
	session.ReasoningMax:     "Max",
}

// ThoughtLevelOption 是思考深度选项。
type ThoughtLevelOption struct {
	Value session.ReasoningDepth `json:"value"`
	Name  string                 `json:"name"`
}

// ThoughtLevelOptions 是 /think 接受的全部深度（default 领先）。
var ThoughtLevelOptions = func() []ThoughtLevelOption {
	options := []ThoughtLevelOption{{Value: session.ReasoningDefault, Name: thoughtLevelNames[session.ReasoningDefault]}}
	for _, value := range session.ReasoningDepthValues {
		options = append(options, ThoughtLevelOption{Value: value, Name: thoughtLevelNames[value]})
	}
	return options
}()

var thoughtLevelIDs = func() map[string]bool {
	set := map[string]bool{}
	for _, option := range ThoughtLevelOptions {
		set[string(option.Value)] = true
	}
	return set
}()

// EffectiveThoughtLevel 返回下一次请求生效的思考深度，与 /think 一致。
func EffectiveThoughtLevel(model *schemas.ModelConfig) session.ReasoningDepth {
	session.RestoreReasoningOverride()
	if override := session.GetReasoningOverride(); override != nil && *override != session.ReasoningDefault {
		return *override
	}
	if model != nil && model.DefaultCompletionOptions != nil {
		options := model.DefaultCompletionOptions
		if options.Reasoning != nil && !*options.Reasoning {
			return session.ReasoningOff
		}
		effort := ""
		if options.ReasoningEffort != nil {
			effort = *options.ReasoningEffort
		}
		if depth := session.ParseReasoningDepth(effort); depth != nil {
			return *depth
		}
	}
	return session.ReasoningDefault
}

// 设置写入钩子（测试可替换）。
var (
	GetProjectSettingsPathHook = func() string {
		cwd, _ := osGetwd()
		return settings.GetProjectSettingsPath(cwd)
	}
	WriteSettingsValueHook = func(filePath, key string, value any) error {
		return settings.WriteSettingsValue(filePath, key, value)
	}
)

// ApplyThoughtLevel 固定思考深度：先写项目设置，再改内存覆盖，确保失败不半生效。
func ApplyThoughtLevel(depth session.ReasoningDepth) error {
	if err := WriteSettingsValueHook(GetProjectSettingsPathHook(), "reasoningEffort", string(depth)); err != nil {
		return err
	}
	session.SetReasoningOverride(&depth)
	return nil
}

// ConfigOptionModel 是配置项里的模型条目。
type ConfigOptionModel struct {
	Index    int    `json:"index"`
	Name     string `json:"name"`
	Provider string `json:"provider"`
}

// SelectOption 是下拉项。
type SelectOption struct {
	Value string `json:"value"`
	Name  string `json:"name"`
}

// SessionConfigOption 是 ACP 会话配置项。
type SessionConfigOption struct {
	Type         string         `json:"type"`
	ID           string         `json:"id"`
	Name         string         `json:"name"`
	Category     string         `json:"category"`
	CurrentValue string         `json:"currentValue"`
	Options      []SelectOption `json:"options"`
}

// BuildConfigOptionsInput 是建配置项输入。
type BuildConfigOptionsInput struct {
	Models            []ConfigOptionModel
	CurrentModelIndex int
	Mode              permissions.PermissionMode
	ThoughtLevel      session.ReasoningDepth
}

// BuildConfigOptions 构造会话配置项：模型、模式、思考深度。
func BuildConfigOptions(input BuildConfigOptionsInput) []SessionConfigOption {
	options := []SessionConfigOption{}
	if len(input.Models) > 0 {
		current := input.CurrentModelIndex
		if current < 0 {
			current = 0
		}
		modelOptions := make([]SelectOption, 0, len(input.Models))
		for _, model := range input.Models {
			modelOptions = append(modelOptions, SelectOption{
				Value: strconv.Itoa(model.Index),
				Name:  fmt.Sprintf("%s (%s)", model.Name, model.Provider),
			})
		}
		options = append(options, SessionConfigOption{
			Type:         "select",
			ID:           "model",
			Name:         "Model",
			Category:     "model",
			CurrentValue: strconv.Itoa(current),
			Options:      modelOptions,
		})
	}
	modeOptions := make([]SelectOption, 0, len(ACPModes))
	for _, mode := range ACPModes {
		modeOptions = append(modeOptions, SelectOption{Value: string(mode.ID), Name: mode.Name})
	}
	modeCurrent := "default"
	if ACPModeIDs[input.Mode] {
		modeCurrent = string(input.Mode)
	}
	options = append(options, SessionConfigOption{
		Type:         "select",
		ID:           "mode",
		Name:         "Mode",
		Category:     "mode",
		CurrentValue: modeCurrent,
		Options:      modeOptions,
	})
	thoughtOptions := make([]SelectOption, 0, len(ThoughtLevelOptions))
	for _, option := range ThoughtLevelOptions {
		thoughtOptions = append(thoughtOptions, SelectOption{Value: string(option.Value), Name: option.Name})
	}
	options = append(options, SessionConfigOption{
		Type:         "select",
		ID:           "thought_level",
		Name:         "Thought level",
		Category:     "thought_level",
		CurrentValue: string(input.ThoughtLevel),
		Options:      thoughtOptions,
	})
	return options
}

// ApplyConfigOptionDeps 是应用配置项需要的回调。
type ApplyConfigOptionDeps struct {
	AvailableModelCount int
	SwitchModel         func(index int) error
	SwitchMode          func(mode permissions.PermissionMode)
	SetThoughtLevel     func(depth session.ReasoningDepth)
}

// AppliedConfigOption 是应用结果：只填对应字段。
type AppliedConfigOption struct {
	ConfigID     string                     `json:"configId"`
	ModelIndex   int                        `json:"modelIndex,omitempty"`
	Mode         permissions.PermissionMode `json:"mode,omitempty"`
	ThoughtLevel session.ReasoningDepth     `json:"thoughtLevel,omitempty"`
}

var modelIndexPattern = regexp.MustCompile("^\\d+$")

// ApplyConfigOption 校验并应用一个 session/set_config_option 请求。
func ApplyConfigOption(configID string, value any, deps ApplyConfigOptionDeps) (AppliedConfigOption, error) {
	switch configID {
	case "model":
		text, ok := value.(string)
		if !ok || !modelIndexPattern.MatchString(text) {
			return AppliedConfigOption{}, InvalidParams(fmt.Sprintf("Invalid model index: %v", value))
		}
		index, err := strconv.Atoi(text)
		if err != nil || index >= deps.AvailableModelCount {
			return AppliedConfigOption{}, InvalidParams(fmt.Sprintf("Invalid model index: %s", text))
		}
		if deps.SwitchModel != nil {
			if err := deps.SwitchModel(index); err != nil {
				return AppliedConfigOption{}, err
			}
		}
		return AppliedConfigOption{ConfigID: "model", ModelIndex: index}, nil
	case "mode":
		mode, err := ParseModeID(value)
		if err != nil {
			return AppliedConfigOption{}, err
		}
		if deps.SwitchMode != nil {
			deps.SwitchMode(mode)
		}
		return AppliedConfigOption{ConfigID: "mode", Mode: mode}, nil
	case "thought_level":
		text, ok := value.(string)
		if !ok || !thoughtLevelIDs[text] {
			return AppliedConfigOption{}, InvalidParams(fmt.Sprintf("Invalid thought level: %v", value))
		}
		level := session.ReasoningDepth(text)
		if deps.SetThoughtLevel != nil {
			deps.SetThoughtLevel(level)
		}
		return AppliedConfigOption{ConfigID: "thought_level", ThoughtLevel: level}, nil
	default:
		return AppliedConfigOption{}, InvalidParams(fmt.Sprintf("Unknown config option: %s", configID))
	}
}

func osGetwd() (string, error) { return os.Getwd() }

var _ = strings.TrimSpace
