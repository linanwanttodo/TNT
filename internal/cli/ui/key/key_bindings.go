// Package key 提供 TUI 的按键绑定配置、匹配器与 ANSI 键序列翻译。
//
// 本文件移植 gemini-cli 的 key bindings：命令枚举、可配置键绑定、
// 默认绑定表、分类与说明文案，以及从用户 keybindings.json 加载自定义绑定。
//
// 来源：extensions/cli/src/ui/key/keyBindings.ts
package key

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// Command 是全部键盘快捷键的命令枚举，值与 TS 的 Command 枚举一致。
type Command string

const (
	// Basic Controls
	CommandReturn Command = "basic.confirm"
	CommandEscape Command = "basic.cancel"
	CommandQuit   Command = "basic.quit"
	CommandExit   Command = "basic.exit"

	// Cursor Movement
	CommandHome          Command = "cursor.home"
	CommandEnd           Command = "cursor.end"
	CommandMoveUp        Command = "cursor.up"
	CommandMoveDown      Command = "cursor.down"
	CommandMoveLeft      Command = "cursor.left"
	CommandMoveRight     Command = "cursor.right"
	CommandMoveWordLeft  Command = "cursor.wordLeft"
	CommandMoveWordRight Command = "cursor.wordRight"

	// Editing
	CommandKillLineRight      Command = "edit.deleteRightAll"
	CommandKillLineLeft       Command = "edit.deleteLeftAll"
	CommandClearInput         Command = "edit.clear"
	CommandDeleteWordBackward Command = "edit.deleteWordLeft"
	CommandDeleteWordForward  Command = "edit.deleteWordRight"
	CommandDeleteCharLeft     Command = "edit.deleteLeft"
	CommandDeleteCharRight    Command = "edit.deleteRight"
	CommandUndo               Command = "edit.undo"
	CommandRedo               Command = "edit.redo"

	// Scrolling
	CommandScrollUp   Command = "scroll.up"
	CommandScrollDown Command = "scroll.down"
	CommandScrollHome Command = "scroll.home"
	CommandScrollEnd  Command = "scroll.end"
	CommandPageUp     Command = "scroll.pageUp"
	CommandPageDown   Command = "scroll.pageDown"

	// History & Search
	CommandHistoryUp                     Command = "history.previous"
	CommandHistoryDown                   Command = "history.next"
	CommandReverseSearch                 Command = "history.search.start"
	CommandSubmitReverseSearch           Command = "history.search.submit"
	CommandAcceptSuggestionReverseSearch Command = "history.search.accept"

	// Navigation
	CommandNavigationUp         Command = "nav.up"
	CommandNavigationDown       Command = "nav.down"
	CommandDialogNavigationUp   Command = "nav.dialog.up"
	CommandDialogNavigationDown Command = "nav.dialog.down"
	CommandDialogNext           Command = "nav.dialog.next"
	CommandDialogPrev           Command = "nav.dialog.previous"

	// Suggestions & Completions
	CommandAcceptSuggestion   Command = "suggest.accept"
	CommandCompletionUp       Command = "suggest.focusPrevious"
	CommandCompletionDown     Command = "suggest.focusNext"
	CommandExpandSuggestion   Command = "suggest.expand"
	CommandCollapseSuggestion Command = "suggest.collapse"

	// Text Input
	CommandSubmit                       Command = "input.submit"
	CommandQueueMessage                 Command = "input.queueMessage"
	CommandNewline                      Command = "input.newline"
	CommandOpenExternalEditor           Command = "input.openExternalEditor"
	CommandDeprecatedOpenExternalEditor Command = "input.deprecatedOpenExternalEditor"
	CommandPasteClipboard               Command = "input.paste"

	// App Controls
	CommandShowErrorDetails             Command = "app.showErrorDetails"
	CommandShowFullTodos                Command = "app.showFullTodos"
	CommandShowIDEContextDetail         Command = "app.showIdeContextDetail"
	CommandToggleMarkdown               Command = "app.toggleMarkdown"
	CommandToggleCopyMode               Command = "app.toggleCopyMode"
	CommandToggleMouseMode              Command = "app.toggleMouseMode"
	CommandToggleYolo                   Command = "app.toggleYolo"
	CommandCycleApprovalMode            Command = "app.cycleApprovalMode"
	CommandShowMoreLines                Command = "app.showMoreLines"
	CommandExpandPaste                  Command = "app.expandPaste"
	CommandFocusShellInput              Command = "app.focusShellInput"
	CommandUnfocusShellInput            Command = "app.unfocusShellInput"
	CommandClearScreen                  Command = "app.clearScreen"
	CommandRestartApp                   Command = "app.restart"
	CommandSuspendApp                   Command = "app.suspend"
	CommandShowShellInputUnfocusWarning Command = "app.showShellUnfocusWarning"
	CommandVoiceModePTT                 Command = "app.voiceModePTT"

	// Background Shell Controls
	CommandBackgroundShellEscape             Command = "background.escape"
	CommandBackgroundShellSelect             Command = "background.select"
	CommandToggleBackgroundShell             Command = "background.toggle"
	CommandToggleBackgroundShellList         Command = "background.toggleList"
	CommandKillBackgroundShell               Command = "background.kill"
	CommandUnfocusBackgroundShell            Command = "background.unfocus"
	CommandUnfocusBackgroundShellList        Command = "background.unfocusList"
	CommandShowBackgroundShellUnfocusWarning Command = "background.unfocusWarning"

	// Extension Controls
	CommandUpdateExtension Command = "extension.update"
	CommandLinkExtension   Command = "extension.link"

	CommandDumpFrame      Command = "app.dumpFrame"
	CommandStartRecording Command = "app.startRecording"
	CommandStopRecording  Command = "app.stopRecording"
)

