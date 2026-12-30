// composer 的 vim 按键状态机：一键进，它代表的缓冲区调用出。
//
// The composer's vim key state machine: one key in, the buffer calls it means
// out. Pure by construction - no React, no ink, no text buffer - so every rule
// below is testable as a table of (state, key) -> (state, commands).
//
// Insert mode answers nothing but Escape, which is what keeps typing byte for
// byte identical to a composer without vim (PRODUCT.md: input handling
// preserves IME and slash-command behaviour).
//
// 来源：extensions/cli/src/ui/vim/transition.ts
package vim

// VimTransitionResult 是一次按键的转移结果。
type VimTransitionResult struct {
	State      VimState
	Persistent VimPersistentState
	// Commands 是按顺序执行的缓冲区工作。
	Commands []VimCommand
	// Handled 表示 composer 必须把这一键视为已消费。
	Handled bool
}

var (
	normalIdleState = VimState{Mode: VimModeNormal, Command: IdleCommand}
	insertModeState = VimState{Mode: VimModeInsert, Command: IdleCommand}
)

func normalState(command VimCommandState) VimState {
	return VimState{Mode: VimModeNormal, Command: command}
}

func result(state VimState, persistent VimPersistentState, commands []VimCommand, handled bool) VimTransitionResult {
	if commands == nil {
		commands = []VimCommand{}
	}
	return VimTransitionResult{State: state, Persistent: persistent, Commands: commands, Handled: handled}
}

// emit 是产生缓冲区工作的 normal 空闲态。
func emit(commands []VimCommand, persistent VimPersistentState) VimTransitionResult {
	return result(normalIdleState, persistent, commands, true)
}

// change 是会改写缓冲区的 normal 命令，`.` 可以重放它。yank 不算改动（vim 的 `.` 也不重放 yank）。
//
// A change that leaves the composer in insert mode drops the recorded change
// instead of keeping it: `.` cannot retype what was typed, and repeating the
// deletion alone would eat text the reader expected to see inserted.
func change(commands []VimCommand, persistent VimPersistentState, mode VimMode) VimTransitionResult {
	state := normalIdleState
	if mode == "" {
		mode = VimModeNormal
	}
	if mode == VimModeInsert {
		state = insertModeState
	}
	next := persistent
	if mode == VimModeInsert {
		next.LastChange = nil
	} else {
		next.LastChange = append([]VimCommand{}, commands...)
	}
	return VimTransitionResult{State: state, Persistent: next, Commands: commands, Handled: true}
}

// changeNormal 是 change(..., "normal") 的简写。
func changeNormal(commands []VimCommand, persistent VimPersistentState) VimTransitionResult {
	return change(commands, persistent, VimModeNormal)
}

func pendingWith(command VimCommandState, persistent VimPersistentState) VimTransitionResult {
	return result(normalState(command), persistent, []VimCommand{}, true)
}

// ignore 是 vim 认领但忽略的一键，等同未知 normal 命令的行为。
func ignore(persistent VimPersistentState) VimTransitionResult {
	return result(normalIdleState, persistent, []VimCommand{}, true)
}

func isDigit(ch string) bool {
	return len(ch) == 1 && ch[0] >= '0' && ch[0] <= '9'
}

func isFindKey(ch string) bool {
	return ch == "f" || ch == "F" || ch == "t" || ch == "T"
}

// commandChar 返回一次按键里的单个可打印 ASCII 字符。组合序列、粘贴突发或听写字符永远不是命令。
func commandChar(key VimKey) (string, bool) {
	if key.Name == "paste" {
		return "", false
	}
	if !key.Insertable || key.Ctrl || key.Alt {
		return "", false
	}
	runes := []rune(key.Sequence)
	if len(runes) != 1 {
		return "", false
	}
	code := runes[0]
	if code >= 0x20 && code <= 0x7e {
		return string(code), true
	}
	return "", false
}

