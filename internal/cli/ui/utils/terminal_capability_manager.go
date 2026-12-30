// 终端能力探测（移植自 gemini-cli 的 terminalCapabilityManager，按 TNT 用到的探测裁剪）：
// kitty 键盘协议、终端名称、modifyOtherKeys，以及歧义宽度探测（驱动抗残影的宽度修正）。
// 背景色查询不在此重复实现：主题探测（terminalAppearance 的 OSC 11）已经负责。
// 来源：extensions/cli/src/ui/utils/terminalCapabilityManager.ts
package utils

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/muesli/cancelreader"
	"golang.org/x/term"
)

const esc = "\x1b"

// terminalCleanupSequence 一次性同步重置 CLI 可能打开的全部终端模式，
// 避免异常退出把用户的 shell 留在坏状态。自动换行（DECAWM，?7h）放最后恢复：
// 它在备用缓冲区与歧义宽度为两格的终端上会被关闭。
const terminalCleanupSequence = "\x1b[<u\x1b[>4;0m\x1b[?2004l\x1b[?1000l\x1b[?1002l\x1b[?1003l\x1b[?1006l\x1b[?7h"

// CleanupTerminalOnExit 在退出时把终端模式恢复原样。
func CleanupTerminalOnExit() {
	func() {
		defer func() {
			// 退出途中流可能已经关闭。
			_ = recover()
		}()
		if activeCapabilityTerminal.StdoutIsTTY() {
			_ = activeCapabilityTerminal.WriteRaw(terminalCleanupSequence)
		}
	}()
	DisableModifyOtherKeys()
	DisableBracketedPasteMode()
	DisableKittyKeyboardProtocol()
	EnableLineWrapping()
}

// 各种探测回复的匹配式。
var (
	// Kitty 键盘协议可用性：CSI > u 标志回复。
	kittyRegex = regexp.MustCompile(esc + `\[\?\d+u`)
	// `CSI > q`（XTVERSION）的终端名称回复：DCS 串 `ESC P > | name ESC \`
	//（VTE 回 `VTE(8400)`，iTerm2 回 `iTerm2 3.5.0`）。名字在 `>|` 与串终止符之间，
	// 所以 ESC ST 与 BEL 两种终止形式都接受。
	terminalNameRegex = regexp.MustCompile(esc + `P>\|([^\x1b\x07]*)(?:\x1b\\|\x07)`)
	// modifyOtherKeys 回复：CSI > 4 ; level m
	modifyOtherKeysRegex = regexp.MustCompile(esc + `\[>4;(\d+)m`)
	// 光标位置报告：CSI row ; column R。全局匹配以便检查缓冲区里的每个报告。
	cursorPositionRegex = regexp.MustCompile(esc + `\[(\d+);(\d+)R`)
	// 主设备属性回复作为哨兵：它最后发出，收到它说明终端处理完了所有查询。
	// 参数列表必须接受任意多个 `;` 分隔字段：真实终端会回多个属性
	//（VTE 回 `CSI ? 61 ; 1 ; 21 ; 22 ; 28 c`），只匹配两字段的正则会让探测白等整个超时。
	deviceAttributesRegex = regexp.MustCompile(esc + `\[\?[\d;]*c`)
)

const (
	kittyQuery            = esc + "[?u"
	terminalNameQuery     = esc + "[>q"
	modifyOtherKeysQuery  = esc + "[>4;?m"
	deviceAttributesQuery = esc + "[c"
	hiddenMode            = esc + "[8m"
	clearLineAndReturn    = esc + "[2K\r"
	resetAttributes       = esc + "[0m"
	answerSettleMs        = 25
	probeTimeoutMs        = 300
	// 在隐藏模式下于第 1 列打印一个《东亚宽度：歧义》的制表符并要求报告光标列号（DSR 6），
	// 由此判断终端把歧义宽度字符渲染成一格还是两格；随后清行。
	ambiguousWidthProbe = "\r\u2500" + esc + "[6n"
)

// capabilityTerminal 抽象探测所需的终端读写；测试用假实现替换。
type capabilityTerminal interface {
	StdinIsTTY() bool
	StdoutIsTTY() bool
	WriteRaw(data string) error
	Listen(onData func(chunk string)) (stop func())
	SetRawMode(raw bool)
	IsRaw() bool
}

var activeCapabilityTerminal capabilityTerminal = &realCapabilityTerminal{}

// realCapabilityTerminal 是基于 os.Stdin/os.Stdout 的真实终端实现。
type realCapabilityTerminal struct {
	mu        sync.Mutex
	raw       bool
	savedTerm *term.State
}