// allCommands 是 Command 枚举的全部值，与 TS 枚举定义顺序一致。
var allCommands = []Command{
	CommandReturn, CommandEscape, CommandQuit, CommandExit,
	CommandHome, CommandEnd, CommandMoveUp, CommandMoveDown, CommandMoveLeft, CommandMoveRight,
	CommandMoveWordLeft, CommandMoveWordRight,
	CommandKillLineRight, CommandKillLineLeft, CommandClearInput, CommandDeleteWordBackward,
	CommandDeleteWordForward, CommandDeleteCharLeft, CommandDeleteCharRight, CommandUndo, CommandRedo,
	CommandScrollUp, CommandScrollDown, CommandScrollHome, CommandScrollEnd, CommandPageUp, CommandPageDown,
	CommandHistoryUp, CommandHistoryDown, CommandReverseSearch, CommandSubmitReverseSearch,
	CommandAcceptSuggestionReverseSearch,
	CommandNavigationUp, CommandNavigationDown, CommandDialogNavigationUp, CommandDialogNavigationDown,
	CommandDialogNext, CommandDialogPrev,
	CommandAcceptSuggestion, CommandCompletionUp, CommandCompletionDown, CommandExpandSuggestion,
	CommandCollapseSuggestion,
	CommandSubmit, CommandQueueMessage, CommandNewline, CommandOpenExternalEditor,
	CommandDeprecatedOpenExternalEditor, CommandPasteClipboard,
	CommandShowErrorDetails, CommandShowFullTodos, CommandShowIDEContextDetail, CommandToggleMarkdown,
	CommandToggleCopyMode, CommandToggleMouseMode, CommandToggleYolo, CommandCycleApprovalMode,
	CommandShowMoreLines, CommandExpandPaste, CommandFocusShellInput, CommandUnfocusShellInput,
	CommandClearScreen, CommandRestartApp, CommandSuspendApp, CommandShowShellInputUnfocusWarning,
	CommandVoiceModePTT,
	CommandBackgroundShellEscape, CommandBackgroundShellSelect, CommandToggleBackgroundShell,
	CommandToggleBackgroundShellList, CommandKillBackgroundShell, CommandUnfocusBackgroundShell,
	CommandUnfocusBackgroundShellList, CommandShowBackgroundShellUnfocusWarning,
	CommandUpdateExtension, CommandLinkExtension,
	CommandDumpFrame, CommandStartRecording, CommandStopRecording,
}

// validLongKeys 是允许的长按键名（按 TS 插入顺序保存，错误文案会列出）。
var validLongKeys = buildValidLongKeys()
var validLongKeySet = func() map[string]struct{} {
	set := make(map[string]struct{}, len(validLongKeys))
	for _, name := range validLongKeys {
		set[name] = struct{}{}
	}
	return set
}()

func buildValidLongKeys() []string {
	keys := make([]string, 0, 85)
	for i := 1; i <= 35; i++ {
		keys = append(keys, fmt.Sprintf("f%d", i))
	}
	for i := 0; i <= 9; i++ {
		keys = append(keys, fmt.Sprintf("numpad%d", i))
	}
	keys = append(keys,
		"left", "up", "right", "down", "pageup", "pagedown", "end", "home", "tab", "enter",
		"escape", "space", "backspace", "delete", "clear", "pausebreak", "capslock", "insert",
		"numlock", "scrolllock", "printscreen", "numpad_multiply", "numpad_add",
		"numpad_separator", "numpad_subtract", "numpad_decimal", "numpad_divide",
	)
	return keys
}

