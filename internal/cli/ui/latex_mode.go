// 是否把叙述里的 `$...$` 数学转换成 Unicode 的全局开关。
//
// Whether narration turns `$...$` math into Unicode.
//
// Native and on by default: math in the transcript renders wherever it
// appears, with no command to run first. The saved setting exists only for a
// reader who wants the raw LaTeX source, set as `"latexMath": "off"` in a
// settings file.
//
// A tiny external store, like `editorMode.ts`: the transcript reads it without
// threading a prop through the component tree.
//
// 来源：extensions/cli/src/ui/latexMode.ts
package ui

import (
	"strings"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core/settings"
)

const latexMathSettingsKey = "latexMath"

var (
	latexModeMu sync.Mutex
	// latexMathEnabled 为 nil 时表示尚未读取设置。
	latexMathEnabled *bool
	// readLatexMathSetting 是测试替换点（对应 TS 测试里的 vi.mock）。
	readLatexMathSetting = func() (string, bool) {
		return settings.ReadSettingsString(latexMathSettingsKey, "", "")
	}
)

// ParseLatexMode 解析持久化设置；无法识别的值返回 ok=false。
func ParseLatexMode(value string) (enabled bool, ok bool) {
	normalized := strings.ToLower(strings.TrimSpace(value))
	if normalized == "on" || normalized == "true" || normalized == "enabled" {
		return true, true
	}
	if normalized == "off" || normalized == "false" || normalized == "disabled" {
		return false, true
	}
	return false, false
}

// IsLatexMathEnabled 返回生效的模式；首次调用时读取保存的设置，
// 让一次会话里的选择延续到下一次。
func IsLatexMathEnabled() bool {
	latexModeMu.Lock()
	defer latexModeMu.Unlock()
	if latexMathEnabled == nil {
		value := true
		if persisted, ok := readLatexMathSetting(); ok {
			if parsed, valid := ParseLatexMode(persisted); valid {
				value = parsed
			}
		}
		latexMathEnabled = &value
	}
	return *latexMathEnabled
}

// SetLatexMathEnabled 设置当前生效值。
func SetLatexMathEnabled(next bool) {
	latexModeMu.Lock()
	defer latexModeMu.Unlock()
	latexMathEnabled = &next
}

// ResetLatexMathForTests 是测试缝：忘掉当前值，下一次读取回到设置。
func ResetLatexMathForTests() {
	latexModeMu.Lock()
	defer latexModeMu.Unlock()
	latexMathEnabled = nil
}
