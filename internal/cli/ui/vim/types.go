// composer 的 vim 层词汇：两种模式、待完成的按键序列，以及一条完成的序列映射到的缓冲区调用。
//
// The vocabulary of the composer's vim layer: two modes, the pending key
// sequence, and the buffer calls a completed sequence maps to.
//
// Nothing here imports React, ink or the text buffer. The buffer already
// carries the actions (`vim-buffer-actions.ts`); this module names them one
// level up so the key state machine can be exercised without a terminal.
//
// 来源：extensions/cli/src/ui/vim/types.ts
package vim

// VimMode 是 composer 的 vim 模式。
type VimMode string

const (
	VimModeInsert VimMode = "insert"
	VimModeNormal VimMode = "normal"
)

// VimOperator 是 `d{cursor}`、`c{cursor}`、`y{cursor}` 的算子部分。
type VimOperator string

const (
	VimOperatorDelete VimOperator = "d"
	VimOperatorChange VimOperator = "c"
	VimOperatorYank   VimOperator = "y"
)

// VimFindKind：`f`/`t` 向后找、`F`/`T` 向前找；`t`/`T` 停在字符前一格。
type VimFindKind string

const (
	VimFindForward      VimFindKind = "f"
	VimFindTillForward  VimFindKind = "t"
	VimFindBackward     VimFindKind = "F"
	VimFindTillBackward VimFindKind = "T"
)

// VimCommandState 是算子之后还要再读一键的中间状态（对应 TS 的判别联合）。
// Type 取值与 TS 一致：idle / count / operator / operatorCount / operatorFind /
// operatorG / find / g / replace。
type VimCommandState struct {
	Type   string
	Op     VimOperator
	Count  int
	Digits string
	Find   VimFindKind
}

// VimState 是当前模式与待完成命令。
type VimState struct {
	Mode    VimMode
	Command VimCommandState
}

// VimLastFind 是上一次 `f`/`t`，供 `;` 与 `,` 重放。
type VimLastFind struct {
	Find VimFindKind
	Char string
}

// VimPersistentState 跨命令存活的状态：无名寄存器已在 text buffer 里，
// 这里只需要 `.` 与 `;`/`,` 用到的两份。
type VimPersistentState struct {
	// LastChange 是上一次改动（`.`)重放的缓冲区调用；无改动时为 nil。
	LastChange []VimCommand
	LastFind   *VimLastFind
}

// VimCommand 是一次缓冲区调用；每个 Type 恰好对应一个 VimBuffer 方法，
// 所以 ApplyVimCommands 是一张表，transition 也可以只比较这些值。
// Type 取值与 TS 的判别字段完全一致。
type VimCommand struct {
	Type      string
	Count     int
	Line      int
	Direction string // "forward" | "backward"
	Char      string
	Till      bool
	Movement  string // "h" | "j" | "k" | "l"
}

// VimKey 是 composer 按键解析器交过来的键形态；结构上可赋值为
// KeypressContext 的 Key。
type VimKey struct {
	Name       string
	Sequence   string
	Ctrl       bool
	Alt        bool
	Shift      bool
	Insertable bool
}

// IdleCommand 是 `{ type: "idle" }`。
var IdleCommand = VimCommandState{Type: "idle"}

// InitialVimState 是初始状态：insert 模式。
var InitialVimState = VimState{Mode: VimModeInsert, Command: IdleCommand}

// InitialVimPersistentState 是空的持久状态。
var InitialVimPersistentState = VimPersistentState{}