// Key 是 useKeypress 的按键对象（internal/cli/ui/hooks/use_keypress.go 落盘后应对齐此形状）。
type Key struct {
	Name       string
	Shift      bool
	Alt        bool
	Ctrl       bool
	Cmd        bool
	Insertable bool
	Sequence   string
}

// KeyBinding 是数据驱动的键绑定结构（用户可配置）。
type KeyBinding struct {
	// Name 是键名（如 'a'、'enter'、'tab'、'escape'）。
	Name  string
	Shift bool
	Alt   bool
	Ctrl  bool
	Cmd   bool
}

// NewKeyBinding 解析一个键绑定模式（如 "ctrl+shift+z"）。
func NewKeyBinding(pattern string) (KeyBinding, error) {
	remains := strings.TrimSpace(pattern)
	shift, alt, ctrl, cmd := false, false, false, false

	for {
		matched := false
		lower := strings.ToLower(remains)
		switch {
		case strings.HasPrefix(lower, "ctrl+"):
			ctrl = true
			remains = remains[5:]
			matched = true
		case strings.HasPrefix(lower, "shift+"):
			shift = true
			remains = remains[6:]
			matched = true
		case strings.HasPrefix(lower, "alt+"):
			alt = true
			remains = remains[4:]
			matched = true
		case strings.HasPrefix(lower, "option+"):
			alt = true
			remains = remains[7:]
			matched = true
		case strings.HasPrefix(lower, "opt+"):
			alt = true
			remains = remains[4:]
			matched = true
		case strings.HasPrefix(lower, "cmd+"):
			cmd = true
			remains = remains[4:]
			matched = true
		case strings.HasPrefix(lower, "meta+"):
			cmd = true
			remains = remains[5:]
			matched = true
		}
		if !matched {
			break
		}
	}

	key := remains
	isSingleChar := utf8.RuneCountInString(key) == 1
	if !isSingleChar {
		if _, ok := validLongKeySet[strings.ToLower(key)]; !ok {
			return KeyBinding{}, fmt.Errorf(
				`Invalid keybinding key: "%s" in "%s". Must be a single character or one of: %s`,
				key, pattern, strings.Join(validLongKeys, ", "),
			)
		}
	}

	name := strings.ToLower(key)
	return KeyBinding{
		Name:  name,
		Shift: shift || (isSingleChar && name != key),
		Alt:   alt,
		Ctrl:  ctrl,
		Cmd:   cmd,
	}, nil
}

// mustKeyBinding 解析默认表里的模式；非法模式是编程错误。
func mustKeyBinding(pattern string) KeyBinding {
	binding, err := NewKeyBinding(pattern)
	if err != nil {
		panic(err)
	}
	return binding
}

// Matches 报告按键是否匹配此绑定。
func (b KeyBinding) Matches(key Key) bool {
	return key.Name == b.Name && key.Shift == b.Shift && key.Alt == b.Alt && key.Ctrl == b.Ctrl && key.Cmd == b.Cmd
}

// Equals 报告两个绑定是否完全相同。
func (b KeyBinding) Equals(other KeyBinding) bool {
	return b.Name == other.Name && b.Shift == other.Shift && b.Alt == other.Alt && b.Ctrl == other.Ctrl && b.Cmd == other.Cmd
}

// KeyBindingConfig 把命令映射到它的键绑定列表。
type KeyBindingConfig map[Command][]KeyBinding

// DefaultKeyBindingConfig 是默认键绑定配置，与原版硬编码逻辑完全一致。
var DefaultKeyBindingConfig = buildDefaultKeyBindingConfig(platformKey())

// platformKey 把 Go 的 GOOS 映射到 TS 的 process.platform 名称。
func platformKey() string {
	if runtime.GOOS == "windows" {
		return "win32"
	}
	return runtime.GOOS
}