func (t *realCapabilityTerminal) StdinIsTTY() bool  { return isTerminalWriter(os.Stdin) }
func (t *realCapabilityTerminal) StdoutIsTTY() bool { return isTerminalWriter(os.Stdout) }
func (t *realCapabilityTerminal) WriteRaw(data string) error {
	_, err := os.Stdout.WriteString(data)
	return err
}

// IsRaw 报告当前是否处于 raw 模式。
func (t *realCapabilityTerminal) IsRaw() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.raw
}

// SetRawMode 切换 raw 模式，并在关闭时恢复进入前的终端状态。
func (t *realCapabilityTerminal) SetRawMode(raw bool) {
	fd := int(os.Stdin.Fd())
	t.mu.Lock()
	defer t.mu.Unlock()
	if raw {
		if t.raw {
			return
		}
		if state, err := term.MakeRaw(fd); err == nil {
			t.savedTerm = state
			t.raw = true
		}
		return
	}
	if !t.raw {
		return
	}
	if t.savedTerm != nil {
		_ = term.Restore(fd, t.savedTerm)
		t.savedTerm = nil
	}
	t.raw = false
}

// Listen 开始读取 stdin 的分块输入；stop 取消读取且不消费后续按键。
func (t *realCapabilityTerminal) Listen(onData func(chunk string)) func() {
	reader, err := cancelreader.NewReader(os.Stdin)
	if err != nil {
		// shortcut: 拿不到可取消 reader 时放弃读取，探测走超时分支保持保守默认值。
		return func() {}
	}
	done := make(chan struct{})
	go func() {
		buf := make([]byte, 1024)
		for {
			n, err := reader.Read(buf)
			if n > 0 {
				select {
				case <-done:
					return
				default:
					onData(string(buf[:n]))
				}
			}
			if err != nil {
				return
			}
		}
	}()
	return func() {
		close(done)
		reader.Cancel()
		_ = reader.Close()
	}
}

// terminalCapabilityManager 是能力探测单例（对应 TS 的非导出类 TerminalCapabilityManager）。
type terminalCapabilityManager struct {
	mu                       sync.Mutex
	detectionComplete        bool
	kittySupported           bool
	kittyEnabled             bool
	modifyOtherKeysSupported bool
	terminalName             string
	ambiguousCharactersWide  bool
}

// TerminalCapabilityManager 是进程级单例（对应 TS 导出的 terminalCapabilityManager）。
var TerminalCapabilityManager = newTerminalCapabilityManager()

func newTerminalCapabilityManager() *terminalCapabilityManager {
	return &terminalCapabilityManager{}
}

// ResetTerminalCapabilityManagerForTesting 重建单例（对应 TS 的 resetInstanceForTesting）。
func ResetTerminalCapabilityManagerForTesting() {
	TerminalCapabilityManager = newTerminalCapabilityManager()
}