func reverseFind(find VimFindKind) VimFindKind {
	switch find {
	case VimFindForward:
		return VimFindBackward
	case VimFindBackward:
		return VimFindForward
	case VimFindTillForward:
		return VimFindTillBackward
	default:
		return VimFindTillForward
	}
}

func findCommand(find VimFindKind, char string, count int) VimCommand {
	direction := "backward"
	if find == VimFindForward || find == VimFindTillForward {
		direction = "forward"
	}
	return VimCommand{
		Type:      "findChar",
		Direction: direction,
		Char:      char,
		Count:     count,
		Till:      find == VimFindTillForward || find == VimFindTillBackward,
	}
}

func operatorMotion(op VimOperator, ch string, count int) (VimCommand, bool) {
	if op == VimOperatorDelete {
		switch ch {
		case "w":
			return VimCommand{Type: "deleteWordForward", Count: count}, true
		case "W":
			return VimCommand{Type: "deleteBigWordForward", Count: count}, true
		case "b":
			return VimCommand{Type: "deleteWordBackward", Count: count}, true
		case "B":
			return VimCommand{Type: "deleteBigWordBackward", Count: count}, true
		case "e":
			return VimCommand{Type: "deleteWordEnd", Count: count}, true
		case "E":
			return VimCommand{Type: "deleteBigWordEnd", Count: count}, true
		case "$":
			return VimCommand{Type: "deleteToEndOfLine", Count: count}, true
		case "0":
			return VimCommand{Type: "deleteToStartOfLine"}, true
		case "^":
			return VimCommand{Type: "deleteToFirstNonWhitespace"}, true
		default:
			return VimCommand{}, false
		}
	}
	if op == VimOperatorChange {
		switch ch {
		case "w":
			return VimCommand{Type: "changeWordForward", Count: count}, true
		case "W":
			return VimCommand{Type: "changeBigWordForward", Count: count}, true
		case "b":
			return VimCommand{Type: "changeWordBackward", Count: count}, true
		case "B":
			return VimCommand{Type: "changeBigWordBackward", Count: count}, true
		case "e":
			return VimCommand{Type: "changeWordEnd", Count: count}, true
		case "E":
			return VimCommand{Type: "changeBigWordEnd", Count: count}, true
		case "$":
			return VimCommand{Type: "changeToEndOfLine", Count: count}, true
		case "0":
			return VimCommand{Type: "changeToStartOfLine"}, true
		case "^":
			return VimCommand{Type: "changeToFirstNonWhitespace"}, true
		case "h", "j", "k", "l":
			return VimCommand{Type: "changeMovement", Movement: ch, Count: count}, true
		default:
			return VimCommand{}, false
		}
	}
	switch ch {
	case "w":
		return VimCommand{Type: "yankWordForward", Count: count}, true
	case "W":
		return VimCommand{Type: "yankBigWordForward", Count: count}, true
	case "e":
		return VimCommand{Type: "yankWordEnd", Count: count}, true
	case "E":
		return VimCommand{Type: "yankBigWordEnd", Count: count}, true
	case "$":
		return VimCommand{Type: "yankToEndOfLine", Count: count}, true
	default:
		return VimCommand{}, false
	}
}