func buildDefaultKeyBindingConfig(platform string) KeyBindingConfig {
	cfg := KeyBindingConfig{
		// Basic Controls
		CommandReturn: {mustKeyBinding("enter")},
		CommandEscape: {mustKeyBinding("escape"), mustKeyBinding("ctrl+[")},
		CommandQuit:   {mustKeyBinding("ctrl+c")},
		CommandExit:   {mustKeyBinding("ctrl+d")},

		// Cursor Movement
		CommandHome:      {mustKeyBinding("ctrl+a"), mustKeyBinding("home")},
		CommandEnd:       {mustKeyBinding("ctrl+e"), mustKeyBinding("end")},
		CommandMoveUp:    {mustKeyBinding("up")},
		CommandMoveDown:  {mustKeyBinding("down")},
		CommandMoveLeft:  {mustKeyBinding("left")},
		CommandMoveRight: {mustKeyBinding("right"), mustKeyBinding("ctrl+f")},
		CommandMoveWordLeft: {
			mustKeyBinding("ctrl+left"),
			mustKeyBinding("alt+left"),
			mustKeyBinding("alt+b"),
		},
		CommandMoveWordRight: {
			mustKeyBinding("ctrl+right"),
			mustKeyBinding("alt+right"),
			mustKeyBinding("alt+f"),
		},

		// Editing
		CommandKillLineRight: {mustKeyBinding("ctrl+k")},
		CommandKillLineLeft:  {mustKeyBinding("ctrl+u")},
		CommandClearInput:    {mustKeyBinding("ctrl+c")},
		CommandDeleteWordBackward: {
			mustKeyBinding("ctrl+backspace"),
			mustKeyBinding("alt+backspace"),
			mustKeyBinding("ctrl+w"),
		},
		CommandDeleteWordForward: {
			mustKeyBinding("ctrl+delete"),
			mustKeyBinding("alt+delete"),
			mustKeyBinding("alt+d"),
		},
		CommandDeleteCharLeft:  {mustKeyBinding("backspace"), mustKeyBinding("ctrl+h")},
		CommandDeleteCharRight: {mustKeyBinding("delete"), mustKeyBinding("ctrl+d")},
		CommandUndo:            GetPlatformUndoBindings(platform),
		CommandRedo:            GetPlatformRedoBindings(platform),

		// Scrolling
		CommandScrollUp:   {mustKeyBinding("shift+up")},
		CommandScrollDown: {mustKeyBinding("shift+down")},
		CommandScrollHome: {mustKeyBinding("ctrl+home"), mustKeyBinding("shift+home")},
		CommandScrollEnd:  {mustKeyBinding("ctrl+end"), mustKeyBinding("shift+end")},
		CommandPageUp:     {mustKeyBinding("pageup")},
		CommandPageDown:   {mustKeyBinding("pagedown")},

		// History & Search
		CommandHistoryUp:                     {mustKeyBinding("ctrl+p")},
		CommandHistoryDown:                   {mustKeyBinding("ctrl+n")},
		CommandReverseSearch:                 {mustKeyBinding("ctrl+r")},
		CommandSubmitReverseSearch:           {mustKeyBinding("enter")},
		CommandAcceptSuggestionReverseSearch: {mustKeyBinding("tab")},

		// Navigation
		CommandNavigationUp:   {mustKeyBinding("up")},
		CommandNavigationDown: {mustKeyBinding("down")},
		// Navigation shortcuts appropriate for dialogs where we do not need to accept
		// text input.
		CommandDialogNavigationUp:   {mustKeyBinding("up"), mustKeyBinding("k")},
		CommandDialogNavigationDown: {mustKeyBinding("down"), mustKeyBinding("j")},
		CommandDialogNext:           {mustKeyBinding("tab")},
		CommandDialogPrev:           {mustKeyBinding("shift+tab")},

		// Suggestions & Completions
		CommandAcceptSuggestion:   {mustKeyBinding("tab"), mustKeyBinding("enter")},
		CommandCompletionUp:       {mustKeyBinding("up"), mustKeyBinding("ctrl+p")},
		CommandCompletionDown:     {mustKeyBinding("down"), mustKeyBinding("ctrl+n")},
		CommandExpandSuggestion:   {mustKeyBinding("right")},
		CommandCollapseSuggestion: {mustKeyBinding("left")},

		// Text Input
		// Must also exclude shift to allow shift+enter for newline
		CommandSubmit:       {mustKeyBinding("enter")},
		CommandQueueMessage: {mustKeyBinding("tab")},
		CommandNewline: {
			mustKeyBinding("ctrl+enter"),
			mustKeyBinding("cmd+enter"),
			mustKeyBinding("alt+enter"),
			mustKeyBinding("shift+enter"),
			mustKeyBinding("ctrl+j"),
		},
		CommandOpenExternalEditor: {
			mustKeyBinding("ctrl+g"),
			mustKeyBinding("ctrl+shift+g"),
		},
		CommandDeprecatedOpenExternalEditor: {mustKeyBinding("ctrl+x")},
		CommandPasteClipboard: {
			mustKeyBinding("ctrl+v"),
			mustKeyBinding("cmd+v"),
			mustKeyBinding("alt+v"),
		},

		// App Controls
		CommandShowErrorDetails:             {mustKeyBinding("f12")},
		CommandShowFullTodos:                {mustKeyBinding("ctrl+t")},
		CommandShowIDEContextDetail:         {mustKeyBinding("f4")},
		CommandToggleMarkdown:               {mustKeyBinding("alt+m")},
		CommandToggleCopyMode:               {mustKeyBinding("f9")},
		CommandToggleMouseMode:              {mustKeyBinding("ctrl+s")},
		CommandToggleYolo:                   {mustKeyBinding("ctrl+y")},
		CommandCycleApprovalMode:            {mustKeyBinding("shift+tab")},
		CommandShowMoreLines:                {mustKeyBinding("ctrl+o")},
		CommandExpandPaste:                  {mustKeyBinding("ctrl+o")},
		CommandFocusShellInput:              {mustKeyBinding("tab")},
		CommandUnfocusShellInput:            {mustKeyBinding("shift+tab")},
		CommandClearScreen:                  {mustKeyBinding("ctrl+l")},
		CommandRestartApp:                   {mustKeyBinding("r"), mustKeyBinding("shift+r")},
		CommandSuspendApp:                   {mustKeyBinding("ctrl+z")},
		CommandShowShellInputUnfocusWarning: {mustKeyBinding("tab")},
		CommandVoiceModePTT:                 {mustKeyBinding("ctrl+q")},

		// Background Shell Controls
		CommandBackgroundShellEscape:             {mustKeyBinding("escape")},
		CommandBackgroundShellSelect:             {mustKeyBinding("enter")},
		CommandToggleBackgroundShell:             {mustKeyBinding("ctrl+b")},
		CommandToggleBackgroundShellList:         {mustKeyBinding("ctrl+l")},
		CommandKillBackgroundShell:               {mustKeyBinding("ctrl+k")},
		CommandUnfocusBackgroundShell:            {mustKeyBinding("shift+tab")},
		CommandUnfocusBackgroundShellList:        {mustKeyBinding("tab")},
		CommandShowBackgroundShellUnfocusWarning: {mustKeyBinding("tab")},

		// Extension Controls
		CommandUpdateExtension: {mustKeyBinding("i")},
		CommandLinkExtension:   {mustKeyBinding("l")},

		CommandDumpFrame:      {mustKeyBinding("f8")},
		CommandStartRecording: {mustKeyBinding("f6")},
		CommandStopRecording:  {mustKeyBinding("f7")},
	}
	return cfg
}

