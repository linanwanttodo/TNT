// 斜杠命令面板：按输入过滤、前缀优先排序、窗口化显示与位置计数。
// TS 版是 Ink/React 组件；Go 版渲染成纯文本行，命令描述在渲染时按当前 locale 翻译。
//
// 来源：extensions/cli/src/ui/SlashCommandUI.tsx
package ui

import (
	"sort"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/commands/registry"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

const slashMaxDescriptionLength = 80
const slashMaxVisibleCommands = 5

// SlashCommandUIItem 是面板需要的一条命令（对应 TS 从 commands/index 取的 SlashCommand）。
type SlashCommandUIItem struct {
	Name           string
	Description    string
	DescriptionKey string
	Category       string
	Subcommands    []SlashCommandUIItem
	RunsDirectly   bool
}

// SlashCommandUIProps 是面板属性。
type SlashCommandUIProps struct {
	// AssistantConfigured 为 true 且 Commands 为空时，按内置命令注册表自行加载。
	AssistantConfigured bool
	Commands            []SlashCommandUIItem
	LevelLabel          string
	Filter              string
	SelectedIndex       int
	Columns             int
}

// SlashCommandUI 是斜杠命令面板。
type SlashCommandUI struct {
	Props SlashCommandUIProps
}

// NewSlashCommandUI 创建面板。
func NewSlashCommandUI(props SlashCommandUIProps) *SlashCommandUI {
	return &SlashCommandUI{Props: props}
}

// resolvedDescription 优先按 i18n key 取当前语言的描述，切换语言后立即生效。
func (item SlashCommandUIItem) resolvedDescription() string {
	if item.DescriptionKey != "" {
		return i18n.T(item.DescriptionKey, nil)
	}
	return item.Description
}

func truncateDescription(description string) string {
	runes := []rune(description)
	if len(runes) <= slashMaxDescriptionLength {
		return description
	}
	return strings.TrimSpace(string(runes[:slashMaxDescriptionLength])) + "…"
}

func slashSubcommandDescription(parentName string, subcommand registry.CommandSubcommand) string {
	if subcommand.DescriptionKey != "" {
		return i18n.T(subcommand.DescriptionKey, nil)
	}
	if subcommand.Description != "" {
		return subcommand.Description
	}
	if parentName == "language" {
		for _, locale := range i18n.Locales {
			if string(locale) == subcommand.Name {
				return i18n.LocaleLabels[locale]
			}
		}
	}
	return ""
}

func slashPermissionModeItems() []SlashCommandUIItem {
	return []SlashCommandUIItem{
		{Name: "default", Description: i18n.T("mode.manual", nil), Category: "system"},
		{Name: "plan", Description: i18n.T("mode.plan", nil), Category: "system"},
		{Name: "auto", Description: i18n.T("mode.auto", nil), Category: "system"},
		{Name: "bypassPermissions", Description: i18n.T("mode.bypassPermissions", nil), Category: "system"},
	}
}

func builtinSlashCommands() []SlashCommandUIItem {
	items := make([]SlashCommandUIItem, 0, len(registry.BuiltinCommandDescriptors))
	for _, descriptor := range registry.BuiltinCommandDescriptors {
		description := descriptor.Description
		if descriptor.DescriptionKey != "" {
			description = i18n.T(descriptor.DescriptionKey, nil)
		}
		item := SlashCommandUIItem{
			Name:           descriptor.Name,
			Description:    description,
			DescriptionKey: descriptor.DescriptionKey,
			Category:       descriptor.Kind,
			// 面板命令在裸命令上打开全屏，子命令仍可通过空格/Tab 展开。
			RunsDirectly: descriptor.Name == "config" || descriptor.Name == "plugins" || descriptor.Name == "skills" || descriptor.Name == "effort" || descriptor.Name == "language",
		}
		for _, subcommand := range descriptor.Subcommands {
			sub := SlashCommandUIItem{
				Name:           subcommand.Name,
				Description:    slashSubcommandDescription(descriptor.Name, subcommand),
				DescriptionKey: subcommand.DescriptionKey,
				Category:       "system",
			}
			if descriptor.Name == "permissions" && subcommand.Name == "mode" {
				sub.Subcommands = slashPermissionModeItems()
			}
			item.Subcommands = append(item.Subcommands, sub)
		}
		items = append(items, item)
	}
	// 终端专有命令：共享注册表不列出，但 CLI 自己的处理器支持它们。
	items = append(items,
		SlashCommandUIItem{
			Name:        "checkpoint",
			Description: i18n.T("cmd.checkpoint", nil),
			Category:    "system",
			Subcommands: []SlashCommandUIItem{
				{Name: "list", Description: i18n.T("checkpoint.sub.list", nil), Category: "system"},
				{Name: "restore", Description: i18n.T("checkpoint.sub.restore", nil), Category: "system"},
			},
		},
		SlashCommandUIItem{Name: "status", Description: i18n.T("cmd.status", nil), Category: "system"},
		SlashCommandUIItem{Name: "doctor", Description: i18n.T("cmd.doctor", nil), Category: "system"},
		SlashCommandUIItem{Name: "goals", Description: i18n.T("cmd.goals", nil), Category: "system"},
	)
	return items
}

func (s *SlashCommandUI) allCommands() []SlashCommandUIItem {
	if s.Props.Commands != nil {
		return s.Props.Commands
	}
	// TS 在挂载后按 assistant 异步加载命令；Go 渲染时构建同样的列表，
	// locale 切换后描述随 T() 一起更新。
	if s.Props.AssistantConfigured {
		return builtinSlashCommands()
	}
	return []SlashCommandUIItem{
		{Name: "help", Description: i18n.T("cmd.help", nil), Category: "system"},
		{Name: "clear", Description: i18n.T("cmd.clear", nil), Category: "system"},
		{Name: "exit", Description: i18n.T("cmd.exit", nil), Category: "system"},
	}
}

func (s *SlashCommandUI) filteredCommands() []SlashCommandUIItem {
	filterLower := strings.ToLower(s.Props.Filter)
	all := s.allCommands()
	filtered := make([]SlashCommandUIItem, 0, len(all))
	for _, command := range all {
		if strings.Contains(strings.ToLower(command.Name), filterLower) {
			filtered = append(filtered, command)
		}
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		aStarts := strings.HasPrefix(strings.ToLower(filtered[i].Name), filterLower)
		bStarts := strings.HasPrefix(strings.ToLower(filtered[j].Name), filterLower)
		if aStarts && !bStarts {
			return true
		}
		if !aStarts && bStarts {
			return false
		}
		return strings.ToLower(filtered[i].Name) < strings.ToLower(filtered[j].Name)
	})
	return filtered
}

