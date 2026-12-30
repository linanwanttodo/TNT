// 界面绘制的字形表，按终端类型分三套预设：unicode（现代终端）、ascii（只显示
// 七位字符）与 nerd（Nerd Font 码点）。TNT_SYMBOLS 选择预设，未知值回退 unicode。
//
// 来源：extensions/cli/src/ui/symbols.ts
package ui

import (
	"os"
	"runtime"
	"strings"
)

// SymbolSet 是界面字形集合。
type SymbolSet struct {
	// Selected 是可选择列表中的行标记。
	Selected string
	// Bullet 是实心标记，如状态点。
	Bullet string
	// Ring 是空心圈，如未完成项。
	Ring string
	// Check 是完成标记。
	Check string
	// Thinking 是思考中的标记。
	Thinking string
	// Spinner 是按顺序循环的旋转帧。
	Spinner []string
}

var unicodeSymbols = SymbolSet{
	Selected: "\u276F",
	Bullet:   "\u25CF",
	Ring:     "\u25CB",
	Check:    "\u2713",
	Thinking: "\u25D0",
	// gemini 圆点：braille 点块读作运动，每帧前进一格。
	Spinner: []string{
		"\u280B",
		"\u2819",
		"\u2839",
		"\u2838",
		"\u283C",
		"\u2834",
		"\u2826",
		"\u2827",
		"\u2807",
		"\u280F",
	},
}

var asciiSymbols = SymbolSet{
	Selected: ">",
	Bullet:   "*",
	Ring:     "o",
	Check:    "v",
	Thinking: "~",
	Spinner:  []string{"|", "/", "-", "\\"},
}

// Nerd Font 码点：chevron-right、circle、circle-o、半填充圆；旋转帧保持 braille
// （Nerd Font 都会 patch 它）。
var nerdSymbols = SymbolSet{
	Selected: "\uF054",
	Bullet:   "\uF111",
	Ring:     "\uF10C",
	Check:    "\uF00C",
	Thinking: "\uF042",
	Spinner:  unicodeSymbols.Spinner,
}

// SymbolPreset 是预设名。
type SymbolPreset string

// Presets 是全部字形预设。
var Presets = map[string]SymbolSet{
	"unicode": unicodeSymbols,
	"ascii":   asciiSymbols,
	"nerd":    nerdSymbols,
}

// SymbolsFor 按预设名返回字形，未知名称回退 unicode。
func SymbolsFor(preset string) SymbolSet {
	key := strings.ToLower(strings.TrimSpace(preset))
	if found, ok := Presets[key]; ok {
		return found
	}
	return unicodeSymbols
}

// CurrentSymbols 按 TNT_SYMBOLS 环境变量返回字形。
// TS 名为 symbols()；Go 侧因 latex_symbols.go 已占用 Symbols 变量而改名。
func CurrentSymbols() SymbolSet {
	return SymbolsFor(os.Getenv("TNT_SYMBOLS"))
}

// ClaudeGlyphSet 是 Claude Code 风格的独立字形 token：实心点标记单次工具调用，
// 引导符把结果挂在其下，标题字形只出现在终端标题里。
type ClaudeGlyphSet struct {
	// FilledDot 是工具调用/助手点：macOS 为 U+23FA，其他平台为 U+25CF。
	FilledDot string
	// ResultGutter 把工具结果放在调用下方。
	ResultGutter string
	// PromptPointer 是输入框前的指针。
	PromptPointer string
	// TitlePrefix 是终端标题的静态前缀。
	TitlePrefix string
	// TitleFrames 是回合运行时终端标题交替的两帧。
	TitleFrames [2]string
}

func normalizedPlatform(platform string) string {
	if platform == "" {
		platform = runtime.GOOS
	}
	if platform == "windows" {
		return "win32"
	}
	return platform
}

// ClaudeFilledDot 按平台返回实心点。
func ClaudeFilledDot(platform string) string {
	if normalizedPlatform(platform) == "darwin" {
		return "\u23FA"
	}
	return "\u25CF"
}

// ClaudeGlyphs 解析平台对应的 Claude 字形集合。
func ClaudeGlyphs(platform string) ClaudeGlyphSet {
	if platform == "" {
		platform = runtime.GOOS
	}
	return ClaudeGlyphSet{
		FilledDot:     ClaudeFilledDot(platform),
		ResultGutter:  "\u23BF",
		PromptPointer: "\u276F",
		TitlePrefix:   "\u2733",
		TitleFrames:   [2]string{"\u2802", "\u2810"},
	}
}