// CommandCategory 把命令分组用于文档或 UI。
type CommandCategory struct {
	Title    string
	Commands []Command
}

// CommandCategories 是命令的分类元数据。
var CommandCategories = []CommandCategory{
	{"Basic Controls", []Command{CommandReturn, CommandEscape, CommandQuit, CommandExit}},
	{"Cursor Movement", []Command{
		CommandHome, CommandEnd, CommandMoveUp, CommandMoveDown, CommandMoveLeft, CommandMoveRight,
		CommandMoveWordLeft, CommandMoveWordRight,
	}},
	{"Editing", []Command{
		CommandKillLineRight, CommandKillLineLeft, CommandClearInput, CommandDeleteWordBackward,
		CommandDeleteWordForward, CommandDeleteCharLeft, CommandDeleteCharRight, CommandUndo, CommandRedo,
	}},
	{"Scrolling", []Command{
		CommandScrollUp, CommandScrollDown, CommandScrollHome, CommandScrollEnd, CommandPageUp, CommandPageDown,
	}},
	{"History & Search", []Command{
		CommandHistoryUp, CommandHistoryDown, CommandReverseSearch, CommandSubmitReverseSearch,
		CommandAcceptSuggestionReverseSearch,
	}},
	{"Navigation", []Command{
		CommandNavigationUp, CommandNavigationDown, CommandDialogNavigationUp, CommandDialogNavigationDown,
		CommandDialogNext, CommandDialogPrev,
	}},
	{"Suggestions & Completions", []Command{
		CommandAcceptSuggestion, CommandCompletionUp, CommandCompletionDown, CommandExpandSuggestion,
		CommandCollapseSuggestion,
	}},
	{"Text Input", []Command{
		CommandSubmit, CommandQueueMessage, CommandNewline, CommandOpenExternalEditor,
		CommandDeprecatedOpenExternalEditor, CommandPasteClipboard,
	}},
	{"App Controls", []Command{
		CommandShowErrorDetails, CommandShowFullTodos, CommandShowIDEContextDetail, CommandToggleMarkdown,
		CommandToggleCopyMode, CommandToggleMouseMode, CommandToggleYolo, CommandCycleApprovalMode,
		CommandShowMoreLines, CommandExpandPaste, CommandFocusShellInput, CommandUnfocusShellInput,
		CommandClearScreen, CommandRestartApp, CommandSuspendApp, CommandShowShellInputUnfocusWarning,
		CommandVoiceModePTT,
	}},
	{"Background Shell Controls", []Command{
		CommandBackgroundShellEscape, CommandBackgroundShellSelect, CommandToggleBackgroundShell,
		CommandToggleBackgroundShellList, CommandKillBackgroundShell, CommandUnfocusBackgroundShell,
		CommandUnfocusBackgroundShellList, CommandShowBackgroundShellUnfocusWarning,
		CommandDumpFrame, CommandStartRecording, CommandStopRecording,
	}},
	{"Extension Controls", []Command{CommandUpdateExtension, CommandLinkExtension}},
}