// motionCommand 是移动与跳转；不是这些键时返回 ok=false，让下面的分组依次尝试。
func motionCommand(count int, ch string, persistent VimPersistentState) (VimTransitionResult, bool) {
	switch ch {
	case "h":
		return emit([]VimCommand{{Type: "moveLeft", Count: count}}, persistent), true
	case "l":
		return emit([]VimCommand{{Type: "moveRight", Count: count}}, persistent), true
	case "j":
		return emit([]VimCommand{{Type: "moveDown", Count: count}}, persistent), true
	case "k":
		return emit([]VimCommand{{Type: "moveUp", Count: count}}, persistent), true
	case "w":
		return emit([]VimCommand{{Type: "moveWordForward", Count: count}}, persistent), true
	case "b":
		return emit([]VimCommand{{Type: "moveWordBackward", Count: count}}, persistent), true
	case "e":
		return emit([]VimCommand{{Type: "moveWordEnd", Count: count}}, persistent), true
	case "W":
		return emit([]VimCommand{{Type: "moveBigWordForward", Count: count}}, persistent), true
	case "B":
		return emit([]VimCommand{{Type: "moveBigWordBackward", Count: count}}, persistent), true
	case "E":
		return emit([]VimCommand{{Type: "moveBigWordEnd", Count: count}}, persistent), true
	case "0":
		return emit([]VimCommand{{Type: "moveToLineStart"}}, persistent), true
	case "^":
		return emit([]VimCommand{{Type: "moveToFirstNonWhitespace"}}, persistent), true
	case "$":
		return emit([]VimCommand{{Type: "moveToLineEnd"}}, persistent), true
	case "G":
		if count > 1 {
			return emit([]VimCommand{{Type: "moveToLine", Line: count}}, persistent), true
		}
		return emit([]VimCommand{{Type: "moveToLastLine"}}, persistent), true
	case "g":
		return pendingWith(VimCommandState{Type: "g", Count: count}, persistent), true
	default:
		return VimTransitionResult{}, false
	}
}

// insertCommand 是进入 insert 模式的六种方式。
func insertCommand(ch string, persistent VimPersistentState) (VimTransitionResult, bool) {
	var command string
	switch ch {
	case "i":
		command = "insertAtCursor"
	case "a":
		command = "appendAtCursor"
	case "A":
		command = "appendAtLineEnd"
	case "I":
		command = "insertAtLineStart"
	case "o":
		command = "openLineBelow"
	case "O":
		command = "openLineAbove"
	default:
		return VimTransitionResult{}, false
	}
	return result(insertModeState, persistent, []VimCommand{{Type: command}}, true), true
}

// editCommand 是按键本身即完成的编辑，以及两个无历史的撤销。
func editCommand(count int, ch string, persistent VimPersistentState) (VimTransitionResult, bool) {
	switch ch {
	case "x":
		return changeNormal([]VimCommand{{Type: "deleteChar", Count: count}}, persistent), true
	case "X":
		return changeNormal([]VimCommand{{Type: "deleteCharBefore", Count: count}}, persistent), true
	case "~":
		return changeNormal([]VimCommand{{Type: "toggleCase", Count: count}}, persistent), true
	case "p":
		return changeNormal([]VimCommand{{Type: "pasteAfter", Count: count}}, persistent), true
	case "P":
		return changeNormal([]VimCommand{{Type: "pasteBefore", Count: count}}, persistent), true
	case "J":
		return changeNormal([]VimCommand{{Type: "joinLines", Count: count}}, persistent), true
	case ">":
		return changeNormal([]VimCommand{{Type: "indentLines", Count: count}}, persistent), true
	case "<":
		return changeNormal([]VimCommand{{Type: "dedentLines", Count: count}}, persistent), true
	case "u":
		return emit([]VimCommand{{Type: "undo"}}, persistent), true
	default:
		return VimTransitionResult{}, false
	}
}

// pendingCommand 是需要再读一键的键，以及两个历史重放。
func pendingCommand(count int, ch string, persistent VimPersistentState) (VimTransitionResult, bool) {
	switch ch {
	case "r":
		return pendingWith(VimCommandState{Type: "replace", Count: count}, persistent), true
	case "d", "c", "y":
		return pendingWith(VimCommandState{Type: "operator", Op: VimOperator(ch), Count: count}, persistent), true
	case ".":
		if len(persistent.LastChange) > 0 {
			return emit(append([]VimCommand{}, persistent.LastChange...), persistent), true
		}
		return ignore(persistent), true
	case ";", ",":
		if persistent.LastFind == nil {
			return ignore(persistent), true
		}
		find := persistent.LastFind.Find
		if ch == "," {
			find = reverseFind(find)
		}
		return emit([]VimCommand{findCommand(find, persistent.LastFind.Char, count)}, persistent), true
	default:
		if isFindKey(ch) {
			return pendingWith(VimCommandState{Type: "find", Find: VimFindKind(ch), Count: count}, persistent), true
		}
		return VimTransitionResult{}, false
	}
}