// DetectCapabilities 探测终端能力（kitty 协议、终端名称、modifyOtherKeys、歧义宽度渲染）。
// 应在应用启动时、Ink/Bubble Tea 接管 stdin 之前调用一次。
func (m *terminalCapabilityManager) DetectCapabilities() error {
	m.mu.Lock()
	if m.detectionComplete {
		m.mu.Unlock()
		return nil
	}
	m.mu.Unlock()

	termIO := activeCapabilityTerminal
	if !termIO.StdinIsTTY() || !termIO.StdoutIsTTY() {
		m.mu.Lock()
		m.detectionComplete = true
		m.mu.Unlock()
		return nil
	}

	originalRawMode := termIO.IsRaw()
	if !originalRawMode {
		termIO.SetRawMode(true)
	}

	done := make(chan struct{})
	timerDone := make(chan struct{})
	timerReset := make(chan time.Duration, 1)
	var finishOnce sync.Once
	var stopListen func()

	cleanup := func() {
		finishOnce.Do(func() {
			if stopListen != nil {
				stopListen()
			}
			if !originalRawMode {
				termIO.SetRawMode(false)
			}
			m.mu.Lock()
			m.detectionComplete = true
			m.mu.Unlock()
			close(timerDone)
			close(done)
		})
	}

	buffer := ""
	kittyKeyboardReceived := false
	terminalNameReceived := false
	deviceAttributesReceived := false
	modifyOtherKeysReceived := false
	cursorPositionReceived := false

	onData := func(chunk string) {
		buffer += chunk

		if !kittyKeyboardReceived && kittyRegex.MatchString(buffer) {
			kittyKeyboardReceived = true
			m.mu.Lock()
			m.kittySupported = true
			m.mu.Unlock()
		}

		if !modifyOtherKeysReceived {
			if match := modifyOtherKeysRegex.FindStringSubmatch(buffer); match != nil {
				modifyOtherKeysReceived = true
				level, _ := strconv.Atoi(match[1])
				m.mu.Lock()
				m.modifyOtherKeysSupported = level >= 2
				m.mu.Unlock()
				util.SessionLog.Debug(fmt.Sprintf("Detected modifyOtherKeys support: %t (level %d)", level >= 2, level))
			}
		}

		if !terminalNameReceived {
			if match := terminalNameRegex.FindStringSubmatch(buffer); match != nil {
				terminalNameReceived = true
				m.mu.Lock()
				m.terminalName = match[1]
				m.mu.Unlock()
				util.SessionLog.Debug(fmt.Sprintf("Detected terminal name: %s", match[1]))
			}
		}

		if !cursorPositionReceived {
			for _, match := range cursorPositionRegex.FindAllStringSubmatch(buffer, -1) {
				column, _ := strconv.Atoi(match[2])
				// 探测字符画在第 1 列：占一格时光标在第 2 列，占两格时在第 3 列。
				// 其他列号（例如 shell 遗留的报告）不是对本次探测的回答，继续找。
				if column != 2 && column != 3 {
					continue
				}
				cursorPositionReceived = true
				m.mu.Lock()
				m.ambiguousCharactersWide = column == 3
				m.mu.Unlock()
				width := "narrow"
				if column == 3 {
					width = "wide"
				}
				util.SessionLog.Debug(fmt.Sprintf("Detected ambiguous-width characters as %s (cursor column %d)", width, column))
				break
			}
		}

		if !deviceAttributesReceived {
			if deviceAttributesRegex.MatchString(buffer) {
				deviceAttributesReceived = true
				// 回答集已完整：给终端一点时间写完，再把 stdin 交给 Ink/Bubble Tea。
				select {
				case timerReset <- answerSettleMs:
				default:
				}
			}
		}
	}

	stopListen = termIO.Listen(onData)

	// 终端按毫秒级回包；本地终端与 SSH 往返在 300ms 内。什么都不回的终端
	// 不能拖住首帧，超时后保留保守默认值。
	go func() {
		timer := time.NewTimer(probeTimeoutMs * time.Millisecond)
		defer timer.Stop()
		for {
			select {
			case <-timer.C:
				cleanup()
				return
			case d := <-timerReset:
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				timer.Reset(time.Duration(d) * time.Millisecond)
			case <-timerDone:
				return
			}
		}
	}()

	if err := termIO.WriteRaw(
		// 用隐藏模式避免探测 modifyOtherKeys 时把回复字符画到终端上：
		// 隐藏输出、发出查询，随后立刻清行并重置属性。
		hiddenMode +
			kittyQuery +
			terminalNameQuery +
			modifyOtherKeysQuery +
			ambiguousWidthProbe +
			deviceAttributesQuery +
			clearLineAndReturn +
			resetAttributes,
	); err != nil {
		util.SessionLog.Warn(fmt.Sprintf("Failed to write terminal capability queries: %v", err))
		cleanup()
	}

	<-done
	return nil
}

// EnableSupportedModes 根据探测结果打开键盘协议与括号粘贴。
func (m *terminalCapabilityManager) EnableSupportedModes() {
	defer func() {
		if recovered := recover(); recovered != nil {
			util.SessionLog.Warn(fmt.Sprintf("Failed to enable keyboard protocols: %v", recovered))
		}
	}()
	m.mu.Lock()
	kittySupported := m.kittySupported
	modifyOtherKeysSupported := m.modifyOtherKeysSupported
	m.mu.Unlock()

	if kittySupported {
		util.SessionLog.Debug("Enabling Kitty keyboard protocol")
		EnableKittyKeyboardProtocol()
		m.mu.Lock()
		m.kittyEnabled = true
		m.mu.Unlock()
	} else if modifyOtherKeysSupported {
		util.SessionLog.Debug("Enabling modifyOtherKeys")
		EnableModifyOtherKeys()
	}
	// 括号粘贴总是打开：不支持的终端会忽略它。
	EnableBracketedPasteMode()
}

// GetTerminalName 返回探测到的终端名称；未探测到时为空串（TS 中为 undefined）。
func (m *terminalCapabilityManager) GetTerminalName() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.terminalName
}

// AreAmbiguousCharactersWide 报告终端是否把东亚歧义宽度字符（如制表符边框）
// 渲染成两格；终端没有回答探测时为 false。
func (m *terminalCapabilityManager) AreAmbiguousCharactersWide() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ambiguousCharactersWide
}

// IsKittyProtocolEnabled 报告是否已启用 kitty 键盘协议。
func (m *terminalCapabilityManager) IsKittyProtocolEnabled() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.kittyEnabled
}