// CommandDescriptions 是每个命令的人类可读说明。
var CommandDescriptions = map[Command]string{
	CommandReturn: "Confirm the current selection or choice.",
	CommandEscape: "Dismiss dialogs or cancel the current focus.",
	CommandQuit:   "Cancel the current request or quit the CLI when input is empty.",
	CommandExit:   "Exit the CLI when the input buffer is empty.",

	CommandHome:          "Move the cursor to the start of the line.",
	CommandEnd:           "Move the cursor to the end of the line.",
	CommandMoveUp:        "Move the cursor up one line.",
	CommandMoveDown:      "Move the cursor down one line.",
	CommandMoveLeft:      "Move the cursor one character to the left.",
	CommandMoveRight:     "Move the cursor one character to the right.",
	CommandMoveWordLeft:  "Move the cursor one word to the left.",
	CommandMoveWordRight: "Move the cursor one word to the right.",

	CommandKillLineRight:      "Delete from the cursor to the end of the line.",
	CommandKillLineLeft:       "Delete from the cursor to the start of the line.",
	CommandClearInput:         "Clear all text in the input field.",
	CommandDeleteWordBackward: "Delete the previous word.",
	CommandDeleteWordForward:  "Delete the next word.",
	CommandDeleteCharLeft:     "Delete the character to the left.",
	CommandDeleteCharRight:    "Delete the character to the right.",
	CommandUndo:               "Undo the most recent text edit.",
	CommandRedo:               "Redo the most recent undone text edit.",

	CommandScrollUp:   "Scroll content up.",
	CommandScrollDown: "Scroll content down.",
	CommandScrollHome: "Scroll to the top.",
	CommandScrollEnd:  "Scroll to the bottom.",
	CommandPageUp:     "Scroll up by one page.",
	CommandPageDown:   "Scroll down by one page.",

	CommandHistoryUp:                     "Show the previous entry in history.",
	CommandHistoryDown:                   "Show the next entry in history.",
	CommandReverseSearch:                 "Start reverse search through history.",
	CommandSubmitReverseSearch:           "Submit the selected reverse-search match.",
	CommandAcceptSuggestionReverseSearch: "Accept a suggestion while reverse searching.",

	CommandNavigationUp:         "Move selection up in lists.",
	CommandNavigationDown:       "Move selection down in lists.",
	CommandDialogNavigationUp:   "Move up within dialog options.",
	CommandDialogNavigationDown: "Move down within dialog options.",
	CommandDialogNext:           "Move to the next item or question in a dialog.",
	CommandDialogPrev:           "Move to the previous item or question in a dialog.",

	CommandAcceptSuggestion:   "Accept the inline suggestion.",
	CommandCompletionUp:       "Move to the previous completion option.",
	CommandCompletionDown:     "Move to the next completion option.",
	CommandExpandSuggestion:   "Expand an inline suggestion.",
	CommandCollapseSuggestion: "Collapse an inline suggestion.",

	CommandSubmit:                       "Submit the current prompt.",
	CommandQueueMessage:                 "Queue the current prompt to be processed after the current task finishes.",
	CommandNewline:                      "Insert a newline without submitting.",
	CommandOpenExternalEditor:           "Open the current prompt or the plan in an external editor.",
	CommandDeprecatedOpenExternalEditor: "Deprecated command to open external editor.",
	CommandPasteClipboard:               "Paste from the clipboard.",

	CommandShowErrorDetails:             "Toggle the debug console for detailed error information.",
	CommandShowFullTodos:                "Toggle the full TODO list.",
	CommandShowIDEContextDetail:         "Show IDE context details.",
	CommandToggleMarkdown:               "Toggle Markdown rendering.",
	CommandToggleCopyMode:               "Toggle copy mode when in alternate buffer mode.",
	CommandToggleMouseMode:              "Toggle mouse mode (scrolling and clicking).",
	CommandToggleYolo:                   "Toggle YOLO (auto-approval) mode for tool calls.",
	CommandCycleApprovalMode:            "Cycle through approval modes: default (prompt), auto_edit (auto-approve edits), and plan (read-only). Plan mode is skipped when the agent is busy.",
	CommandShowMoreLines:                "Expand and collapse blocks of content when not in alternate buffer mode.",
	CommandExpandPaste:                  "Expand or collapse a paste placeholder when cursor is over placeholder.",
	CommandFocusShellInput:              "Move focus from Gemini to the active shell.",
	CommandUnfocusShellInput:            "Move focus from the shell back to Gemini.",
	CommandClearScreen:                  "Clear the terminal screen and redraw the UI.",
	CommandRestartApp:                   "Restart the application.",
	CommandSuspendApp:                   "Suspend the CLI and move it to the background.",
	CommandShowShellInputUnfocusWarning: "Show warning when trying to move focus away from shell input.",
	CommandVoiceModePTT:                 "Start or stop voice input. Esc cancels recording.",

	CommandBackgroundShellEscape:             "Dismiss background shell list.",
	CommandBackgroundShellSelect:             "Confirm selection in background shell list.",
	CommandToggleBackgroundShell:             "Toggle current background shell visibility.",
	CommandToggleBackgroundShellList:         "Toggle background shell list.",
	CommandKillBackgroundShell:               "Kill the active background shell.",
	CommandUnfocusBackgroundShell:            "Move focus from background shell to Gemini.",
	CommandUnfocusBackgroundShellList:        "Move focus from background shell list to Gemini.",
	CommandShowBackgroundShellUnfocusWarning: "Show warning when trying to move focus away from background shell.",

	CommandUpdateExtension: "Update the current extension if available.",
	CommandLinkExtension:   "Link the current extension to a local path.",

	CommandDumpFrame:      "Dump the current frame as a snapshot.",
	CommandStartRecording: "Start recording the session.",
	CommandStopRecording:  "Stop recording the session.",
}

