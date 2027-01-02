// 加载动画：单字符 braille 点阵逐帧轮播；支持 TNT_REDUCED_MOTION 环境变量冻结首帧。
//
// 来源：extensions/cli/src/ui/LoadingAnimation.tsx
package ui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// SpinnerFrames 是默认 unicode 预设下的 braille 点阵帧。
var SpinnerFrames = []string{
	"\u280B", "\u2819", "\u2839", "\u2838", "\u283C",
	"\u2834", "\u2826", "\u2827", "\u2807", "\u280F",
}

// SpinnerIntervalMS 是每帧停留时长（毫秒）。
const SpinnerIntervalMS = 120

func spinnerFramesForPreset(preset string) []string {
	switch strings.ToLower(strings.TrimSpace(preset)) {
	case "ascii":
		return []string{"|", "/", "-", "\\"}
	case "nerd":
		return SpinnerFrames
	default:
		return SpinnerFrames
	}
}

func currentSpinnerFrames() []string {
	return spinnerFramesForPreset(uiEnv("TNT_SYMBOLS"))
}

// PrefersReducedMotion 解析环境变量 TNT_REDUCED_MOTION；env 为 nil 时读进程环境。
func PrefersReducedMotion(env map[string]string) bool {
	var value string
	if env == nil {
		value = uiEnv("TNT_REDUCED_MOTION")
	} else {
		value = env["TNT_REDUCED_MOTION"]
	}
	value = strings.ToLower(value)
	return value == "1" || value == "true" || value == "yes"
}

// LoadingAnimationOptions 是加载动画的初始化参数；零值对应默认可见、绿色、按环境决定动效。
type LoadingAnimationOptions struct {
	// Visible 为 nil 时按 TS 默认 true 处理。
	Visible *bool
	Color   string
	// ReducedMotion 覆盖环境探测（nil 表示按环境变量判断）。
	ReducedMotion *bool
}

type loadingAnimationTickMsg struct{}

// LoadingAnimationModel 是加载动画的 Bubble Tea 模型，每帧输出一个字符。
type LoadingAnimationModel struct {
	color         string
	frames        []string
	index         int
	visible       bool
	reducedMotion bool
}

// NewLoadingAnimationModel 创建默认可见、绿色、按环境决定是否动效的模型。
func NewLoadingAnimationModel(opts LoadingAnimationOptions) *LoadingAnimationModel {
	visible := true
	if opts.Visible != nil {
		visible = *opts.Visible
	}
	color := opts.Color
	if color == "" {
		color = tuiBaseTheme().Accent
	}
	reduced := PrefersReducedMotion(nil)
	if opts.ReducedMotion != nil {
		reduced = *opts.ReducedMotion
	}
	return &LoadingAnimationModel{
		visible:       visible,
		color:         color,
		reducedMotion: reduced,
		frames:        currentSpinnerFrames(),
	}
}

// Init 在可见且未启用减少动态效果时启动 120ms 定时器。
func (m *LoadingAnimationModel) Init() tea.Cmd {
	if !m.visible || m.reducedMotion {
		return nil
	}
	return tea.Tick(SpinnerIntervalMS*time.Millisecond, func(time.Time) tea.Msg {
		return loadingAnimationTickMsg{}
	})
}

// Update 处理定时器帧切换。
func (m *LoadingAnimationModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(loadingAnimationTickMsg); !ok {
		return m, nil
	}
	if !m.visible || m.reducedMotion {
		return m, nil
	}
	if len(m.frames) == 0 {
		return m, nil
	}
	m.index = (m.index + 1) % len(m.frames)
	return m, tea.Tick(SpinnerIntervalMS*time.Millisecond, func(time.Time) tea.Msg {
		return loadingAnimationTickMsg{}
	})
}

// View 返回当前帧（隐藏时为空串）。
func (m *LoadingAnimationModel) View() tea.View { return tea.NewView(m.render()) }

func (m *LoadingAnimationModel) render() string {
	if !m.visible || len(m.frames) == 0 {
		return ""
	}
	return m.frames[m.index%len(m.frames)]
}
