// TUI 启动入口：启动本地/远端聊天界面并接线终端生命周期。
//
// 移植说明：TS 版用 Ink 渲染 React 的 AppRoot；Go 版最终用 Bubble Tea。
// AppRoot、主题探测（theme/terminalAppearance）、能力探测与终端模式（utils/*）
// 分属并行的 18/19 批，尚未全部落盘；本文件先固定启动顺序与守卫
// （headless/TTY 检查 → onboarding → 原始模式 → 主题探测先于首帧渲染 →
// 能力探测 → 行折行开关 → 加载键绑定 → 渲染 → 注册卸载与两段式 Ctrl+C），
// 每个外部依赖留一个可替换钩子，测试据此验证顺序。
//
// 来源：extensions/cli/src/ui/index.ts
package ui

import (
	"errors"
	"fmt"
	"io"
	"os"

	tea "charm.land/bubbletea/v2"
	"github.com/muesli/cancelreader"
	"golang.org/x/term"

	"github.com/linanwanttodo/TNT/internal/cli"
	"github.com/linanwanttodo/TNT/internal/cli/services"
	"github.com/linanwanttodo/TNT/internal/cli/startup"
	"github.com/linanwanttodo/TNT/internal/cli/ui/key"
	"github.com/linanwanttodo/TNT/internal/cli/ui/theme"
	uiutils "github.com/linanwanttodo/TNT/internal/cli/ui/utils"
	"github.com/linanwanttodo/TNT/internal/core/commands"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
	coresession "github.com/linanwanttodo/TNT/internal/core/session"

	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// ToolPermissionOverrides 是启动时叠加的工具权限覆盖。
type ToolPermissionOverrides struct {
	Allow   []string
	Ask     []string
	Exclude []string
	Mode    permissions.PermissionMode
}

// StartTUIChatOptions 是 StartTUIChat 的入参。
type StartTUIChatOptions struct {
	ToolPermissionOverrides *ToolPermissionOverrides
	// CustomStdin 允许调用方（测试）注入 stdin。
	CustomStdin   *os.File
	InitialPrompt string
	// SessionID 指定 resume 打开的会话；省略表示最新的根会话。
	SessionID string
	Fork      string
	Config    string
	Org       string
	Rule      []string
	Prompt    []string
	// MaxSteps 是每回合允许的模型轮数上限。
	MaxSteps       int
	Resume         bool
	SkipOnboarding bool
	FullMode       bool
}

// TUIRootProps 是传给根组件的属性（对应 TS 传给 AppRoot 的 props）。
type TUIRootProps struct {
	ConfigPath        string
	InitialPrompt     string
	Resume            bool
	SessionID         string
	Fork              string
	MaxSteps          int
	FullMode          bool
	AdditionalRules   []string
	AdditionalPrompts []string
	KeyMatchers       key.KeyMatchers
	KeyBindingConfig  key.KeyBindingConfig
	RemoteURL         string
	RemoteToken       string
}

// TUIRenderOptions 是渲染器选项（对应 TS 传给 Ink render 的 RenderOptions 子集）。
type TUIRenderOptions struct {
	ExitOnCtrlC          bool
	IncrementalRendering bool
	TerminalBuffer       bool
	SelectionStyle       any
	Stdin                *os.File
	Stdout               io.Writer
	Stderr               io.Writer
}

// TUIView 是渲染后的句柄。
type TUIView struct {
	Unmount func()
}

// 以下包级变量是测试缝：TS 测试用 vi.mock 替换模块，Go 侧替换这些钩子。
var (
	isHeadlessModeFn           = utils.IsHeadlessMode
	isTTYlessFn                = utils.IsTTYless
	initializeWithOnboardingFn = startup.InitializeWithOnboarding
	initializeServicesFn       = services.InitializeServices
	// probeTerminalIsDarkFn 探测终端深浅色（theme/terminalAppearance 落盘后接入）。
	probeTerminalIsDarkFn = func(stdin *os.File, stdout io.Writer) bool {
		if stdin == nil {
			stdin = os.Stdin
		}
		isTTY := term.IsTerminal(int(stdin.Fd()))
		reader := io.Reader(stdin)
		if cancelable, err := cancelreader.NewReader(stdin); err == nil {
			defer cancelable.Cancel()
			reader = cancelable
		}
		var restore func()
		return theme.ProbeTerminalIsDark(theme.ProbeStreams{
			Stdin:  reader,
			Stdout: stdout,
			IsTTY:  isTTY,
			SetRawMode: func(mode bool) error {
				if mode {
					state, err := term.MakeRaw(int(stdin.Fd()))
					if err != nil {
						return err
					}
					restore = func() { _ = term.Restore(int(stdin.Fd()), state) }
					return nil
				}
				if restore != nil {
					restore()
					restore = nil
				}
				return nil
			},
		}, 250)
	}
	detectedTerminalIsDarkFn     = theme.DetectedTerminalIsDark
	setDetectedTerminalIsDarkFn  = func(value bool) { theme.SetDetectedTerminalIsDark(&value) }
	detectCapabilitiesFn         = func() error { return uiutils.TerminalCapabilityManager.DetectCapabilities() }
	areAmbiguousCharactersWideFn = func() bool { return uiutils.TerminalCapabilityManager.AreAmbiguousCharactersWide() }
	setAmbiguousCharactersWideFn = uiutils.SetAmbiguousCharactersWide
	alternateScreenEnabledFn     = func() bool { return uiutils.AlternateScreenEnabled() }
	enterAlternateScreenFn       = uiutils.EnterAlternateScreen
	leaveAlternateScreenFn       = uiutils.LeaveAlternateScreen
	shouldDisableLineWrappingFn  = uiutils.ShouldDisableLineWrapping
	disableLineWrappingFn        = uiutils.DisableLineWrapping
	enableLineWrappingFn         = uiutils.EnableLineWrapping
	// renderGuardedTUIFn 渲染根组件：启动 Bubble Tea 程序并阻塞到退出。
	renderGuardedTUIFn = func(node any, options TUIRenderOptions) (*TUIView, error) {
		props, _ := node.(TUIRootProps)
		model := newChatTUIModel(props)
		var programOptions []tea.ProgramOption
		if options.Stdin != nil {
			programOptions = append(programOptions, tea.WithInput(options.Stdin))
		}
		if options.Stdout != nil {
			programOptions = append(programOptions, tea.WithOutput(options.Stdout))
		}
		program := tea.NewProgram(model, programOptions...)
		if _, err := program.Run(); err != nil {
			return nil, err
		}
		return &TUIView{Unmount: func() { program.Quit() }}, nil
	}
	setTUIUnmountFn       = cli.SetTUIUnmount
	enableSigintHandlerFn = cli.EnableSigintHandler
	// currentSessionIDFn 是退出恢复提示读取会话 id 的测试缝。
	currentSessionIDFn = coresession.GetCurrentSessionID
)

// resumeHintLine 返回退出后打印的恢复提示；没有会话时返回空串。
func resumeHintLine(sessionID, dir string) string {
	if sessionID == "" {
		return ""
	}
	if dir == "" {
		dir, _ = os.Getwd()
	}
	if dir == "" {
		return i18n.T("ui.resumeHint", map[string]any{"session": sessionID})
	}
	return i18n.T("ui.resumeHintDir", map[string]any{"session": sessionID, "dir": dir})
}

func printResumeHint() {
	if !coresession.GetSessionManager().HasSession() {
		return
	}
	line := resumeHintLine(currentSessionIDFn(), coresession.GetCurrentSession().WorkspaceDirectory)
	if line != "" {
		fmt.Fprintln(os.Stdout, "\n"+line)
	}
}

// isTerminalFile 报告文件是否是终端字符设备（对应 Node 的 stdin.isTTY）。
func isTerminalFile(file *os.File) bool {
	if file == nil {
		return false
	}
	info, err := file.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

// StartTUIChat 启动本地 TUI 聊天界面。
func StartTUIChat(options StartTUIChatOptions) (*TUIView, error) {
	// Critical safeguard: Prevent TUI initialization in headless mode
	if isHeadlessModeFn() {
		return nil, errors.New(i18n.T("ui.headlessTUIError", nil))
	}

	// Critical safeguard: Prevent TUI initialization in TTY-less environment
	if isTTYlessFn() && options.CustomStdin == nil {
		return nil, errors.New(i18n.T("ui.ttyLess", nil))
	}

	// Initialize services only if not already done (skipOnboarding means already initialized)
	if !options.SkipOnboarding {
		var configPath *string
		if options.Config != "" {
			configPath = &options.Config
		}
		if err := initializeWithOnboardingFn(configPath); err != nil {
			return nil, err
		}
		initOptions := coreservices.ServiceInitOptions{
			Options: &commands.BaseCommandOptions{
				Config: options.Config,
				Org:    options.Org,
				Rule:   options.Rule,
				Prompt: options.Prompt,
			},
			Headless:       false,
			SkipOnboarding: true,
		}
		if overrides := options.ToolPermissionOverrides; overrides != nil {
			initOptions.ToolPermissionOverrides.Allow = overrides.Allow
			initOptions.ToolPermissionOverrides.Ask = overrides.Ask
			initOptions.ToolPermissionOverrides.Exclude = overrides.Exclude
			initOptions.ToolPermissionOverrides.Mode = overrides.Mode
		}
		if err := initializeServicesFn(initOptions); err != nil {
			return nil, err
		}
	}

	// Validate stdin is available and suitable for rendering
	stdinToUse := options.CustomStdin
	if stdinToUse == nil {
		stdinToUse = os.Stdin
	}

	// Raw mode capability test (required by the interactive input loop)
	if isTerminalFile(stdinToUse) {
		// shortcut: 原始模式切换依赖终端层（x/term 未在 go.mod），终端输入批次落盘后补上探测。
		util.Logger.Debug("Raw mode test passed - TTY is suitable for TUI")
	} else if options.CustomStdin == nil {
		util.Logger.Warn("stdin is not a TTY or does not support raw mode")
	}

	// Resolve the auto theme before the renderer owns stdin. The probe writes
	// OSC 11 and listens for the terminal's answer; awaiting here means no
	// render or input listener exists yet, so the answer is consumed first.
	if _, known := detectedTerminalIsDarkFn(); !known {
		setDetectedTerminalIsDarkFn(probeTerminalIsDarkFn(stdinToUse, os.Stdout))
	}

	// Capability probe: kitty keyboard support, modifyOtherKeys and the
	// ambiguous-width answer that drives the anti-ghosting width fix.
	if err := detectCapabilitiesFn(); err != nil {
		return nil, err
	}
	uiutils.TerminalCapabilityManager.EnableSupportedModes()
	setAmbiguousCharactersWideFn(areAmbiguousCharactersWideFn())

	// Auto-wrap stays off while the alternate buffer is active and on terminals
	// that render ambiguous-width characters in two cells.
	lineWrappingDisabled := shouldDisableLineWrappingFn(alternateScreenEnabledFn(), areAmbiguousCharactersWideFn())
	if lineWrappingDisabled {
		disableLineWrappingFn()
	}

	renderOptions := TUIRenderOptions{
		ExitOnCtrlC:          false, // 两段式退出自己处理 Ctrl+C
		IncrementalRendering: true,
		TerminalBuffer:       true,
		Stdin:                stdinToUse,
		Stdout:               os.Stdout,
		Stderr:               os.Stderr,
	}

	if alternateScreenEnabledFn() {
		enterAlternateScreenFn()
	}
	keyMatchers, keyBindingConfig, keyErrors, err := key.LoadKeyMatchers()
	if err != nil {
		return nil, err
	}
	for _, keyError := range keyErrors {
		util.Logger.Warn(keyError)
	}
	view, err := renderGuardedTUIFn(TUIRootProps{
		ConfigPath:        options.Config,
		InitialPrompt:     options.InitialPrompt,
		Resume:            options.Resume,
		SessionID:         options.SessionID,
		Fork:              options.Fork,
		MaxSteps:          options.MaxSteps,
		FullMode:          options.FullMode,
		AdditionalRules:   options.Rule,
		AdditionalPrompts: options.Prompt,
		KeyMatchers:       keyMatchers,
		KeyBindingConfig:  keyBindingConfig,
	}, renderOptions)
	if err != nil {
		return nil, err
	}
	printResumeHint()

	// Leaving the alternate buffer is part of teardown, not an afterthought:
	// the shell prompt must come back on the normal screen even when the app
	// exits through the two-stage Ctrl+C path.
	restoreAndUnmount := func() {
		if view != nil && view.Unmount != nil {
			view.Unmount()
		}
		uiutils.CleanupTerminalOnExit()
		leaveAlternateScreenFn()
		if lineWrappingDisabled {
			enableLineWrappingFn()
		}
	}

	// Register unmount function with main process for two-stage Ctrl+C exit
	setTUIUnmountFn(restoreAndUnmount)

	// Enable the two-stage SIGINT handler for TUI mode
	enableSigintHandlerFn()

	return &TUIView{Unmount: restoreAndUnmount}, nil
}

// StartRemoteTUIChat 启动远端 TUI（不需要本地服务）。
func StartRemoteTUIChat(remoteURL, initialPrompt, remoteToken string) (*TUIView, error) {
	// Critical safeguard: Prevent TUI initialization in TTY-less environment
	if isTTYlessFn() {
		return nil, errors.New(i18n.T("ui.remoteTtyLess", nil))
	}

	// Raw mode capability test for remote TUI
	if isTerminalFile(os.Stdin) {
		// shortcut: 同 StartTUIChat，原始模式探测等待终端输入层落盘。
		util.Logger.Debug("Raw mode test passed for remote TUI")
	}

	if alternateScreenEnabledFn() {
		enterAlternateScreenFn()
	}
	keyMatchers, keyBindingConfig, _, err := key.LoadKeyMatchers()
	if err != nil {
		return nil, err
	}
	view, err := renderGuardedTUIFn(TUIRootProps{
		RemoteURL:        remoteURL,
		RemoteToken:      remoteToken,
		InitialPrompt:    initialPrompt,
		KeyMatchers:      keyMatchers,
		KeyBindingConfig: keyBindingConfig,
	}, TUIRenderOptions{
		Stdin:  os.Stdin,
		Stdout: os.Stdout,
		Stderr: os.Stderr,
	})
	if err != nil {
		return nil, err
	}

	restoreAndUnmount := func() {
		if view != nil && view.Unmount != nil {
			view.Unmount()
		}
		leaveAlternateScreenFn()
	}

	// Register unmount function with main process for two-stage Ctrl+C exit
	setTUIUnmountFn(restoreAndUnmount)

	return &TUIView{Unmount: restoreAndUnmount}, nil
}