// LoadedKeybinding 是 keybindings.json 里一条通过校验的条目。
type LoadedKeybinding struct {
	Command Command
	Negate  bool
	Key     string
}

// parseKeybindingsFile 校验 keybindings.json 的内容（对应 TS 的 zod schema）。
// 返回解析出的条目与校验错误文案。
func parseKeybindingsFile(parsed any, filePath string) ([]LoadedKeybinding, []string) {
	rawList, ok := parsed.([]any)
	if !ok {
		return nil, []string{fmt.Sprintf(`Keybindings file "%s" error at : Expected array, received %s`, filePath, jsTypeName(parsed))}
	}
	entries := make([]LoadedKeybinding, 0, len(rawList))
	var errors []string
	validCommands := func() map[string]struct{} {
		set := make(map[string]struct{}, len(allCommands))
		for _, command := range allCommands {
			set[string(command)] = struct{}{}
		}
		return set
	}()
	for index, rawEntry := range rawList {
		record, ok := rawEntry.(map[string]any)
		if !ok {
			errors = append(errors, fmt.Sprintf(`Keybindings file "%s" error at %d: Expected object, received %s`, filePath, index, jsTypeName(rawEntry)))
			continue
		}
		rawCommand, hasCommand := record["command"]
		commandText, commandIsString := rawCommand.(string)
		if !hasCommand || !commandIsString {
			errors = append(errors, fmt.Sprintf(`Keybindings file "%s" error at %d.command: Expected string, received %s`, filePath, index, jsTypeName(rawCommand)))
			continue
		}
		negate := strings.HasPrefix(commandText, "-")
		commandID := commandText
		if negate {
			commandID = commandText[1:]
		}
		if _, valid := validCommands[commandID]; !valid {
			errors = append(errors, fmt.Sprintf(`Keybindings file "%s" error at %d.command: Invalid command: "%s".`, filePath, index, commandText))
			continue
		}
		rawKey, hasKey := record["key"]
		keyText, keyIsString := rawKey.(string)
		if !hasKey || !keyIsString {
			errors = append(errors, fmt.Sprintf(`Keybindings file "%s" error at %d.key: Expected string, received %s`, filePath, index, jsTypeName(rawKey)))
			continue
		}
		entries = append(entries, LoadedKeybinding{Command: Command(commandID), Negate: negate, Key: keyText})
	}
	return entries, errors
}

func jsTypeName(value any) string {
	switch value.(type) {
	case nil:
		return "null"
	case string:
		return "string"
	case bool:
		return "boolean"
	case float64, int, int64:
		return "number"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	default:
		return "undefined"
	}
}

