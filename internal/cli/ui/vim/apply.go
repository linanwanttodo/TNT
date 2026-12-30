// 按顺序执行 vim 按键序列产生的缓冲区调用。
//
// Runs the buffer calls a vim key sequence produced, in order.
//
// The transition layer names the work; this is the only place that knows which
// `TextBuffer` method carries it. Every method here already existed on the
// buffer (ported from gemini-cli) except the three added for `J`, `>` and `<`.
//
// Go 侧以 VimBuffer 接口收窄依赖：internal/cli/ui/components 的 TextBuffer
// 之后落盘时实现这些方法即可，也避免 vim 子包反向依赖包。
//
// 来源：extensions/cli/src/ui/vim/apply.ts
package vim

// VimBuffer 是 applyVimCommands 需要的缓冲区动作集，对应 TS 中
// TextBuffer 的 vim* 方法。
type VimBuffer interface {
	VimMoveLeft(count int)
	VimMoveRight(count int)
	VimMoveUp(count int)
	VimMoveDown(count int)
	VimMoveWordForward(count int)
	VimMoveWordBackward(count int)
	VimMoveWordEnd(count int)
	VimMoveBigWordForward(count int)
	VimMoveBigWordBackward(count int)
	VimMoveBigWordEnd(count int)
	VimMoveToLineStart()
	VimMoveToFirstNonWhitespace()
	VimMoveToLineEnd()
	VimMoveToFirstLine()
	VimMoveToLastLine()
	VimMoveToLine(line int)
	VimFindCharForward(char string, count int, till bool)
	VimFindCharBackward(char string, count int, till bool)
	VimDeleteChar(count int)
	VimDeleteCharBefore(count int)
	VimToggleCase(count int)
	VimReplaceChar(char string, count int)
	VimJoinLines(count int)
	VimIndentLines(count int)
	VimDedentLines(count int)
	VimDeleteWordForward(count int)
	VimDeleteWordBackward(count int)
	VimDeleteWordEnd(count int)
	VimDeleteBigWordForward(count int)
	VimDeleteBigWordBackward(count int)
	VimDeleteBigWordEnd(count int)
	VimDeleteLine(count int)
	VimDeleteToEndOfLine(count int)
	VimDeleteToStartOfLine()
	VimDeleteToFirstNonWhitespace()
	VimDeleteToFirstLine(count int)
	VimDeleteToLastLine(count int)
	VimDeleteToCharForward(char string, count int, till bool)
	VimDeleteToCharBackward(char string, count int, till bool)
	VimChangeWordForward(count int)
	VimChangeWordBackward(count int)
	VimChangeWordEnd(count int)
	VimChangeBigWordForward(count int)
	VimChangeBigWordBackward(count int)
	VimChangeBigWordEnd(count int)
	VimChangeLine(count int)
	VimChangeToEndOfLine(count int)
	VimChangeToStartOfLine()
	VimChangeToFirstNonWhitespace()
	VimChangeMovement(movement string, count int)
	VimYankLine(count int)
	VimYankWordForward(count int)
	VimYankBigWordForward(count int)
	VimYankWordEnd(count int)
	VimYankBigWordEnd(count int)
	VimYankToEndOfLine(count int)
	VimPasteAfter(count int)
	VimPasteBefore(count int)
	VimInsertAtCursor()
	VimAppendAtCursor()
	VimAppendAtLineEnd()
	VimInsertAtLineStart()
	VimOpenLineBelow()
	VimOpenLineAbove()
	VimEscapeInsertMode()
	Undo()
}