// startCommand 是完整的一条 normal 命令（无待完成的算子）。
func startCommand(count int, ch string, persistent VimPersistentState) VimTransitionResult {
	if next, ok := motionCommand(count, ch, persistent); ok {
		return next
	}
	if next, ok := insertCommand(ch, persistent); ok {
		return next
	}
	if next, ok := editCommand(count, ch, persistent); ok {
		return next
	}
	if next, ok := pendingCommand(count, ch, persistent); ok {
		return next
	}
	// 未绑定的 normal 键被吞掉而不是输入：normal 模式下的 `/` 不能写进提示词开面板。
	return ignore(persistent)
}

func operatorKey(op VimOperator, count int, ch string, persistent VimPersistentState) VimTransitionResult {
	if ch == string(op) {
		if op == VimOperatorDelete {
			return changeNormal([]VimCommand{{Type: "deleteLine", Count: count}}, persistent)
		}
		if op == VimOperatorChange {
			return change([]VimCommand{{Type: "changeLine", Count: count}}, persistent, VimModeInsert)
		}
		return emit([]VimCommand{{Type: "yankLine", Count: count}}, persistent)
	}

	if isFindKey(ch) {
		return pendingWith(VimCommandState{Type: "operatorFind", Op: op, Count: count, Find: VimFindKind(ch)}, persistent)
	}

	if ch == "g" {
		return pendingWith(VimCommandState{Type: "operatorG", Op: op, Count: count}, persistent)
	}

	// `dG` / `cG` / `yG`：缓冲区只实现了 delete 一侧。
	if ch == "G" && op == VimOperatorDelete {
		lineCount := 0
		if count > 1 {
			lineCount = count
		}
		return changeNormal([]VimCommand{{Type: "deleteToLastLine", Count: lineCount}}, persistent)
	}

	motion, ok := operatorMotion(op, ch, count)
	if !ok {
		return ignore(persistent)
	}
	if op == VimOperatorYank {
		return emit([]VimCommand{motion}, persistent)
	}
	mode := VimModeNormal
	if op == VimOperatorChange {
		mode = VimModeInsert
	}
	return change([]VimCommand{motion}, persistent, mode)
}

// countOrIdleKey 是 `{count}` 之后的一键，无待完成算子。
func countOrIdleKey(command VimCommandState, ch string, persistent VimPersistentState) VimTransitionResult {
	digits := ""
	if command.Type == "count" {
		digits = command.Digits
	}
	if isDigit(ch) && (ch != "0" || digits != "") {
		return pendingWith(VimCommandState{Type: "count", Digits: digits + ch}, persistent)
	}
	count := 1
	if digits != "" {
		count = parseInt(digits)
	}
	return startCommand(count, ch, persistent)
}

// operatorCountKey 是等待移动的待完成算子及其自己的 count。
func operatorCountKey(command VimCommandState, ch string, persistent VimPersistentState) VimTransitionResult {
	digits := ""
	if command.Type == "operatorCount" {
		digits = command.Digits
	}
	if isDigit(ch) && (ch != "0" || digits != "") {
		return pendingWith(VimCommandState{Type: "operatorCount", Op: command.Op, Count: command.Count, Digits: digits + ch}, persistent)
	}
	multiplier := 1
	if digits != "" {
		multiplier = parseInt(digits)
	}
	return operatorKey(command.Op, command.Count*multiplier, ch, persistent)
}

// operatorFindKey 是 `df`、`dt`、`dF`、`dT` 后面的那个字符。
func operatorFindKey(command VimCommandState, ch string, persistent VimPersistentState) VimTransitionResult {
	direction := "backward"
	if command.Find == VimFindForward || command.Find == VimFindTillForward {
		direction = "forward"
	}
	till := command.Find == VimFindTillForward || command.Find == VimFindTillBackward
	next := persistent
	next.LastFind = &VimLastFind{Find: command.Find, Char: ch}
	// 缓冲区的寄存器模型不支持 yank 到某个字符。
	if command.Op == VimOperatorYank {
		return ignore(next)
	}
	mode := VimModeNormal
	if command.Op == VimOperatorChange {
		mode = VimModeInsert
	}
	return change([]VimCommand{{
		Type:      "deleteToChar",
		Direction: direction,
		Char:      ch,
		Count:     command.Count,
		Till:      till,
	}}, next, mode)
}