// LoadCustomKeybindings 从用户 keybindings.json 加载自定义键绑定，并与默认绑定合并。
func LoadCustomKeybindings() (KeyBindingConfig, []string, error) {
	errorsOut := []string{}
	config := DefaultKeyBindingConfig
	userKeybindingsPath := filepath.Join(util.GlobalDir(""), "keybindings.json")

	content, err := os.ReadFile(userKeybindingsPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || os.IsNotExist(err) {
			// File doesn't exist, use default bindings
			return config, errorsOut, nil
		}
		errorsOut = append(errorsOut, fmt.Sprintf(`Error reading keybindings file "%s": %v`, userKeybindingsPath, err))
		return config, errorsOut, nil
	}

	var parsed any
	if err := json.Unmarshal([]byte(stripJSONComments(string(content))), &parsed); err != nil {
		errorsOut = append(errorsOut, fmt.Sprintf(`Error reading keybindings file "%s": %v`, userKeybindingsPath, err))
		return config, errorsOut, nil
	}

	entries, parseErrors := parseKeybindingsFile(parsed, userKeybindingsPath)
	if len(parseErrors) > 0 {
		errorsOut = append(errorsOut, parseErrors...)
		return config, errorsOut, nil
	}

	config = KeyBindingConfig{}
	for command, bindings := range DefaultKeyBindingConfig {
		config[command] = append([]KeyBinding(nil), bindings...)
	}
	for _, entry := range entries {
		currentBindings := config[entry.Command]
		keyBinding, err := NewKeyBinding(entry.Key)
		if err != nil {
			prefix := ""
			if entry.Negate {
				prefix = "-"
			}
			errorsOut = append(errorsOut, fmt.Sprintf(`Invalid keybinding for command "%s%s": Error: %s`, prefix, entry.Command, err.Error()))
			continue
		}
		if entry.Negate {
			updated := make([]KeyBinding, 0, len(currentBindings))
			for _, binding := range currentBindings {
				if !binding.Equals(keyBinding) {
					updated = append(updated, binding)
				}
			}
			if len(updated) == len(currentBindings) {
				errorsOut = append(errorsOut, fmt.Sprintf(`Invalid keybinding for command "-%s": Error: cannot remove "%s" since it is not bound`, entry.Command, entry.Key))
				continue
			}
			config[entry.Command] = updated
		} else {
			// Add new binding (prepend so it's the primary one shown in UI)
			config[entry.Command] = append([]KeyBinding{keyBinding}, currentBindings...)
		}
	}
	return config, errorsOut, nil
}

// stripJSONComments 去掉 JSONC 注释与尾随逗号（对应 comment-json 的 parse）。
//
// shortcut: 仅支持 //、/* */ 注释与对象/数组尾随逗号，注释不进入字符串值之外的语义。
func stripJSONComments(input string) string {
	var out strings.Builder
	out.Grow(len(input))
	inString := false
	escaped := false
	i := 0
	for i < len(input) {
		c := input[i]
		if inString {
			out.WriteByte(c)
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
			i++
			continue
		}
		if c == '"' {
			inString = true
			out.WriteByte(c)
			i++
			continue
		}
		if c == '/' && i+1 < len(input) && input[i+1] == '/' {
			for i < len(input) && input[i] != '\n' {
				i++
			}
			continue
		}
		if c == '/' && i+1 < len(input) && input[i+1] == '*' {
			i += 2
			for i+1 < len(input) && !(input[i] == '*' && input[i+1] == '/') {
				i++
			}
			i += 2
			continue
		}
		out.WriteByte(c)
		i++
	}
	// 去尾随逗号：在字符串状态外删除 “, ]” 与 “, }” 中间逗号。
	cleaned := out.String()
	var result strings.Builder
	result.Grow(len(cleaned))
	inString, escaped = false, false
	for i := 0; i < len(cleaned); i++ {
		c := cleaned[i]
		if inString {
			result.WriteByte(c)
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
			continue
		}
		if c == '"' {
			inString = true
			result.WriteByte(c)
			continue
		}
		if c == ',' {
			j := i + 1
			for j < len(cleaned) && (cleaned[j] == ' ' || cleaned[j] == '\t' || cleaned[j] == '\n' || cleaned[j] == '\r') {
				j++
			}
			if j < len(cleaned) && (cleaned[j] == ']' || cleaned[j] == '}') {
				continue
			}
		}
		result.WriteByte(c)
	}
	return result.String()
}

// GetPlatformUndoBindings 返回平台默认的撤销绑定。
func GetPlatformUndoBindings(platform string) []KeyBinding {
	if platform == "win32" || platform == "windows" {
		return []KeyBinding{mustKeyBinding("ctrl+z"), mustKeyBinding("alt+z")}
	}
	if platform == "darwin" {
		return []KeyBinding{mustKeyBinding("cmd+z"), mustKeyBinding("alt+z")}
	}
	// Linux / WSL: Promote Alt+Z to avoid Windows interception,
	// but keep Ctrl+Z for smart bubbling.
	return []KeyBinding{
		mustKeyBinding("alt+z"),
		mustKeyBinding("cmd+z"),
		mustKeyBinding("ctrl+z"),
	}
}

// GetPlatformRedoBindings 返回平台默认的重做绑定（顺序各平台稳定）。
func GetPlatformRedoBindings(_ string) []KeyBinding {
	return []KeyBinding{
		mustKeyBinding("ctrl+shift+z"),
		mustKeyBinding("cmd+shift+z"),
		mustKeyBinding("alt+shift+z"),
	}
}
