// 工具权限确认提示：同一紧凑形状（标题行 + 左侧引导内的正文 + 选项列表）。
//
// 来源：extensions/cli/src/ui/components/ToolPermissionSelector.tsx
package components

import (
	"os"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/cli/tools"
	"github.com/linanwanttodo/TNT/internal/cli/ui/utils"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coretools "github.com/linanwanttodo/TNT/internal/core/tools"
)

// COLLAPSED_DIFF_LINES 是展开前保留的变更预览行数。
const COLLAPSED_DIFF_LINES = 8

// hasShownDangerousCommandWarning 每个 CLI 进程只展示一次危险命令提示。
var hasShownDangerousCommandWarning bool

// PermissionOption 是一个权限选项。
type PermissionOption struct {
	ID           string
	Name         string
	Shortcut     string
	Approved     bool
	CreatePolicy bool
	ForSession   bool
	StopStream   bool
}

// PermissionOptions 返回权限选项列表（每次调用读取当前 locale）。
func PermissionOptions() []PermissionOption {
	return []PermissionOption{
		{ID: "approve", Name: i18n.T("permission.continue", nil), Shortcut: "(enter)", Approved: true},
		{ID: "approve_session", Name: i18n.T("permission.continueThisSession", nil), Shortcut: "(s)", Approved: true, ForSession: true},
		{ID: "approve_policy", Name: i18n.T("permission.continueDontAsk", nil), Shortcut: "(shift+tab)", Approved: true, CreatePolicy: true},
		{ID: "deny_stop", Name: i18n.T("permission.tellDifferently", nil), Shortcut: "(esc)", StopStream: true},
	}
}

// PermissionKey 是权限选择器关心的按键状态。
type PermissionKey struct {
	Input  string
	Return bool
	Tab    bool
	Shift  bool
	Escape bool
	Ctrl   bool
	Up     bool
	Down   bool
}

// PermissionResponse 是一次响应的载荷。
type PermissionResponse struct {
	RequestID    string
	Approved     bool
	CreatePolicy bool
	StopStream   bool
	ForSession   bool
}

// ToolPermissionSelector 是权限选择器的状态。
type ToolPermissionSelector struct {
	ToolName                string
	ToolArgs                map[string]any
	RequestID               string
	ToolCallPreview         []coretools.ToolCallPreview
	HasDynamicEvaluation    bool
	SelectedIndex           int
	DiffExpanded            bool
	ShowDynamicWarning      bool
	Options                 []PermissionOption
	hasInitialDangerousSeen bool
}

// NewToolPermissionSelector 初始化选择器并消费全局危险命令提示标记。
func NewToolPermissionSelector(
	toolName string,
	toolArgs map[string]any,
	requestID string,
	preview []coretools.ToolCallPreview,
	hasDynamicEvaluation bool,
) *ToolPermissionSelector {
	initial := hasShownDangerousCommandWarning
	hasShownDangerousCommandWarning = false
	return &ToolPermissionSelector{
		ToolName:                toolName,
		ToolArgs:                toolArgs,
		RequestID:               requestID,
		ToolCallPreview:         preview,
		HasDynamicEvaluation:    hasDynamicEvaluation,
		Options:                 PermissionOptions(),
		ShowDynamicWarning:      hasDynamicEvaluation && !initial,
		hasInitialDangerousSeen: initial,
	}
}

// ShellCommand 返回 shell 工具的完整命令（非 shell 工具返回空串）。
func (s *ToolPermissionSelector) ShellCommand() string {
	if !isShellTool(s.ToolName) {
		return ""
	}
	if command, ok := s.ToolArgs["command"].(string); ok {
		return command
	}
	return ""
}

// DiffContent 把所有 diff 预览拼成一段。
func (s *ToolPermissionSelector) DiffContent() string {
	parts := make([]string, 0, len(s.ToolCallPreview))
	for _, preview := range s.ToolCallPreview {
		if preview.Type == "diff" {
			parts = append(parts, preview.Content)
		}
	}
	return strings.Join(parts, "\n\n")
}

// IsDiffCard 判断当前正文是否是变更卡片。
func (s *ToolPermissionSelector) IsDiffCard() bool {
	return s.ShellCommand() == "" && s.DiffContent() != ""
}

