// 会话标签页、Composer 多标签与内嵌终端面板的视图模型。
// 会话标签页只维护「有哪些标签、当前是哪一个」，切换回调由宿主的 OnSessionSelect 承接；
// Composer 标签把输入区、待发送队列与内嵌终端统一成可循环切换的面板。
package ui

import (
	"io"
	"regexp"
	"strings"
	"sync"

	"github.com/linanwanttodo/TNT/internal/server/termpty"
)

// SessionTab 是一个会话标签，ID 为空表示尚未绑定会话的新建标签。
type SessionTab struct {
	ID    string
	Title string
}

// SessionTabsModel 保存会话标签页列表与当前激活下标。
type SessionTabsModel struct {
	Tabs   []SessionTab
	Active int
}

// NewSessionTabs 以当前会话初始化标签页；标题为空时用 current 占位。
func NewSessionTabs(id, title string) SessionTabsModel {
	if strings.TrimSpace(title) == "" {
		title = "current"
	}
	return SessionTabsModel{Tabs: []SessionTab{{ID: id, Title: title}}, Active: 0}
}

// Current 返回当前激活的标签。
func (m *SessionTabsModel) Current() (SessionTab, bool) {
	if m.Active < 0 || m.Active >= len(m.Tabs) {
		return SessionTab{}, false
	}
	return m.Tabs[m.Active], true
}

// Select 激活指定下标的标签；越界时返回 false。
func (m *SessionTabsModel) Select(index int) (SessionTab, bool) {
	if index < 0 || index >= len(m.Tabs) {
		return SessionTab{}, false
	}
	m.Active = index
	return m.Tabs[index], true
}

// Next 循环切到下一个标签，返回新的当前标签。
func (m *SessionTabsModel) Next() (SessionTab, bool) {
	if len(m.Tabs) == 0 {
		return SessionTab{}, false
	}
	m.Active = (m.Active + 1) % len(m.Tabs)
	return m.Tabs[m.Active], true
}

// Add 追加一个标签并激活它，返回新下标。
func (m *SessionTabsModel) Add(tab SessionTab) int {
	if strings.TrimSpace(tab.Title) == "" {
		tab.Title = "new"
	}
	m.Tabs = append(m.Tabs, tab)
	m.Active = len(m.Tabs) - 1
	return m.Active
}

// Close 关闭指定标签；最后一个标签不允许关闭。
func (m *SessionTabsModel) Close(index int) bool {
	if len(m.Tabs) <= 1 || index < 0 || index >= len(m.Tabs) {
		return false
	}
	m.Tabs = append(m.Tabs[:index], m.Tabs[index+1:]...)
	if m.Active >= len(m.Tabs) {
		m.Active = len(m.Tabs) - 1
	} else if index < m.Active {
		m.Active--
	}
	return true
}

// Visible 报告是否需要显示标签栏（多于一个标签）。
func (m *SessionTabsModel) Visible() bool { return len(m.Tabs) > 1 }

// Render 渲染标签栏：激活标签用方括号标出，末尾的 + 表示新建入口。
func (m *SessionTabsModel) Render() string {
	parts := make([]string, 0, len(m.Tabs)+1)
	for index, tab := range m.Tabs {
		label := itoa(index+1) + " " + tab.Title
		if index == m.Active {
			label = "[" + label + "]"
		}
		parts = append(parts, label)
	}
	parts = append(parts, "+")
	return strings.Join(parts, "  ")
}

// composerPanel 是 Composer 区的面板标签。
type composerPanel int

const (
	composerPanelInput composerPanel = iota
	composerPanelQueue
	composerPanelTerminal
)

// composerPanelCount 是面板总数，循环切换时取模使用。
const composerPanelCount = 3

func (p composerPanel) String() string {
	switch p {
	case composerPanelQueue:
		return "Queue"
	case composerPanelTerminal:
		return "Terminal"
	default:
		return "Input"
	}
}

// next 循环切到下一个面板。
func (p composerPanel) next() composerPanel { return (p + 1) % composerPanelCount }

