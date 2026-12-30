// 共享命令行 flag 处理：解析权限模式、兼容旧别名，并汇总权限覆盖项。
// 供 TUI 与 headless 两条路径共用，避免各自重复解析导致行为漂移。
//
// 来源：extensions/cli/src/config/flagProcessor.ts
package config

import (
	"errors"
	"os"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// PermissionMode 是权限模式取值，与 core/permissions/types.ts 的联合类型一致。
// shortcut: core/permissions（batch 09）尚未落盘，先在本包内保留等价定义；落盘后改为引用。
type PermissionMode string

const (
	PermissionModeDefault           PermissionMode = "default"
	PermissionModePlan              PermissionMode = "plan"
	PermissionModeAuto              PermissionMode = "auto"
	PermissionModeBypassPermissions PermissionMode = "bypassPermissions"
	PermissionModeDontAsk           PermissionMode = "dontAsk"
)

// PermissionModes 是 --permission-mode 与 settings defaultMode 接受的全部值。
var PermissionModes = []PermissionMode{
	PermissionModeDefault,
	PermissionModePlan,
	PermissionModeAuto,
	PermissionModeBypassPermissions,
	PermissionModeDontAsk,
}

// permissionModeAliases 是交互模式的用户别名。
var permissionModeAliases = map[string]PermissionMode{
	"ask":         PermissionModeDefault,
	"yolo":        PermissionModeBypassPermissions,
	"acceptEdits": PermissionModeDefault,
}

// NormalizePermissionMode 把规范化取值或别名解析成 PermissionMode；无法识别返回 nil。
func NormalizePermissionMode(value string) *PermissionMode {
	for _, mode := range PermissionModes {
		if string(mode) == value {
			resolved := mode
			return &resolved
		}
	}
	if resolved, ok := permissionModeAliases[value]; ok {
		return &resolved
	}
	return nil
}

// PermissionOverrides 是传给权限服务的命令行覆盖项。
type PermissionOverrides struct {
	Allow   []string
	Ask     []string
	Exclude []string
	Mode    *PermissionMode
}

// ProcessedFlags 是处理完所有命令行 flag 后的统一结构。
type ProcessedFlags struct {
	Mode                *PermissionMode
	Warnings            []string
	PermissionOverrides PermissionOverrides
}

// ModeInput 是模式解析输入；空字符串表示未提供对应 flag。
type ModeInput struct {
	PermissionMode             string
	Readonly                   bool
	Auto                       bool
	Mode                       string
	DangerouslySkipPermissions bool
	SettingsDefaultMode        string
	Env                        map[string]string
}

// CommandFlagOptions 是 processCommandFlags 的入参。
type CommandFlagOptions struct {
	PermissionMode             string
	Readonly                   bool
	Auto                       bool
	Mode                       string
	DangerouslySkipPermissions bool
	Allow                      []string
	Ask                        []string
	Exclude                    []string
	Env                        map[string]string
}

// legacyModeAliases 是旧 --mode 取值到规范模式的映射。
var legacyModeAliases = map[string]PermissionMode{
	"agent": PermissionModeDefault,
	"plan":  PermissionModePlan,
	"auto":  PermissionModeBypassPermissions,
}

// stripPrefix 去掉 i18n 文案里的 "Error: " 前缀，保持与 TS 抛出的错误文本一致。
func stripPrefix(message string) string {
	return strings.TrimPrefix(message, "Error: ")
}

// requireKnownMode 解析 --permission-mode 的值；未知值返回错误。
func requireKnownMode(value string) (PermissionMode, error) {
	mode := NormalizePermissionMode(value)
	if mode == nil {
		return "", errors.New(stripPrefix(i18n.T("cli.invalidPermissionMode", map[string]any{"value": value})))
	}
	return *mode, nil
}

func lookupEnv(env map[string]string, key string) (string, bool) {
	if env != nil {
		value, ok := env[key]
		return value, ok
	}
	return os.LookupEnv(key)
}

// modeFromEnv 读取环境变量里的模式；TNT_PERMISSION_MODE 优先于 Claude 兼容变量。
func modeFromEnv(env map[string]string) (*PermissionMode, error) {
	value, ok := lookupEnv(env, "TNT_PERMISSION_MODE")
	if !ok {
		value, ok = lookupEnv(env, "CLAUDE_CODE_PERMISSION_MODE")
	}
	if !ok || value == "" {
		return nil, nil
	}
	mode, err := requireKnownMode(value)
	if err != nil {
		return nil, err
	}
	return &mode, nil
}

// requireSettingsMode 解析 settings.json 的 defaultMode；与 flag 共用同一张模式表。
func requireSettingsMode(value string) (PermissionMode, error) {
	mode := NormalizePermissionMode(value)
	if mode == nil {
		return "", errors.New(stripPrefix(i18n.T("settings.invalidDefaultMode", map[string]any{"value": value})))
	}
	return *mode, nil
}

// ResolveModeFromFlags 解析最终生效的权限模式，并带回调用方应打印的警告。
// 旧别名仍然可用，但会提示替代关系，避免静默改变用户意图。
func ResolveModeFromFlags(input ModeInput) (*PermissionMode, []string, error) {
	warnings := []string{}

	if input.Readonly && input.Auto {
		return nil, warnings, errors.New(i18n.T("cli.readonlyAutoConflict", nil))
	}
	if input.Mode != "" && (input.Readonly || input.Auto) {
		return nil, warnings, errors.New(stripPrefix(i18n.T("cli.modeConflictsWithReadonlyAuto", nil)))
	}
	if input.PermissionMode != "" && (input.Readonly || input.Auto || input.Mode != "") {
		return nil, warnings, errors.New(stripPrefix(i18n.T("cli.permissionModeConflicts", nil)))
	}

	if input.PermissionMode != "" {
		mode, err := requireKnownMode(input.PermissionMode)
		if err != nil {
			return nil, warnings, err
		}
		if mode == PermissionModeBypassPermissions && !input.DangerouslySkipPermissions {
			// TNT_PERMISSION_MODE 是门禁的“设置”一半；单独给 --permission-mode 还不够。
			envMode, _ := lookupEnv(input.Env, "TNT_PERMISSION_MODE")
			if envMode != "bypassPermissions" {
				return nil, warnings, errors.New(stripPrefix(i18n.T("cli.bypassModeRequiresFlag", nil)))
			}
		}
		if input.DangerouslySkipPermissions && mode != PermissionModeBypassPermissions {
			return nil, warnings, errors.New(stripPrefix(i18n.T("cli.permissionModeConflicts", nil)))
		}
		return &mode, warnings, nil
	}

	if input.DangerouslySkipPermissions {
		if input.Readonly || input.Auto || input.Mode != "" {
			return nil, warnings, errors.New(stripPrefix(i18n.T("cli.permissionModeConflicts", nil)))
		}
		mode := PermissionModeBypassPermissions
		return &mode, warnings, nil
	}

	if input.Mode != "" {
		mapped, ok := legacyModeAliases[input.Mode]
		if !ok {
			return nil, warnings, errors.New(stripPrefix(i18n.T("cli.invalidMode", map[string]any{"value": input.Mode})))
		}
		warnings = append(warnings, i18n.T("cli.deprecatedModeAlias", map[string]any{
			"from": "--mode " + input.Mode,
			"to":   mapped,
		}))
		return &mapped, warnings, nil
	}

	if input.Readonly {
		warnings = append(warnings, i18n.T("cli.deprecatedModeAlias", map[string]any{
			"from": "--readonly",
			"to":   "plan",
		}))
		mode := PermissionModePlan
		return &mode, warnings, nil
	}

	if input.Auto {
		warnings = append(warnings, i18n.T("cli.deprecatedModeAlias", map[string]any{
			"from": "--auto",
			"to":   "bypassPermissions",
		}))
		mode := PermissionModeBypassPermissions
		return &mode, warnings, nil
	}

	envMode, err := modeFromEnv(input.Env)
	if err != nil {
		return nil, warnings, err
	}
	if envMode != nil {
		return envMode, warnings, nil
	}

	if input.SettingsDefaultMode != "" {
		// 持久化的 bypassPermissions 本身就是显式设置，等同于 TNT_PERMISSION_MODE，无需 flag 再确认。
		mode, err := requireSettingsMode(input.SettingsDefaultMode)
		if err != nil {
			return nil, warnings, err
		}
		return &mode, warnings, nil
	}

	return nil, warnings, nil
}

// ConvertLegacyModeFlags 是只需要解析结果的旧调用方入口。
func ConvertLegacyModeFlags(readonly, auto bool, mode string) (*PermissionMode, error) {
	resolved, _, err := ResolveModeFromFlags(ModeInput{
		Readonly: readonly,
		Auto:     auto,
		Mode:     mode,
		Env:      map[string]string{},
	})
	return resolved, err
}

// BuildPermissionOverrides 组装传给服务初始化的权限覆盖项。
func BuildPermissionOverrides(allow, ask, exclude []string, mode *PermissionMode) PermissionOverrides {
	return PermissionOverrides{
		Allow:   allow,
		Ask:     ask,
		Exclude: exclude,
		Mode:    mode,
	}
}

// ProcessCommandFlags 把全部命令行 flag 处理成统一结构，作为 flag 处理的唯一入口。
func ProcessCommandFlags(options CommandFlagOptions, settingsDefaultMode string) (ProcessedFlags, error) {
	mode, warnings, err := ResolveModeFromFlags(ModeInput{
		PermissionMode:             options.PermissionMode,
		Readonly:                   options.Readonly,
		Auto:                       options.Auto,
		Mode:                       options.Mode,
		DangerouslySkipPermissions: options.DangerouslySkipPermissions,
		SettingsDefaultMode:        settingsDefaultMode,
		Env:                        options.Env,
	})
	if err != nil {
		return ProcessedFlags{}, err
	}
	overrides := BuildPermissionOverrides(options.Allow, options.Ask, options.Exclude, mode)
	return ProcessedFlags{
		Mode:                mode,
		Warnings:            warnings,
		PermissionOverrides: overrides,
	}, nil
}
