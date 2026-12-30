// 工作区记忆的开关设置（统一 settings.json 的 memory 段）。
// 关闭开关时磁盘上的记忆文件仍保留。
//
// 来源：core/utils/memoryState.ts
package utils

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// shortcut: core/config/settingsState.go（03.2）落盘前在此内联读写 settings.json，
// 落盘后这两个本地函数可换成 config.ReadSettingsSection / WriteSettingsSection。
func settingsFilePath() string {
	return filepath.Join(util.GlobalDir(""), "settings.json")
}

// readSettingsSectionLocal 读取 settings.json 的某个段；文件缺失返回空 map，
// 文件损坏或根不是对象时返回 nil（写方不得覆盖用户可修复的文件）。
func readSettingsSectionLocal(key string) map[string]any {
	raw, err := os.ReadFile(settingsFilePath())
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]any{}
		}
		return nil
	}
	var parsed any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil
	}
	root, ok := parsed.(map[string]any)
	if !ok || root == nil {
		return nil
	}
	section, ok := root[key].(map[string]any)
	if !ok || section == nil {
		return map[string]any{}
	}
	return section
}

// writeSettingsSectionLocal 写回 settings.json 的某个段；损坏的文件拒绝覆盖。
func writeSettingsSectionLocal(key string, value map[string]any) {
	file := settingsFilePath()
	root := map[string]any{}
	raw, err := os.ReadFile(file)
	if err == nil {
		var parsed any
		if json.Unmarshal(raw, &parsed) == nil {
			if existing, ok := parsed.(map[string]any); ok && existing != nil {
				root = existing
			} else {
				Error(i18n.T("settings.malformedFileRefuse", map[string]any{"path": file}))
				return
			}
		} else {
			Error(i18n.T("settings.malformedFileRefuse", map[string]any{"path": file}))
			return
		}
	} else if !os.IsNotExist(err) {
		return
	}
	root[key] = value
	encoded, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return
	}
	// 开关类是尽力而为：只读 home 保留默认值。
	_ = util.WriteFileAtomically(file, string(encoded)+"\n")
}

// IsMemoryEnabled 返回 memory.enabled 是否开启（缺省开启）。
func IsMemoryEnabled() bool {
	section := readSettingsSectionLocal("memory")
	if enabled, ok := section["enabled"].(bool); ok && !enabled {
		return false
	}
	return true
}

// SetMemoryEnabled 只改写 memory 段的 enabled 键，保留 recall 等其它设置。
func SetMemoryEnabled(enabled bool) {
	current := readSettingsSectionLocal("memory")
	if current == nil {
		return
	}
	current["enabled"] = enabled
	writeSettingsSectionLocal("memory", current)
}

// IsMemoryRecallEnabled 返回 recall 开关（缺省开启）。
func IsMemoryRecallEnabled() bool {
	section := readSettingsSectionLocal("memory")
	if recall, ok := section["recall"].(bool); ok && !recall {
		return false
	}
	return true
}

// MaxRecallSetting 是单会话可注入记忆条数的上限。
const MaxRecallSetting = 10

// SetMemoryRecallEnabled 设置 recall 开关。
func SetMemoryRecallEnabled(enabled bool) {
	current := readSettingsSectionLocal("memory")
	if current == nil {
		return
	}
	current["recall"] = enabled
	writeSettingsSectionLocal("memory", current)
}

// SetMemoryMaxRecall 设置单会话最多注入的记忆条数（写入时不做裁剪，读取时裁剪）。
func SetMemoryMaxRecall(maxRecall int) {
	current := readSettingsSectionLocal("memory")
	if current == nil {
		return
	}
	current["maxRecall"] = maxRecall
	writeSettingsSectionLocal("memory", current)
}

// clampsSettingInt 模拟 TS 的 Number()/parseInt + Math.floor + clamp 语义。
func parseSettingInt(raw any) (int, bool) {
	switch value := raw.(type) {
	case float64:
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return 0, false
		}
		return int(math.Floor(value)), true
	case int:
		return value, true
	case json.Number:
		parsed, err := value.Float64()
		if err != nil {
			return 0, false
		}
		return int(math.Floor(parsed)), true
	case string:
		trimmed := strings.TrimSpace(value)
		end := 0
		for end < len(trimmed) && (trimmed[end] == '-' || trimmed[end] == '+' || (trimmed[end] >= '0' && trimmed[end] <= '9')) {
			end++
		}
		parsed, err := strconv.ParseInt(trimmed[:end], 10, 64)
		if err != nil {
			return 0, false
		}
		return int(parsed), true
	}
	return 0, false
}

// MemoryMaxRecall 返回单会话可注入的记忆条数，默认 5，夹在 [0, MaxRecallSetting]。
func MemoryMaxRecall() int {
	raw := readSettingsSectionLocal("memory")["maxRecall"]
	parsed, ok := parseSettingInt(raw)
	if !ok {
		return 5
	}
	return min(max(parsed, 0), MaxRecallSetting)
}

// IsMemoryAutoEnabled 返回 memory.auto 是否开启（缺省开启）。
func IsMemoryAutoEnabled() bool {
	section := readSettingsSectionLocal("memory")
	if auto, ok := section["auto"].(bool); ok && !auto {
		return false
	}
	return true
}

// SetMemoryAutoEnabled 设置 memory.auto 开关。
func SetMemoryAutoEnabled(auto bool) {
	current := readSettingsSectionLocal("memory")
	if current == nil {
		return
	}
	current["auto"] = auto
	writeSettingsSectionLocal("memory", current)
}

// IsMemoryModelEnabled 返回 memory.model 开关（缺省关闭，仅 true 时开启）。
func IsMemoryModelEnabled() bool {
	section := readSettingsSectionLocal("memory")
	model, ok := section["model"].(bool)
	return ok && model
}

// SetMemoryModelEnabled 设置 memory.model 开关。
func SetMemoryModelEnabled(model bool) {
	current := readSettingsSectionLocal("memory")
	if current == nil {
		return
	}
	current["model"] = model
	writeSettingsSectionLocal("memory", current)
}

const (
	// MaxModelCallsSetting 是每日模型调用次数的上限。
	MaxModelCallsSetting = 50
	// DefaultModelCallsPerDay 是每日模型调用次数的默认值。
	DefaultModelCallsPerDay = 4
)

// MemoryModelDailyLimit 返回每日模型调用上限，默认 4，夹在 [0, MaxModelCallsSetting]。
func MemoryModelDailyLimit() int {
	raw := readSettingsSectionLocal("memory")["modelDailyLimit"]
	parsed, ok := parseSettingInt(raw)
	if !ok {
		return DefaultModelCallsPerDay
	}
	return min(max(parsed, 0), MaxModelCallsSetting)
}