// composerTabBar 渲染 Composer 标签栏，激活项用方括号标出。
func (c *TUIChat) composerTabBar() string {
	panels := []composerPanel{composerPanelInput, composerPanelQueue, composerPanelTerminal}
	parts := make([]string, 0, len(panels))
	for _, panel := range panels {
		label := panel.String()
		if panel == composerPanelQueue {
			label += "(" + itoa(len(c.QueuedMessages)) + ")"
		}
		if panel == c.ComposerPanel {
			label = "[" + label + "]"
		}
		parts = append(parts, label)
	}
	return strings.Join(parts, "  ")
}

// TerminalIO 是内嵌终端依赖的最小进程接口，测试可注入假实现。
type TerminalIO interface {
	Read([]byte) (int, error)
	Write([]byte) (int, error)
	Resize(cols, rows uint16) error
	Close() error
}

// TerminalPanel 管理内嵌终端进程与输出缓冲。
type TerminalPanel struct {
	Start func(cwd string, cols, rows uint16) (TerminalIO, error)
	Cwd   string

	mu      sync.Mutex
	conn    TerminalIO
	buf     []byte
	errText string
	running bool
}

// maxTerminalBuffer 是输出缓冲上限；超出后丢弃旧内容。
const maxTerminalBuffer = 64 * 1024

func (p *TerminalPanel) open(cols, rows uint16) {
	p.mu.Lock()
	if p.running || p.conn != nil {
		p.mu.Unlock()
		return
	}
	starter := p.Start
	if starter == nil {
		starter = func(cwd string, cols, rows uint16) (TerminalIO, error) {
			return termpty.Start(cwd, cols, rows)
		}
	}
	conn, err := starter(p.Cwd, cols, rows)
	if err != nil {
		p.errText = err.Error()
		p.mu.Unlock()
		return
	}
	p.conn = conn
	p.running = true
	p.mu.Unlock()
	go p.readLoop(conn)
}

func (p *TerminalPanel) readLoop(conn TerminalIO) {
	chunk := make([]byte, 4096)
	for {
		n, err := conn.Read(chunk)
		if n > 0 {
			p.mu.Lock()
			p.buf = append(p.buf, chunk[:n]...)
			if len(p.buf) > maxTerminalBuffer {
				p.buf = append([]byte(nil), p.buf[len(p.buf)-maxTerminalBuffer:]...)
			}
			p.mu.Unlock()
		}
		if err != nil {
			p.mu.Lock()
			p.running = false
			if err != io.EOF && p.errText == "" {
				p.errText = err.Error()
			}
			p.mu.Unlock()
			return
		}
	}
}

// Write 把终端按键写入 shell；没有运行时忽略。
func (p *TerminalPanel) Write(text string) {
	if text == "" {
		return
	}
	p.mu.Lock()
	conn := p.conn
	p.mu.Unlock()
	if conn != nil {
		_, _ = conn.Write([]byte(text))
	}
}

// Close 结束内嵌终端进程并清空连接状态。
func (p *TerminalPanel) Close() {
	p.mu.Lock()
	conn := p.conn
	p.conn = nil
	p.running = false
	p.mu.Unlock()
	if conn != nil {
		_ = conn.Close()
	}
}

// Running 报告终端进程是否仍在运行。
func (p *TerminalPanel) Running() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.running
}

// Lines 返回最近 height 行终端输出，控制序列与回车覆盖已归一化。
func (p *TerminalPanel) Lines(height int) []string {
	p.mu.Lock()
	raw := string(p.buf)
	errText := p.errText
	p.mu.Unlock()
	if height <= 0 {
		height = 1
	}
	cleaned := strings.TrimRight(strings.ReplaceAll(stripTerminalANSI(raw), "\r\n", "\n"), "\n")
	lines := []string{}
	if cleaned != "" {
		for _, line := range strings.Split(cleaned, "\n") {
			if index := strings.LastIndex(line, "\r"); index >= 0 {
				line = line[index+1:]
			}
			lines = append(lines, line)
		}
	}
	if errText != "" {
		lines = append(lines, errText)
	}
	if len(lines) == 0 {
		lines = []string{"(no output)"}
	}
	if len(lines) > height {
		lines = lines[len(lines)-height:]
	}
	return lines
}

var terminalANSI = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

// stripTerminalANSI 去掉转义序列与除换行/制表符外的控制字符。
func stripTerminalANSI(text string) string {
	text = terminalANSI.ReplaceAllString(text, "")
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return r
		}
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, text)
}