// applierTable 是一张表而非 switch：每条命令一行，编译器仍会拒绝没有实现的命令成员。
var applierTable = map[string]func(buffer VimBuffer, command VimCommand){
	"moveLeft":                 func(b VimBuffer, c VimCommand) { b.VimMoveLeft(c.Count) },
	"moveRight":                func(b VimBuffer, c VimCommand) { b.VimMoveRight(c.Count) },
	"moveUp":                   func(b VimBuffer, c VimCommand) { b.VimMoveUp(c.Count) },
	"moveDown":                 func(b VimBuffer, c VimCommand) { b.VimMoveDown(c.Count) },
	"moveWordForward":          func(b VimBuffer, c VimCommand) { b.VimMoveWordForward(c.Count) },
	"moveWordBackward":         func(b VimBuffer, c VimCommand) { b.VimMoveWordBackward(c.Count) },
	"moveWordEnd":              func(b VimBuffer, c VimCommand) { b.VimMoveWordEnd(c.Count) },
	"moveBigWordForward":       func(b VimBuffer, c VimCommand) { b.VimMoveBigWordForward(c.Count) },
	"moveBigWordBackward":      func(b VimBuffer, c VimCommand) { b.VimMoveBigWordBackward(c.Count) },
	"moveBigWordEnd":           func(b VimBuffer, c VimCommand) { b.VimMoveBigWordEnd(c.Count) },
	"moveToLineStart":          func(b VimBuffer, c VimCommand) { b.VimMoveToLineStart() },
	"moveToFirstNonWhitespace": func(b VimBuffer, c VimCommand) { b.VimMoveToFirstNonWhitespace() },
	"moveToLineEnd":            func(b VimBuffer, c VimCommand) { b.VimMoveToLineEnd() },
	"moveToFirstLine":          func(b VimBuffer, c VimCommand) { b.VimMoveToFirstLine() },
	"moveToLastLine":           func(b VimBuffer, c VimCommand) { b.VimMoveToLastLine() },
	"moveToLine":               func(b VimBuffer, c VimCommand) { b.VimMoveToLine(c.Line) },
	"findChar": func(b VimBuffer, c VimCommand) {
		if c.Direction == "forward" {
			b.VimFindCharForward(c.Char, c.Count, c.Till)
		} else {
			b.VimFindCharBackward(c.Char, c.Count, c.Till)
		}
	},
	"deleteChar":                 func(b VimBuffer, c VimCommand) { b.VimDeleteChar(c.Count) },
	"deleteCharBefore":           func(b VimBuffer, c VimCommand) { b.VimDeleteCharBefore(c.Count) },
	"toggleCase":                 func(b VimBuffer, c VimCommand) { b.VimToggleCase(c.Count) },
	"replaceChar":                func(b VimBuffer, c VimCommand) { b.VimReplaceChar(c.Char, c.Count) },
	"joinLines":                  func(b VimBuffer, c VimCommand) { b.VimJoinLines(c.Count) },
	"indentLines":                func(b VimBuffer, c VimCommand) { b.VimIndentLines(c.Count) },
	"dedentLines":                func(b VimBuffer, c VimCommand) { b.VimDedentLines(c.Count) },
	"deleteWordForward":          func(b VimBuffer, c VimCommand) { b.VimDeleteWordForward(c.Count) },
	"deleteWordBackward":         func(b VimBuffer, c VimCommand) { b.VimDeleteWordBackward(c.Count) },
	"deleteWordEnd":              func(b VimBuffer, c VimCommand) { b.VimDeleteWordEnd(c.Count) },
	"deleteBigWordForward":       func(b VimBuffer, c VimCommand) { b.VimDeleteBigWordForward(c.Count) },
	"deleteBigWordBackward":      func(b VimBuffer, c VimCommand) { b.VimDeleteBigWordBackward(c.Count) },
	"deleteBigWordEnd":           func(b VimBuffer, c VimCommand) { b.VimDeleteBigWordEnd(c.Count) },
	"deleteLine":                 func(b VimBuffer, c VimCommand) { b.VimDeleteLine(c.Count) },
	"deleteToEndOfLine":          func(b VimBuffer, c VimCommand) { b.VimDeleteToEndOfLine(c.Count) },
	"deleteToStartOfLine":        func(b VimBuffer, c VimCommand) { b.VimDeleteToStartOfLine() },
	"deleteToFirstNonWhitespace": func(b VimBuffer, c VimCommand) { b.VimDeleteToFirstNonWhitespace() },
	"deleteToFirstLine":          func(b VimBuffer, c VimCommand) { b.VimDeleteToFirstLine(c.Count) },
	"deleteToLastLine":           func(b VimBuffer, c VimCommand) { b.VimDeleteToLastLine(c.Count) },
	"deleteToChar": func(b VimBuffer, c VimCommand) {
		if c.Direction == "forward" {
			b.VimDeleteToCharForward(c.Char, c.Count, c.Till)
		} else {
			b.VimDeleteToCharBackward(c.Char, c.Count, c.Till)
		}
	},
	"changeWordForward":          func(b VimBuffer, c VimCommand) { b.VimChangeWordForward(c.Count) },
	"changeWordBackward":         func(b VimBuffer, c VimCommand) { b.VimChangeWordBackward(c.Count) },
	"changeWordEnd":              func(b VimBuffer, c VimCommand) { b.VimChangeWordEnd(c.Count) },
	"changeBigWordForward":       func(b VimBuffer, c VimCommand) { b.VimChangeBigWordForward(c.Count) },
	"changeBigWordBackward":      func(b VimBuffer, c VimCommand) { b.VimChangeBigWordBackward(c.Count) },
	"changeBigWordEnd":           func(b VimBuffer, c VimCommand) { b.VimChangeBigWordEnd(c.Count) },
	"changeLine":                 func(b VimBuffer, c VimCommand) { b.VimChangeLine(c.Count) },
	"changeToEndOfLine":          func(b VimBuffer, c VimCommand) { b.VimChangeToEndOfLine(c.Count) },
	"changeToStartOfLine":        func(b VimBuffer, c VimCommand) { b.VimChangeToStartOfLine() },
	"changeToFirstNonWhitespace": func(b VimBuffer, c VimCommand) { b.VimChangeToFirstNonWhitespace() },
	"changeMovement":             func(b VimBuffer, c VimCommand) { b.VimChangeMovement(c.Movement, c.Count) },
	"yankLine":                   func(b VimBuffer, c VimCommand) { b.VimYankLine(c.Count) },
	"yankWordForward":            func(b VimBuffer, c VimCommand) { b.VimYankWordForward(c.Count) },
	"yankBigWordForward":         func(b VimBuffer, c VimCommand) { b.VimYankBigWordForward(c.Count) },
	"yankWordEnd":                func(b VimBuffer, c VimCommand) { b.VimYankWordEnd(c.Count) },
	"yankBigWordEnd":             func(b VimBuffer, c VimCommand) { b.VimYankBigWordEnd(c.Count) },
	"yankToEndOfLine":            func(b VimBuffer, c VimCommand) { b.VimYankToEndOfLine(c.Count) },
	"pasteAfter":                 func(b VimBuffer, c VimCommand) { b.VimPasteAfter(c.Count) },
	"pasteBefore":                func(b VimBuffer, c VimCommand) { b.VimPasteBefore(c.Count) },
	"insertAtCursor":             func(b VimBuffer, c VimCommand) { b.VimInsertAtCursor() },
	"appendAtCursor":             func(b VimBuffer, c VimCommand) { b.VimAppendAtCursor() },
	"appendAtLineEnd":            func(b VimBuffer, c VimCommand) { b.VimAppendAtLineEnd() },
	"insertAtLineStart":          func(b VimBuffer, c VimCommand) { b.VimInsertAtLineStart() },
	"openLineBelow":              func(b VimBuffer, c VimCommand) { b.VimOpenLineBelow() },
	"openLineAbove":              func(b VimBuffer, c VimCommand) { b.VimOpenLineAbove() },
	"escapeInsertMode":           func(b VimBuffer, c VimCommand) { b.VimEscapeInsertMode() },
	"undo":                       func(b VimBuffer, c VimCommand) { b.Undo() },
}

// ApplyVimCommand 执行一条缓冲区调用；表按判别字段索引，未知 Type 直接忽略。
func ApplyVimCommand(buffer VimBuffer, command VimCommand) {
	if applier, ok := applierTable[command.Type]; ok {
		applier(buffer, command)
	}
}

// ApplyVimCommands 按顺序执行多条缓冲区调用。
func ApplyVimCommands(buffer VimBuffer, commands []VimCommand) {
	for _, command := range commands {
		ApplyVimCommand(buffer, command)
	}
}