// HandleKey 处理一次按键；有响应时返回响应。
func (s *ToolPermissionSelector) HandleKey(key PermissionKey) *PermissionResponse {
	choose := func(option PermissionOption) *PermissionResponse {
		return &PermissionResponse{
			RequestID:    s.RequestID,
			Approved:     option.Approved,
			CreatePolicy: option.CreatePolicy,
			StopStream:   option.StopStream,
			ForSession:   option.ForSession,
		}
	}
	respond := func(approved, createPolicy, stopStream, forSession bool) *PermissionResponse {
		return &PermissionResponse{
			RequestID:    s.RequestID,
			Approved:     approved,
			CreatePolicy: createPolicy,
			StopStream:   stopStream,
			ForSession:   forSession,
		}
	}

	if key.Return {
		return choose(s.Options[s.SelectedIndex])
	}
	if len(key.Input) == 1 && key.Input >= "1" && key.Input <= string(rune('0'+len(s.Options))) {
		index := int(key.Input[0] - '1')
		if index >= 0 && index < len(s.Options) {
			return choose(s.Options[index])
		}
		return nil
	}
	if key.Tab && !key.Shift {
		return respond(true, false, false, false)
	}
	if key.Tab && key.Shift {
		return respond(true, true, false, false)
	}
	if key.Escape || (key.Ctrl && key.Input == "c") {
		return respond(false, false, true, false)
	}
	if key.Up {
		if s.SelectedIndex > 0 {
			s.SelectedIndex--
		}
		return nil
	}
	if key.Down {
		if s.SelectedIndex < len(s.Options)-1 {
			s.SelectedIndex++
		}
		return nil
	}
	if s.IsDiffCard() && key.Input == "e" {
		s.DiffExpanded = !s.DiffExpanded
		return nil
	}
	switch key.Input {
	case "y", "Y":
		return respond(true, false, false, false)
	case "n", "N":
		return respond(false, false, true, false)
	case "s", "S":
		return respond(true, false, false, true)
	}
	return nil
}

// RenderToolPermissionSelector 返回权限提示的文本行。
func (s *ToolPermissionSelector) Render() []string {
	syms := compSymbols()
	lines := []string{
		syms.Bullet + " " + tools.ToolCallTitle(s.ToolName, s.ToolArgs),
	}

	shellCommand := s.ShellCommand()
	diffContent := s.DiffContent()
	if shellCommand != "" {
		lines = append(lines, shellCommand)
		lines = append(lines, i18n.T("permission.workingDirectory", nil)+": "+currentWorkingDir())
	} else if s.IsDiffCard() {
		textEntries := make([]coretools.ToolCallPreview, 0)
		for _, preview := range s.ToolCallPreview {
			if preview.Type != "diff" {
				textEntries = append(textEntries, preview)
			}
		}
		preview := RenderToolPreview(ToolPreviewProps{
			ToolCallPreview: textEntries,
			ToolName:        s.ToolName,
			ToolArgs:        s.ToolArgs,
		})
		if preview != "" {
			lines = append(lines, strings.Split(preview, "\n")...)
		}
		theme := DarkTheme
		lines = append(lines, RenderToolDiffView(ToolDiffViewProps{
			DiffContent:    diffContent,
			Expanded:       s.DiffExpanded,
			CollapsedLines: COLLAPSED_DIFF_LINES,
			CustomTheme:    &theme,
		})...)
		lines = append(lines, i18n.T("permission.diffToggle", nil))
	} else {
		preview := RenderToolPreview(ToolPreviewProps{
			ToolCallPreview: s.ToolCallPreview,
			ToolName:        s.ToolName,
			ToolArgs:        s.ToolArgs,
		})
		if preview != "" {
			lines = append(lines, strings.Split(preview, "\n")...)
		}
	}
	if s.ShowDynamicWarning {
		lines = append(lines, i18n.T("permission.note", nil))
	}

	lines = append(lines, i18n.T("permission.prompt", nil))
	for index, option := range s.Options {
		marker := "  "
		if index == s.SelectedIndex {
			marker = syms.Selected + " "
		}
		lines = append(lines, marker+strconv.Itoa(index+1)+". "+option.Name+"  "+option.Shortcut)
	}
	lines = append(lines, i18n.T("permission.hint", nil))
	return lines
}

func currentWorkingDir() string {
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	return utils.SanitizeTerminalText(dir)
}

func isShellTool(displayName string) bool {
	switch strings.ToLower(displayName) {
	case "bash", "shell", "terminal", "exec", "powershell":
		return true
	}
	return false
}
