// Composer（输入框）：文本缓冲、斜杠命令面板、@ 文件/智能体/MCP 补全、
// 历史导航与 Ctrl+F 历史搜索、模式切换、Esc 语义、语音提示与页脚状态行。
// TS 版是 1545 行的 Ink 组件；Go 版保留同一套按键状态机，渲染改为 Lines()，
// 依赖的服务/键位通过 UserInputOptions 注入，测试可直接驱动 HandleKey。
//
// 来源：extensions/cli/src/ui/UserInput.tsx
package ui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// InputKey 是 composer 处理的按键（对应 useKeypress 的 Key）。
type InputKey struct {
	Name       string
	Shift      bool
	Alt        bool
	Ctrl       bool
	Cmd        bool
	Insertable bool
	Sequence   string
}

// PromptMarkerTone 是指针色调。
type PromptMarkerTone string

const (
	PromptToneSubtle PromptMarkerTone = "subtle"
	PromptToneBash   PromptMarkerTone = "bash"
	PromptToneRemote PromptMarkerTone = "remote"
)

// PromptMarkerState 是输入框前的指针。
type PromptMarkerState struct {
	Glyph string
	Tone  PromptMarkerTone
	Dim   bool
}

// PromptMarker 返回输入框前的指针：普通为 "> "，shell 为 "$ "，远程为 "◉ "。
func PromptMarker(bash, remote, busy bool) PromptMarkerState {
	if bash {
		return PromptMarkerState{Glyph: "$ ", Tone: PromptToneBash, Dim: busy}
	}
	if remote {
		return PromptMarkerState{Glyph: "◉ ", Tone: PromptToneRemote, Dim: busy}
	}
	return PromptMarkerState{Glyph: "> ", Tone: PromptToneSubtle, Dim: busy}
}

// SlashCommand 是斜杠命令（含子命令）。
type SlashCommand struct {
	Name         string
	Description  string
	Category     string
	RunsDirectly bool
	Subcommands  []SlashCommand
}

// SuggestionItem 是统一补全列表的一行。
type SuggestionItem struct {
	Kind        string // "command" | "file" | "agent" | "mcp"
	Key         string
	Label       string
	Description string
	InsertText  string
	FilePath    string
	IsDirectory bool
}

// SuggestionSource 是文件/智能体/MCP 资源来源的通用形态。
type SuggestionSource struct {
	Path        string
	DisplayName string
	Name        string
	Description string
	URI         string
	Title       string
}

// VoiceController 是语音输入的抽象，便于测试注入。
type VoiceController struct {
	Toggle         func()
	Cancel         func() bool
	Phase          func() string
	Error          func() string
	ClearError     func()
	Levels         func() []float64
	ElapsedSeconds func() int
	ToggleKey      func(InputKey) bool
	StopKeyLabel   func() string
}

// UserInputOptions 注入 composer 的回调与依赖。
type UserInputOptions struct {
	OnSubmit             func(message string, images map[string][]byte)
	OnInterrupt          func()
	OnFileAttached       func(filePath, content string)
	OnShowEditSelector   func()
	OnOpenPalette        func()
	OnStatusMessage      func(string)
	OnExit               func()
	OnModeChange         func(mode string)
	IsWaitingForResponse bool
	IsCompacting         bool
	InputMode            bool
	Disabled             bool
	HideNormalUI         bool
	IsRemoteMode         bool
	AssistantLoaded      bool
	Placeholder          string
	Columns              int
	TerminalRows         int
	Commands             []SlashCommand
	Files                []SuggestionSource
	Agents               []SuggestionSource
	MCPResources         []SuggestionSource
	Voice                *VoiceController
	// InitialMode 是权限模式（default/plan/auto/bypassPermissions）。
	InitialMode string
	// Now 用于双 Esc 计时，测试可注入。
	Now func() time.Time
}

type composerHistorySearch struct {
	active     bool
	query      string
	matches    []string
	matchIndex int
	original   string
}

// UserInput 是 composer 的模型。
type UserInput struct {
	opts UserInputOptions

	buffer *TextBuffer

	history           *utils.InputHistory
	historyNavigation bool

	showSlashCommands    bool
	slashCommandFilter   string
	slashParent          string
	slashLevel           []SlashCommand
	selectedCommandIndex int

	showBashMode      bool
	showFileSearch    bool
	fileSearchFilter  string
	selectedFileIndex int

	imageCounter int
	imageMap     map[string][]byte

	mode            string
	lastEscapePress time.Time
	search          composerHistorySearch
}

