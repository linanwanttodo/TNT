// 文件搜索下拉框的内容区：展示 `@` 文件名匹配（最多 10 条）与键盘提示，
// 处理索引错误/目录过大提示，并支持 Ctrl+R 手动刷新索引。
//
// 来源：extensions/cli/src/ui/FileSearchUI.tsx
package ui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

// FileSearchUIOptions 是文件搜索面板的参数与回调。
type FileSearchUIOptions struct {
	Filter         string
	SelectedIndex  int
	OnSelect       func(filePath string)
	OnFilesUpdated func(files []coreservices.FileItem)
	FileIndex      *coreservices.FileIndexService
}

// FileSearchUIModel 是文件搜索面板的 Bubble Tea 模型。
type FileSearchUIModel struct {
	opts         FileSearchUIOptions
	files        []coreservices.FileItem
	serviceState coreservices.FileIndexServiceState
}

// NewFileSearchUIModel 创建模型并执行一次过滤（TS 的 useEffect）。
func NewFileSearchUIModel(opts FileSearchUIOptions) *FileSearchUIModel {
	model := &FileSearchUIModel{opts: opts}
	service := model.fileIndexService()
	if service == nil {
		return model
	}
	model.serviceState = service.GetState()
	filtered := safeFilterFiles(service, opts.Filter, 10)
	model.files = filtered
	if opts.OnFilesUpdated != nil {
		opts.OnFilesUpdated(filtered)
	}
	return model
}

func safeFilterFiles(service *coreservices.FileIndexService, filter string, limit int) (files []coreservices.FileItem) {
	defer func() {
		if recover() != nil {
			files = []coreservices.FileItem{}
		}
	}()
	return service.FilterFiles(filter, limit)
}

func (m *FileSearchUIModel) fileIndexService() *coreservices.FileIndexService {
	return m.opts.FileIndex
}

func (m *FileSearchUIModel) Init() tea.Cmd { return nil }

// Update 处理 Ctrl+R 刷新索引。
func (m *FileSearchUIModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := uiKeyFromMessage(msg)
	if !ok {
		return m, nil
	}
	if key.ctrl && key.input == "r" {
		if service := m.fileIndexService(); service != nil {
			service.RefreshIndex(true)
			m.serviceState = service.GetState()
		}
	}
	return m, nil
}

func uiHighlightedName(displayName string, positions []int) string {
	if len(positions) == 0 {
		return displayName
	}
	set := make(map[int]struct{}, len(positions))
	for _, pos := range positions {
		set[pos] = struct{}{}
	}
	runes := []rune(displayName)
	var out strings.Builder
	for index, r := range runes {
		if _, ok := set[index]; ok {
			out.WriteString(uiStyle(string(r), "white", "", false, false, false, false, false))
		} else {
			out.WriteRune(r)
		}
	}
	return out.String()
}

// View 渲染错误、空状态或文件列表。
func (m *FileSearchUIModel) View() tea.View { return tea.NewView(m.render()) }

func (m *FileSearchUIModel) render() string {
	if m.serviceState.Error != nil {
		if *m.serviceState.Error == "directory-too-large" {
			return uiStyle(i18n.T("files.refreshHint", nil), "gray", "", false, false, false, false, true)
		}
		return uiStyle(i18n.T("files.errorIndexing", map[string]any{"error": *m.serviceState.Error}), "red", "", false, false, false, false, false)
	}
	if len(m.files) == 0 && !m.serviceState.IsIndexing {
		if len(m.serviceState.Files) > 0 && len(m.opts.Filter) > 0 {
			return uiStyle(i18n.T("files.noMatches", nil), "gray", "", false, false, false, false, true)
		}
		return uiStyle(i18n.T("files.keyboardShortcuts", nil), "gray", "", false, false, false, false, true)
	}
	lines := make([]string, 0, len(m.files)+2)
	for index, file := range m.files {
		isSelected := index == m.opts.SelectedIndex
		name := uiStyle("@", tuiBaseTheme().Accent, "", false, false, false, false, !isSelected) +
			uiHighlightedName(file.DisplayName, file.Positions)
		line := "  " + name
		if isSelected {
			line = uiStyle(line, "white", "", true, false, false, false, false)
		} else {
			line = uiStyle(line, "white", "", false, false, false, false, false)
		}
		lines = append(lines, line)
	}
	lines = append(lines, "", uiStyle(i18n.T("files.keyboardShortcuts", nil), "gray", "", false, false, false, false, true))
	return strings.Join(lines, "\n")
}