// View 渲染命令面板。
func (s *SlashCommandUI) View() string {
	filtered := s.filteredCommands()
	if len(filtered) == 0 {
		return i18n.T("commands.noMatches", nil)
	}
	windowStart := maxInt(0, minInt(s.Props.SelectedIndex-(slashMaxVisibleCommands-1), len(filtered)-slashMaxVisibleCommands))
	if windowStart > len(filtered) {
		windowStart = len(filtered)
	}
	end := minInt(len(filtered), windowStart+slashMaxVisibleCommands)
	visible := filtered[windowStart:end]

	columns := s.Props.Columns
	if columns <= 0 {
		columns = 80
	}
	maxNameLen := 0
	for _, command := range visible {
		if len([]rune(command.Name)) > maxNameLen {
			maxNameLen = len([]rune(command.Name))
		}
	}
	nameWidth := minInt(maxNameLen+6, columns*45/100)

	lines := make([]string, 0, len(visible)+3)
	if s.Props.LevelLabel != "" {
		lines = append(lines, "-- "+s.Props.LevelLabel+" --")
	}
	th := tuiTheme()
	for index, command := range visible {
		isSelected := windowStart+index == s.Props.SelectedIndex
		label := "/" + command.Name
		description := truncateDescription(command.resolvedDescription())
		pointer := "  "
		nameColor := th.Text.Primary
		descColor := th.Text.Secondary
		if isSelected {
			pointer = "> "
			nameColor = th.Accent
			descColor = th.Text.Primary
		}
		line := tuiStyle(pointer, th.Accent, false, false, false) +
			tuiStyle(lo18PadRight(label, nameWidth), nameColor, isSelected, false, false) +
			"  " + tuiStyle(description, descColor, false, false, false)
		lines = append(lines, line)
	}
	lines = append(lines, "", tuiStyle("("+itoa(minInt(s.Props.SelectedIndex+1, len(filtered)))+"/"+itoa(len(filtered))+")", th.Text.Secondary, false, false, false))
	return strings.Join(lines, "\n")
}