// NewUserInput 创建 composer。
func NewUserInput(opts UserInputOptions) *UserInput {
	if opts.Columns <= 0 {
		opts.Columns = 80
	}
	if opts.TerminalRows <= 0 {
		opts.TerminalRows = 24
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	mode := opts.InitialMode
	if mode == "" {
		mode = "auto"
	}
	commands := opts.Commands
	if len(commands) == 0 {
		commands = []SlashCommand{
			{Name: "help", Description: i18n.T("cmd.help", nil), Category: "system"},
			{Name: "clear", Description: i18n.T("cmd.clear", nil), Category: "system"},
			{Name: "exit", Description: i18n.T("cmd.exit", nil), Category: "system"},
		}
	}
	u := &UserInput{
		opts:     opts,
		buffer:   NewTextBuffer(),
		history:  utils.NewInputHistory(),
		imageMap: map[string][]byte{},
		mode:     mode,
	}
	u.buffer.SetStateChangeCallback(func() { u.syncDerivedState() })
	return u
}

// Buffer 返回底层文本缓冲（测试用）。
func (u *UserInput) Buffer() *TextBuffer { return u.buffer }

// Mode 返回当前权限模式。
func (u *UserInput) Mode() string { return u.mode }

var permissionModes = []string{"default", "plan", "auto", "bypassPermissions"}

func modeLabel(mode string) string {
	switch mode {
	case "default":
		return i18n.T("mode.manual", nil)
	case "plan":
		return i18n.T("mode.plan", nil)
	case "auto":
		return i18n.T("mode.auto", nil)
	case "bypassPermissions":
		return i18n.T("mode.bypassPermissions", nil)
	case "dontAsk":
		return i18n.T("mode.dontAsk", nil)
	}
	return i18n.T("mode.manual", nil)
}

func (u *UserInput) cycleModes() string {
	current := -1
	for i, m := range permissionModes {
		if m == u.mode {
			current = i
			break
		}
	}
	next := permissionModes[(current+1)%len(permissionModes)]
	u.mode = next
	if u.opts.OnModeChange != nil {
		u.opts.OnModeChange(next)
	}
	return next
}

func (u *UserInput) syncDerivedState() {
	u.updateSlashCommandState()
	u.updateFileSearchState()
	u.updateBashModeState()
}

func (u *UserInput) updateBashModeState() {
	trimmed := strings.TrimLeftFunc(u.buffer.Text(), isSpaceRune)
	isBash := strings.HasPrefix(trimmed, "!")
	u.showBashMode = isBash
	if isBash {
		u.showSlashCommands = false
		u.showFileSearch = false
	}
}

func isSpaceRune(r rune) bool {
	return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\v' || r == '\f' || r == 0x00a0 || r > 0x2000 && r <= 0x200a || r == 0x3000
}

func (u *UserInput) updateSlashCommandState() {
	text := u.buffer.Text()
	if !strings.HasPrefix(strings.TrimLeftFunc(text, isSpaceRune), "/") && !u.showSlashCommands {
		return
	}
	parsed := compParseSlashInput(text, u.buffer.Cursor(), u.slashCommandsRoot())
	u.showSlashCommands = parsed.active
	if len(parsed.path) > 0 {
		u.slashParent = strings.Join(parsed.path, " ")
	} else {
		u.slashParent = ""
	}
	u.slashLevel = parsed.level
	u.slashCommandFilter = parsed.filter
	u.selectedCommandIndex = 0
	if parsed.active {
		u.showFileSearch = false
	}
}

func (u *UserInput) slashCommandsRoot() []SlashCommand {
	if len(u.opts.Commands) > 0 {
		return u.opts.Commands
	}
	return []SlashCommand{
		{Name: "help", Description: i18n.T("cmd.help", nil), Category: "system"},
		{Name: "clear", Description: i18n.T("cmd.clear", nil), Category: "system"},
		{Name: "exit", Description: i18n.T("cmd.exit", nil), Category: "system"},
	}
}

func (u *UserInput) updateFileSearchState() {
	text := u.buffer.Text()
	trimmed := strings.TrimLeftFunc(text, isSpaceRune)
	suppressed := u.opts.IsRemoteMode || strings.HasPrefix(trimmed, "!") || strings.HasPrefix(trimmed, "/")
	if suppressed && !u.showFileSearch {
		return
	}
	firstAtIndex := -1
	if !suppressed {
		cursor := u.buffer.Cursor()
		runes := []rune(text)
		if cursor > len(runes) {
			cursor = len(runes)
		}
		firstAtIndex = activeFileSearchAtIndex(string(runes[:cursor]))
	}
	if firstAtIndex == -1 {
		u.showFileSearch = false
		return
	}
	u.showFileSearch = true
	runes := []rune(text)
	cursor := u.buffer.Cursor()
	if cursor > len(runes) {
		cursor = len(runes)
	}
	if firstAtIndex+1 <= cursor {
		u.fileSearchFilter = string(runes[firstAtIndex+1 : cursor])
	} else {
		u.fileSearchFilter = ""
	}
	u.selectedFileIndex = 0
	u.showSlashCommands = false
	u.showBashMode = false
}

// activeFileSearchAtIndex 找到光标前开启文件搜索的 "@"：必须在词首且与光标间无空白。
func activeFileSearchAtIndex(beforeCursor string) int {
	start := strings.LastIndexAny(beforeCursor, " \n") + 1
	if !strings.HasPrefix(beforeCursor[start:], "@") {
		return -1
	}
	return utf8.RuneCountInString(beforeCursor[:start])
}

// ---- 斜杠命令解析（对应 slashCommandParser.ts） ----

type slashParse struct {
	leaf          *SlashCommand
	filter        string
	level         []SlashCommand
	path          []string
	active        bool
	trailingSpace bool
}

func compNormalizeSlashLevel(commands []SlashCommand) []SlashCommand {
	out := make([]SlashCommand, 0, len(commands))
	for _, child := range commands {
		out = append(out, SlashCommand{
			Name:         child.Name,
			Description:  child.Description,
			Category:     "system",
			RunsDirectly: child.RunsDirectly,
			Subcommands:  compNormalizeSlashLevel(child.Subcommands),
		})
	}
	return out
}

func compMatchesCommand(command SlashCommand, token string) bool {
	return strings.EqualFold(command.Name, token)
}

func compParseSlashInput(text string, cursor int, commands []SlashCommand) slashParse {
	inactive := slashParse{}
	runes := []rune(text)
	if cursor > len(runes) {
		cursor = len(runes)
	}
	if cursor < 0 {
		cursor = 0
	}
	beforeCursor := strings.TrimLeftFunc(string(runes[:cursor]), isSpaceRune)
	if !strings.HasPrefix(beforeCursor, "/") {
		return inactive
	}
	body := beforeCursor[1:]
	trailingSpace := len(body) > 0 && (body[len(body)-1] == ' ' || body[len(body)-1] == '\t' || body[len(body)-1] == '\n')
	parts := strings.Fields(body)
	partial := ""
	if !trailingSpace && len(parts) > 0 {
		partial = parts[len(parts)-1]
		parts = parts[:len(parts)-1]
	}
	completed := parts

	level := commands
	var leaf *SlashCommand
	for _, part := range completed {
		var found *SlashCommand
		for i := range level {
			if compMatchesCommand(level[i], part) {
				found = &level[i]
				break
			}
		}
		if found == nil {
			return inactive
		}
		copied := *found
		leaf = &copied
		level = compNormalizeSlashLevel(found.Subcommands)
		if len(level) == 0 {
			return inactive
		}
	}
	// 精确、无参数叶子保留自己的行用于补全；带尾随空格则进入其子命令。
	var exact *SlashCommand
	for i := range level {
		if compMatchesCommand(level[i], partial) {
			exact = &level[i]
			break
		}
	}
	if exact != nil && !trailingSpace && len(completed) == 0 && partial != "" {
		return slashParse{active: true, level: level, filter: partial, path: completed}
	}
	var leafPtr *SlashCommand
	if trailingSpace {
		leafPtr = leaf
	}
	return slashParse{active: true, level: level, filter: partial, path: completed, leaf: leafPtr, trailingSpace: trailingSpace}
}

func compFilterSlashLevel(commands []SlashCommand, filter string) []SlashCommand {
	needle := strings.ToLower(filter)
	filtered := make([]SlashCommand, 0, len(commands))
	for _, command := range commands {
		if strings.Contains(strings.ToLower(command.Name), needle) ||
			strings.Contains(strings.ToLower(command.Description), needle) {
			filtered = append(filtered, command)
		}
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		aStarts := strings.HasPrefix(strings.ToLower(filtered[i].Name), needle)
		bStarts := strings.HasPrefix(strings.ToLower(filtered[j].Name), needle)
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

func compFilterCommandList(commands []SlashCommand, filter string) []SlashCommand {
	return compFilterSlashLevel(commands, filter)
}

// ---- 建议列表（对应 suggestionSources.ts 的最小子集） ----

const suggestionResultLimit = 15
const maxVisibleSuggestions = 5

func suggestionIcon(kind string) string {
	switch kind {
	case "file":
		return "+"
	case "agent":
		return "*"
	case "mcp":
		return "◇"
	}
	return ""
}

func suggestionDisplay(item SuggestionItem) string {
	icon := suggestionIcon(item.Kind)
	if icon != "" {
		return icon + " " + item.Label
	}
	return item.Label
}

func commandSuggestionItems(commands []SlashCommand) []SuggestionItem {
	items := make([]SuggestionItem, 0, len(commands))
	for _, c := range commands {
		items = append(items, SuggestionItem{
			Kind:        "command",
			Key:         "command:" + c.Name,
			Label:       "/" + c.Name,
			Description: c.Description,
			InsertText:  "/" + c.Name,
		})
	}
	return items
}

func fileSuggestionFromPath(path string) SuggestionItem {
	idx := strings.LastIndex(path, "/")
	description := ""
	if idx != -1 {
		description = path[:idx]
	}
	return SuggestionItem{
		Kind:        "file",
		Key:         "file:" + path,
		Label:       path,
		Description: description,
		InsertText:  path,
		FilePath:    path,
	}
}

// topLevelPathItems 是 `@` 后的第一级：顶层目录在前、顶层文件在后。
func topLevelPathItems(files []SuggestionSource) []SuggestionItem {
	return pathChildItems(files, "", "")
}

// pathChildItems 列出目录前缀 dir 下的下一级条目，名字以 prefix 开头（不分大小写）；
// 目录排在前并以 `/` 结尾，文件排在后。
func pathChildItems(files []SuggestionSource, dir, prefix string) []SuggestionItem {
	needle := strings.ToLower(prefix)
	directories := map[string]SuggestionItem{}
	plainFiles := map[string]SuggestionItem{}
	for _, file := range files {
		if !strings.HasPrefix(file.Path, dir) {
			continue
		}
		rest := file.Path[len(dir):]
		if rest == "" {
			continue
		}
		if idx := strings.Index(rest, "/"); idx >= 0 {
			name := rest[:idx]
			if !strings.HasPrefix(strings.ToLower(name), needle) {
				continue
			}
			child := dir + name + "/"
			if _, ok := directories[child]; !ok {
				directories[child] = SuggestionItem{
					Kind:        "file",
					Key:         "file:" + child,
					Label:       child,
					InsertText:  child,
					IsDirectory: true,
				}
			}
			continue
		}
		if !strings.HasPrefix(strings.ToLower(rest), needle) {
			continue
		}
		plainFiles[file.Path] = fileSuggestionFromPath(file.Path)
	}
	dirItems := make([]SuggestionItem, 0, len(directories))
	for _, d := range directories {
		dirItems = append(dirItems, d)
	}
	sort.Slice(dirItems, func(i, j int) bool { return dirItems[i].Label < dirItems[j].Label })
	fileItems := make([]SuggestionItem, 0, len(plainFiles))
	for _, f := range plainFiles {
		fileItems = append(fileItems, f)
	}
	sort.Slice(fileItems, func(i, j int) bool { return fileItems[i].Label < fileItems[j].Label })
	out := append(dirItems, fileItems...)
	if len(out) > suggestionResultLimit {
		out = out[:suggestionResultLimit]
	}
	return out
}

func filterSuggestionItems(items []SuggestionItem, query string) []SuggestionItem {
	needle := strings.ToLower(query)
	if needle == "" {
		return append([]SuggestionItem(nil), items...)
	}
	out := make([]SuggestionItem, 0, len(items))
	for _, item := range items {
		if strings.Contains(strings.ToLower(item.Label+" "+item.Description), needle) {
			out = append(out, item)
		}
	}
	return out
}

func fileSuggestionItems(files []SuggestionSource, query string) []SuggestionItem {
	if query == "" {
		return topLevelPathItems(files)
	}
	if idx := strings.LastIndex(query, "/"); idx != -1 {
		// 路径查询逐级下钻：只列这一层目录的内容，选中目录补 `/` 后继续往里走。
		return pathChildItems(files, query[:idx+1], query[idx+1:])
	}
	needle := strings.ToLower(query)
	// 本层同前缀的目录/文件排在最前（`@src` 先给 `src/`），后面再补整条路径里的命中。
	matches := pathChildItems(files, "", query)
	seen := make(map[string]bool, len(matches))
	for _, item := range matches {
		seen[item.Key] = true
	}
	for _, file := range files {
		if len(matches) >= suggestionResultLimit {
			break
		}
		idx := strings.LastIndex(file.Path, "/")
		description := ""
		if idx != -1 {
			description = file.Path[:idx]
		}
		if !strings.Contains(strings.ToLower(file.Path+" "+description), needle) {
			continue
		}
		item := fileSuggestionFromPath(file.Path)
		if seen[item.Key] {
			continue
		}
		seen[item.Key] = true
		matches = append(matches, item)
	}
	return matches
}

func agentSuggestionItems(agents []SuggestionSource) []SuggestionItem {
	items := make([]SuggestionItem, 0, len(agents))
	for _, agent := range agents {
		items = append(items, SuggestionItem{
			Kind:        "agent",
			Key:         "agent:" + agent.Name,
			Label:       agent.Name,
			Description: agent.Description,
			InsertText:  agent.Name,
		})
	}
	return items
}

func mcpSuggestionItems(resources []SuggestionSource) []SuggestionItem {
	items := make([]SuggestionItem, 0, len(resources))
	for _, resource := range resources {
		label := resource.Name
		if label == "" {
			label = resource.Title
		}
		if label == "" {
			label = resource.URI
		}
		if label == "" {
			continue
		}
		insertText := resource.URI
		if insertText == "" {
			insertText = label
		}
		description := resource.Description
		if description == "" {
			description = resource.URI
		}
		items = append(items, SuggestionItem{
			Kind:        "mcp",
			Key:         "mcp:" + insertText,
			Label:       label,
			Description: description,
			InsertText:  insertText,
		})
	}
	return items
}

func mergeSuggestionGroups(groups ...[]SuggestionItem) []SuggestionItem {
	total := 0
	for _, g := range groups {
		total += len(g)
	}
	out := make([]SuggestionItem, 0, total)
	for _, g := range groups {
		out = append(out, g...)
	}
	if len(out) > suggestionResultLimit {
		out = out[:suggestionResultLimit]
	}
	return out
}

func (u *UserInput) buildAtSuggestions(query string) []SuggestionItem {
	if !u.opts.AssistantLoaded {
		return nil
	}
	return mergeSuggestionGroups(
		fileSuggestionItems(u.opts.Files, query),
		filterSuggestionItems(agentSuggestionItems(u.opts.Agents), query),
		filterSuggestionItems(mcpSuggestionItems(u.opts.MCPResources), query),
	)
}

func (u *UserInput) unifiedSlashItems() []SuggestionItem {
	if !u.opts.AssistantLoaded {
		return nil
	}
	level := u.slashLevel
	if len(level) == 0 {
		level = u.slashCommandsRoot()
	}
	return commandSuggestionItems(compFilterCommandList(level, u.slashCommandFilter))
}

// ---- 选择与提交 ----

func (u *UserInput) levelCommands() []SlashCommand {
	if len(u.slashLevel) > 0 {
		return u.slashLevel
	}
	return u.slashCommandsRoot()
}

func (u *UserInput) selectSlashCommand(commandName string) {
	text := u.buffer.Text()
	runes := []rune(text)
	cursor := u.buffer.Cursor()
	if cursor > len(runes) {
		cursor = len(runes)
	}
	beforeCursor := string(runes[:cursor])
	lastSlashIndex := strings.LastIndex(beforeCursor, "/")
	if lastSlashIndex == -1 {
		return
	}
	beforeSlash := string(runes[:lastSlashIndex])
	afterCursor := string(runes[cursor:])
	newText := beforeSlash + "/" + commandName + " " + afterCursor
	newCursorPos := lastSlashIndex + 1 + len([]rune(commandName)) + 1
	u.buffer.SetText(newText)
	u.buffer.SetCursor(newCursorPos)
	u.showBashMode = false
	u.syncDerivedState()
}

func (u *UserInput) acceptAtSuggestion(item SuggestionItem) {
	text := u.buffer.Text()
	runes := []rune(text)
	cursor := u.buffer.Cursor()
	if cursor > len(runes) {
		cursor = len(runes)
	}
	firstAtIndex := activeFileSearchAtIndex(string(runes[:cursor]))
	if firstAtIndex == -1 {
		return
	}
	beforeAt := string(runes[:firstAtIndex])
	afterCursor := string(runes[cursor:])
	atEnd := afterCursor == ""
	separator := " "
	if item.IsDirectory || (!atEnd && len(afterCursor) > 0 && isSpaceRune(rune(afterCursor[0]))) {
		separator = ""
	}
	newText := beforeAt + "@" + item.InsertText + separator + afterCursor
	newCursorPos := firstAtIndex + 1 + len([]rune(item.InsertText)) + len([]rune(separator))
	u.buffer.SetText(newText)
	u.buffer.SetCursor(newCursorPos)
	u.showFileSearch = false
	if item.FilePath != "" {
		AttachFileContent(u.opts.OnFileAttached, item.FilePath)
	}
	u.syncDerivedState()
}

// AttachFileContent 读取被接受的 @ 文件并交给 transcript 作为附件。
func AttachFileContent(onFileAttached func(filePath, content string), filePath string) {
	if onFileAttached == nil {
		return
	}
	// 默认把 @ 附件限制在工作区内；读取任意本地路径需要用户显式设置
	// TNT_ALLOW_ANY_ATTACHMENT_PATH=1。
	allowAny := os.Getenv("TNT_ALLOW_ANY_ATTACHMENT_PATH") == "1"
	var absolutePath string
	if allowAny {
		if abs, err := filepath.Abs(filePath); err == nil {
			absolutePath = abs
		} else {
			absolutePath = filePath
		}
	} else {
		cwd, err := os.Getwd()
		if err != nil {
			return
		}
		abs, err := filepath.Abs(filePath)
		if err != nil {
			return
		}
		rel, err := filepath.Rel(cwd, abs)
		if err != nil || strings.HasPrefix(rel, "..") {
			fmt.Fprintln(os.Stderr, i18n.T("ui.attachmentOutsideWorkspace", map[string]any{"path": filePath}))
			return
		}
		absolutePath = abs
	}
	lower := strings.ToLower(absolutePath)
	for _, ext := range []string{".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp"} {
		if strings.HasSuffix(lower, ext) {
			onFileAttached(absolutePath, "")
			return
		}
	}
	content, err := os.ReadFile(absolutePath)
	if err != nil {
		var pathErr *os.PathError
		if errors.As(err, &pathErr) && errors.Is(pathErr.Err, os.ErrNotExist) {
			onFileAttached(absolutePath, "")
			return
		}
		fmt.Fprintf(os.Stderr, "%s %v\n", i18n.T("chat.fileReadFailed", map[string]any{"path": filePath}), err)
		return
	}
	onFileAttached(absolutePath, string(content))
}

func (u *UserInput) handleSlashCommandNavigation(key InputKey) bool {
	filtered := compFilterSlashLevel(u.levelCommands(), u.slashCommandFilter)
	switch key.Name {
	case "up":
		if u.selectedCommandIndex > 0 {
			u.selectedCommandIndex--
		} else {
			u.selectedCommandIndex = len(filtered) - 1
		}
		if u.selectedCommandIndex < 0 {
			u.selectedCommandIndex = 0
		}
		return true
	case "down":
		if u.selectedCommandIndex < len(filtered)-1 {
			u.selectedCommandIndex++
		} else {
			u.selectedCommandIndex = 0
		}
		return true
	}
	if (key.Name == "enter" && !key.Shift) || key.Name == "tab" {
		if len(filtered) > 0 {
			idx := u.selectedCommandIndex
			if idx >= len(filtered) {
				idx = len(filtered) - 1
			}
			selected := filtered[idx]
			commandName := selected.Name
			fullCommand := commandName
			if u.slashParent != "" {
				fullCommand = u.slashParent + " " + commandName
			}
			hasParent := u.slashParent != ""
			hasChildren := len(selected.Subcommands) > 0
			runsDirectly := selected.RunsDirectly && strings.EqualFold(selected.Name, u.slashCommandFilter)
			canRun := key.Name == "enter" && u.slashCommandFilter != "" && commandName != "title" && (!hasChildren || runsDirectly)
			if hasParent && canRun {
				commandText := "/" + fullCommand
				u.history.AddEntry(commandText)
				if u.opts.OnSubmit != nil {
					u.opts.OnSubmit(commandText, nil)
				}
				u.buffer.SetText("")
				u.showSlashCommands = false
				u.slashParent = ""
				u.showBashMode = false
			} else if !hasParent && canRun {
				commandText := "/" + commandName
				u.history.AddEntry(commandText)
				if u.opts.OnSubmit != nil {
					u.opts.OnSubmit(commandText, nil)
				}
				u.buffer.SetText("")
				u.showSlashCommands = false
				u.showBashMode = false
			} else {
				u.selectSlashCommand(fullCommand)
			}
		}
		return true
	}
	return false
}

func (u *UserInput) handleFileSearchNavigation(key InputKey) bool {
	items := u.buildAtSuggestions(u.fileSearchFilter)
	if key.Ctrl && key.Name == "r" {
		return true
	}
	switch key.Name {
	case "up":
		if u.selectedFileIndex > 0 {
			u.selectedFileIndex--
		} else {
			u.selectedFileIndex = len(items) - 1
			if u.selectedFileIndex < 0 {
				u.selectedFileIndex = 0
			}
		}
		return true
	case "down":
		if u.selectedFileIndex < len(items)-1 {
			u.selectedFileIndex++
		} else {
			u.selectedFileIndex = 0
		}
		return true
	}
	if (key.Name == "enter" && !key.Shift) || key.Name == "tab" {
		if u.selectedFileIndex >= 0 && u.selectedFileIndex < len(items) {
			u.acceptAtSuggestion(items[u.selectedFileIndex])
		}
		return true
	}
	return false
}

// ---- 历史搜索（对应 hooks/useHistorySearch.ts） ----

func (u *UserInput) searchOpen() {
	text := u.buffer.Text()
	entries := u.history.SearchMatches(text)
	matches := make([]string, 0, len(entries))
	for _, entry := range entries {
		matches = append(matches, entry.Text)
	}
	matchIndex := -1
	if len(matches) > 0 {
		matchIndex = 0
	}
	u.search = composerHistorySearch{active: true, query: text, matches: matches, matchIndex: matchIndex, original: text}
	if len(matches) > 0 {
		u.showMatch(matches[0])
	}
	u.showSlashCommands = false
	u.showFileSearch = false
}

func (u *UserInput) showMatch(entry string) {
	u.buffer.SetText(entry)
	u.buffer.SetCursor(len([]rune(entry)))
}

func (u *UserInput) historySearchExit(kept string) {
	u.showMatch(kept)
	u.search = composerHistorySearch{}
	u.syncDerivedState()
}

func (u *UserInput) historySearchRefresh(query, fallback string) {
	entries := u.history.SearchMatches(query)
	matches := make([]string, 0, len(entries))
	for _, entry := range entries {
		matches = append(matches, entry.Text)
	}
	matchIndex := -1
	if len(matches) > 0 {
		matchIndex = 0
	}
	u.search.query = query
	u.search.matches = matches
	u.search.matchIndex = matchIndex
	if len(matches) > 0 {
		u.showMatch(matches[0])
	} else {
		u.showMatch(fallback)
	}
}

func (u *UserInput) historySearchMaybeOpen(key InputKey) bool {
	if key.Ctrl && key.Name == "f" && u.opts.InputMode && !u.showSlashCommands && !u.showFileSearch {
		u.searchOpen()
		return true
	}
	return false
}

func (u *UserInput) historySearchReset() {
	u.search = composerHistorySearch{}
}

func (u *UserInput) historySearchHandleKeys(key InputKey) {
	current := u.search
	if key.Ctrl && key.Name == "f" {
		if len(current.matches) > 0 && current.matchIndex < len(current.matches)-1 {
			next := current.matchIndex + 1
			u.showMatch(current.matches[next])
			u.search.matchIndex = next
		}
		return
	}
	if key.Name == "escape" {
		u.historySearchExit(current.original)
		return
	}
	if key.Name == "enter" && !key.Shift {
		u.historySearchExit(u.buffer.Text())
		return
	}
	if key.Name == "backspace" || key.Name == "delete" {
		if len([]rune(current.query)) > 0 {
			runes := []rune(current.query)
			u.historySearchRefresh(string(runes[:len(runes)-1]), current.original)
		}
		return
	}
	if !key.Ctrl && !key.Cmd && !key.Alt && key.Name != "tab" && key.Name != "up" && key.Name != "down" &&
		key.Name != "left" && key.Name != "right" && key.Insertable && len(key.Sequence) >= 1 {
		u.historySearchRefresh(current.query+key.Sequence, current.original)
	}
}

// ---- 按键分发 ----

func (u *UserInput) clearInput() {
	u.buffer.SetText("")
	u.buffer.SetCursor(0)
	u.imageMap = map[string][]byte{}
	u.showSlashCommands = false
	u.showFileSearch = false
	u.showBashMode = false
	u.history.ResetNavigation()
	u.historySearchReset()
}

func (u *UserInput) handleEnterKey() {
	live := u.buffer
	// 孤立的 "/" 不属于任何命令，留在输入框里。
	if strings.TrimSpace(live.Text()) == "/" {
		return
	}
	raw := live.Text()
	live.ExpandAllPasteBlocks()
	expanded := live.Text()
	submitted := strings.TrimSpace(expanded)
	images := map[string][]byte{}
	for id, data := range u.imageMap {
		if strings.Contains(expanded, id) {
			images[id] = data
		}
	}
	if submitted != "" {
		u.history.AddEntry(submitted)
		if u.opts.OnSubmit != nil {
			if len(images) == 0 {
				u.opts.OnSubmit(submitted, nil)
			} else {
				u.opts.OnSubmit(submitted, images)
			}
		}
		live.SetText("")
		live.SetCursor(0)
		u.imageMap = map[string][]byte{}
		u.showSlashCommands = false
		u.showBashMode = false
	}
	_ = raw
}

func (u *UserInput) handleEscapeKey(key InputKey) bool {
	if key.Name != "escape" {
		return false
	}
	if u.opts.InputMode && u.showBashMode && strings.TrimSpace(u.buffer.Text()) == "!" {
		u.buffer.SetText("")
		u.showBashMode = false
		return true
	}
	if u.opts.IsCompacting && u.opts.OnInterrupt != nil {
		u.opts.OnInterrupt()
		return true
	}
	if u.opts.IsWaitingForResponse && u.opts.OnInterrupt != nil {
		u.opts.OnInterrupt()
		return true
	}
	if u.showSlashCommands && u.opts.InputMode {
		u.showSlashCommands = false
		u.slashParent = ""
		return true
	}
	if u.showFileSearch && u.opts.InputMode {
		u.showFileSearch = false
		return true
	}
	now := u.opts.Now()
	secondPress := !u.lastEscapePress.IsZero() && now.Sub(u.lastEscapePress) < 500*time.Millisecond
	if u.opts.InputMode && !u.showSlashCommands && !u.showFileSearch && !u.showBashMode && u.opts.OnShowEditSelector != nil && secondPress {
		u.opts.OnShowEditSelector()
		u.lastEscapePress = time.Time{}
		return true
	}
	u.lastEscapePress = now
	return false
}

func (u *UserInput) dispatchComposerKeys(key InputKey) bool {
	if u.search.active {
		u.historySearchHandleKeys(key)
		return true
	}
	if u.historySearchMaybeOpen(key) {
		return true
	}
	if key.Name == "tab" && key.Shift {
		u.cycleModes()
		return true
	}
	if u.handleEscapeKey(key) {
		return true
	}
	if !u.historyNavigation && u.showSlashCommands && u.handleSlashCommandNavigation(key) {
		return true
	}
	if !u.historyNavigation && u.showFileSearch && u.handleFileSearchNavigation(key) {
		return true
	}
	if !u.showSlashCommands && !u.showFileSearch {
		navigate := func(entry *string) {
			if entry == nil {
				return
			}
			runes := []rune(*entry)
			u.buffer.SetText(*entry)
			u.buffer.SetCursor(len(runes))
			u.showSlashCommands = false
			u.showFileSearch = false
			u.historyNavigation = len(runes) > 0
		}
		text := u.buffer.Text()
		lineCount := len(strings.Split(text, "\n"))
		runes := []rune(text)
		cursor := u.buffer.Cursor()
		if cursor > len(runes) {
			cursor = len(runes)
		}
		cursorRow := strings.Count(string(runes[:cursor]), "\n")
		canMoveUp := cursorRow > 0 || lineCount > 1
		canMoveDown := cursorRow < lineCount-1 || lineCount > 1
		if key.Name == "up" && !canMoveUp {
			entry := u.history.NavigateUp(text)
			if entry != nil {
				u.historyNavigation = true
			}
			navigate(entry)
			return true
		}
		if key.Name == "down" && !canMoveDown {
			navigate(u.history.NavigateDown())
			return true
		}
	}
	if u.showSlashCommands || u.showFileSearch {
		return false
	}
	if key.Name == "tab" && !key.Shift && len([]rune(u.buffer.Text())) == 0 {
		// 提示建议的接受逻辑由 promptSuggestion 外部状态驱动；没有建议时什么也不做。
	}
	if key.Insertable {
		u.historyNavigation = false
		u.history.ResetNavigation()
	}
	return false
}

// HandleKey 处理一个按键；返回是否消费。
func (u *UserInput) HandleKey(key InputKey) bool {
	if u.opts.Disabled {
		return true
	}
	if u.opts.Voice != nil && !u.opts.IsRemoteMode {
		toggle := key.Ctrl && key.Name == "q"
		if u.opts.Voice.ToggleKey != nil {
			toggle = u.opts.Voice.ToggleKey(key)
		}
		if toggle {
			u.opts.Voice.Toggle()
			return true
		}
		if key.Name == "escape" && u.opts.Voice.Cancel() {
			return true
		}
	}
	if key.Ctrl && key.Name == "v" && !u.opts.IsRemoteMode {
		u.handleImagePaste()
		return true
	}
	if u.handleControlKeys(key) {
		return true
	}
	if u.dispatchComposerKeys(key) {
		return true
	}
	if key.Name == "enter" && !key.Shift && !u.showSlashCommands && !u.showFileSearch {
		u.handleEnterKey()
		return true
	}
	if key.Name == "newline" {
		u.buffer.HandleInput("\n", TextBufferKey{})
		u.syncDerivedState()
		return true
	}
	if key.Name == "paste" {
		u.buffer.HandleInput(key.Sequence, TextBufferKey{})
		u.syncDerivedState()
		return true
	}
	seq := key.Sequence
	if seq == "" && key.Insertable {
		seq = key.Name
	}
	if !key.Insertable && seq == "" {
		return false
	}
	bk := TextBufferKey{
		Name: key.Name, Ctrl: key.Ctrl, Meta: key.Cmd || key.Alt, Shift: key.Shift,
		Backspace: key.Name == "backspace", Delete: key.Name == "delete",
		LeftArrow: key.Name == "left", RightArrow: key.Name == "right",
		UpArrow: key.Name == "up", DownArrow: key.Name == "down",
		Return: key.Name == "enter", Tab: key.Name == "tab", Escape: key.Name == "escape",
	}
	consumed := u.buffer.HandleInput(seq, bk)
	u.syncDerivedState()
	return consumed
}

func (u *UserInput) handleImagePaste() {
	u.imageCounter++
	placeholder := fmt.Sprintf("[Image #%d]", u.imageCounter)
	// 剪贴板读取由外部服务提供；没有注入时只记录占位符。
	u.imageMap[placeholder] = nil
	u.buffer.InsertText(placeholder)
	u.syncDerivedState()
}

func (u *UserInput) handleControlKeys(key InputKey) bool {
	if key.Ctrl && key.Name == "c" {
		u.clearInput()
		return true
	}
	if key.Ctrl && key.Name == "d" {
		if u.opts.OnExit != nil {
			u.opts.OnExit()
		}
		return true
	}
	if key.Ctrl && key.Name == "p" && u.opts.OnOpenPalette != nil {
		u.opts.OnOpenPalette()
		return true
	}
	return false
}

// ---- 渲染 ----

func (u *UserInput) composerInteractive() bool {
	return u.opts.InputMode || u.opts.IsWaitingForResponse || u.opts.IsCompacting
}

func (u *UserInput) placeholderText() string {
	if u.opts.Placeholder != "" {
		return u.opts.Placeholder
	}
	if u.opts.IsRemoteMode {
		return i18n.T("composer.placeholderRemote", nil)
	}
	return i18n.T("composer.placeholder", nil)
}

func (u *UserInput) suggestionLines(items []SuggestionItem, selectedIndex int, emptyText string, levelLabel string) []string {
	var lines []string
	if levelLabel != "" {
		lines = append(lines, "-- "+levelLabel+" --")
	}
	if len(items) == 0 {
		lines = append(lines, emptyText)
		return lines
	}
	if selectedIndex < 0 {
		selectedIndex = 0
	}
	if selectedIndex >= len(items) {
		selectedIndex = len(items) - 1
	}
	// 五行的滑动窗口围绕选中行。
	start := selectedIndex - maxVisibleSuggestions/2
	if start < 0 {
		start = 0
	}
	end := start + maxVisibleSuggestions
	if end > len(items) {
		end = len(items)
		start = end - maxVisibleSuggestions
		if start < 0 {
			start = 0
		}
	}
	for i := start; i < end; i++ {
		prefix := "  "
		if i == selectedIndex {
			prefix = "> "
		}
		row := prefix + suggestionDisplay(items[i])
		if items[i].Description != "" {
			row += "  " + items[i].Description
		}
		lines = append(lines, row)
	}
	lines = append(lines, fmt.Sprintf("(%d/%d)", selectedIndex+1, len(items)))
	return lines
}

// Lines 返回当前帧的逐行文本。
func (u *UserInput) Lines() []string {
	if u.opts.Disabled {
		return nil
	}
	var lines []string
	if u.search.active {
		lines = append(lines, i18n.T("composer.historySearchHint", map[string]any{
			"query":   u.search.query,
			"current": u.search.matchIndex + 1,
			"total":   len(u.search.matches),
		}))
	}
	if u.opts.Voice != nil {
		phase := u.opts.Voice.Phase()
		if phase != "idle" {
			if phase == "recording" {
				stopLabel := "Ctrl+Q"
				if u.opts.Voice.StopKeyLabel != nil {
					stopLabel = u.opts.Voice.StopKeyLabel()
				}
				lines = append(lines, i18n.T("composer.voiceRecording", map[string]any{
					"wave": "",
					"time": "0:00",
					"key":  stopLabel,
				}))
			} else {
				lines = append(lines, i18n.T("composer.voiceTranscribing", nil))
			}
		} else if errText := u.opts.Voice.Error(); errText != "" {
			lines = append(lines, errText)
		}
	}

	overlayActive := (u.composerInteractive()) && !u.opts.HideNormalUI && !u.search.active
	showSlashOverlay := u.showSlashCommands && overlayActive
	showFileOverlay := u.showFileSearch && overlayActive
	if u.opts.AssistantLoaded {
		levelLabel := ""
		if u.slashParent != "" {
			levelLabel = "/" + u.slashParent
		}
		if showSlashOverlay {
			lines = append(lines, u.suggestionLines(u.unifiedSlashItems(), u.selectedCommandIndex, i18n.T("commands.noMatches", nil), levelLabel)...)
		}
		if showFileOverlay {
			lines = append(lines, u.suggestionLines(u.buildAtSuggestions(u.fileSearchFilter), u.selectedFileIndex, i18n.T("files.noMatches", nil), "")...)
		}
	} else {
		levelLabel := ""
		if u.slashParent != "" {
			levelLabel = "/" + u.slashParent
		}
		if showSlashOverlay {
			items := commandSuggestionItems(compFilterCommandList(u.levelCommands(), u.slashCommandFilter))
			lines = append(lines, u.suggestionLines(items, u.selectedCommandIndex, i18n.T("commands.noMatches", nil), levelLabel)...)
		}
		if showFileOverlay {
			lines = append(lines, u.suggestionLines(u.buildAtSuggestions(u.fileSearchFilter), u.selectedFileIndex, i18n.T("files.noMatches", nil), "")...)
		}
	}

	marker := PromptMarker(u.showBashMode, u.opts.IsRemoteMode, u.opts.IsWaitingForResponse || u.opts.IsCompacting)
	rule := strings.Repeat("─", u.opts.Columns)
	lines = append(lines, rule)

	text := u.buffer.Text()
	if text == "" {
		lines = append(lines, marker.Glyph+u.placeholderText())
	} else {
		bufferLines := strings.Split(text, "\n")
		lines = append(lines, marker.Glyph+bufferLines[0])
		for _, extra := range bufferLines[1:] {
			lines = append(lines, "  "+extra)
		}
	}
	lines = append(lines, rule)
	lines = append(lines, u.footerLine())
	return lines
}

func (u *UserInput) footerLine() string {
	parts := []string{modeLabel(u.mode)}
	if !u.opts.IsRemoteMode {
		if dir := formatWorkspaceLocation(os.Getenv("PWD")); dir != "" {
			parts = append(parts, dir)
		} else if cwd, err := os.Getwd(); err == nil {
			parts = append(parts, formatWorkspaceLocation(cwd))
		}
	}
	parts = append(parts, i18n.T("status.noModel", nil))
	return strings.Join(parts, " ")
}

func formatWorkspaceLocation(dir string) string {
	if dir == "" {
		return ""
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return dir
	}
	if dir == home {
		return "~"
	}
	if strings.HasPrefix(dir, home+string(os.PathSeparator)) {
		return "~" + dir[len(home):]
	}
	return dir
}