// pendingCharKey 是等待字符的 count、算子、`f` 或 `r` 后面的那一键。
func pendingCharKey(command VimCommandState, ch string, persistent VimPersistentState) VimTransitionResult {
	if command.Type == "replace" {
		return changeNormal([]VimCommand{{Type: "replaceChar", Char: ch, Count: command.Count}}, persistent)
	}
	next := persistent
	next.LastFind = &VimLastFind{Find: command.Find, Char: ch}
	return emit([]VimCommand{findCommand(command.Find, ch, command.Count)}, next)
}

// ggKey 是 `gg`、`dgg`、`2gg` 的第二键。
func ggKey(command VimCommandState, ch string, persistent VimPersistentState) VimTransitionResult {
	if ch != "g" {
		return ignore(persistent)
	}
	if command.Type == "g" {
		if command.Count > 1 {
			return emit([]VimCommand{{Type: "moveToLine", Line: command.Count}}, persistent)
		}
		return emit([]VimCommand{{Type: "moveToFirstLine"}}, persistent)
	}
	if command.Op != VimOperatorDelete {
		return ignore(persistent)
	}
	count := 0
	if command.Count > 1 {
		count = command.Count
	}
	return changeNormal([]VimCommand{{Type: "deleteToFirstLine", Count: count}}, persistent)
}

func transitionNormal(state VimState, persistent VimPersistentState, key VimKey) VimTransitionResult {
	if key.Name == "escape" {
		// normal 模式下的 Escape 是空操作：丢弃半截命令，也不落到 composer 自己的 escape 处理。
		return ignore(persistent)
	}

	ch, ok := commandChar(key)
	if !ok {
		// 方向键、Enter、Tab、Home 等保留原有按键。终端整段送达的文本（IME 提交、括号粘贴）
		// 被插入而不是被当成命令，这也是 normal 模式下输入 CJK 字符能存活的原因。
		if key.Insertable && !key.Ctrl && !key.Alt {
			return result(insertModeState, persistent, []VimCommand{}, false)
		}
		return result(state, persistent, []VimCommand{}, false)
	}

	command := state.Command
	switch command.Type {
	case "idle", "count":
		return countOrIdleKey(command, ch, persistent)
	case "operator", "operatorCount":
		return operatorCountKey(command, ch, persistent)
	case "operatorFind":
		return operatorFindKey(command, ch, persistent)
	case "operatorG", "g":
		return ggKey(command, ch, persistent)
	case "find", "replace":
		return pendingCharKey(command, ch, persistent)
	}
	return result(state, persistent, []VimCommand{}, false)
}

// TransitionVim 读一键与 vim 状态。insert 模式只应答 Escape；其余情况原样返回
// Handled=false，让 composer 自己的按键路径保留 vim 打开前的那一键。
func TransitionVim(state VimState, persistent VimPersistentState, key VimKey) VimTransitionResult {
	if key.Ctrl || key.Alt {
		return result(state, persistent, []VimCommand{}, false)
	}

	if state.Mode == VimModeInsert {
		if key.Name != "escape" {
			return result(state, persistent, []VimCommand{}, false)
		}
		return result(normalIdleState, persistent, []VimCommand{{Type: "escapeInsertMode"}}, true)
	}

	return transitionNormal(state, persistent, key)
}

// parseInt 与 JS 的 parseInt(s, 10) 一致：十进制正整数（数字串由调用方保证）。
func parseInt(digits string) int {
	value := 0
	for i := 0; i < len(digits); i++ {
		ch := digits[i]
		if ch < '0' || ch > '9' {
			break
		}
		value = value*10 + int(ch-'0')
	}
	return value
}
