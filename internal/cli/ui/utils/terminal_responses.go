// 与按键一起到达 stdin 的终端回复（OSC 颜色、DCS/DECRQSS、XTVERSION 等）。
//
// Ink 没有 OSC/DCS 解析器：它按 ESC 切分输入并去掉开头的转义符，
// 于是终端的 OSC 颜色回答会以 "]11;rgb:0000/0000/0000\" 这样的可打印文本
// 到达 useInput。自动主题探测在 Ink 接管 stdin 之前运行，但迟到或重复的回答
// 仍不能进到输入框。这些匹配器只接受完整的回复形状，普通输入（单独的 "]"、"[" 或 "P"）永不命中。
// 来源：extensions/cli/src/ui/utils/terminalResponses.ts
package utils

import (
	"regexp"
	"strings"
	"time"
)

// Ink 会剥掉 ST 终止符（ESC\）里的 ESC，只剩反斜杠。
var (
	oscColorReplyRe              = regexp.MustCompile(`^\x1b?\](?:1[01]|4(?:;\d+)?);rgb:[0-9a-fA-F]{1,4}(?:\/[0-9a-fA-F]{1,4}){2}(?:\x1b?\\|\x07)$`)
	escStrippedOscReplyRe        = regexp.MustCompile(`^\](?:1[01]|4(?:;\d+)?);rgb:[0-9a-fA-F]{1,4}(?:\/[0-9a-fA-F]{1,4}){2}\\$`)
	dcsReplyRe                   = regexp.MustCompile(`^P(?:\d+\$r|[>|])[^\x1b\x07]*(?:\x1b?\\|\x07)$`)
	rawDcsReplyRe                = regexp.MustCompile(`^\x1bP(?:\d+\$r|[>|])[^\x1b\x07]*(?:\x1b?\\|\x07)$`)
	oscReplyPayloadRe            = regexp.MustCompile(`^(?:1[01]|4(?:;\d+)?);rgb:[0-9a-fA-F]{1,4}(?:\/[0-9a-fA-F]{1,4}){2}(?:\x1b?\\|\x07)$`)
	oscReplyPayloadWithoutTermRe = regexp.MustCompile(`^(?:1[01]|4(?:;\d+)?);rgb:[0-9a-fA-F]{1,4}(?:\/[0-9a-fA-F]{1,4}){2}$`)
	dcsReplyPayloadRe            = regexp.MustCompile(`^(?:\d+\$r|[>|])[^\x1b\x07]*(?:\x1b?\\|\x07)$`)
	oscReplyStartRe              = regexp.MustCompile(`^\x1b?\](?:1[01]|4(?:;\d+)?);rgb:[0-9a-fA-F]{1,4}(?:\/[0-9a-fA-F]{1,4}){2}$`)
	oscReplyFirstEventRe         = regexp.MustCompile(`^\x1b\]$`)
)

// IsTerminalResponseSequence 报告 input 是否是应被丢弃的完整 OSC 颜色回复或 DCS 回复。
func IsTerminalResponseSequence(input string) bool {
	return oscColorReplyRe.MatchString(input) ||
		escStrippedOscReplyRe.MatchString(input) ||
		dcsReplyRe.MatchString(input) ||
		rawDcsReplyRe.MatchString(input)
}

// FilteredInput 是过滤一个 Ink 输入事件的结果。
type FilteredInput struct {
	// Flush 是需要在处理当前输入前插入的字面文本（例如被 hold 的前缀）。
	Flush string
	// Kind 为 "text"（继续正常处理）、"drop" 或 "hold"。
	Kind string
	// Text 是替换文本（例如 BEL 终止符之后的内容）；nil 表示沿用原输入。
	Text *string
}

// FilteredInput 的 Kind 取值。
const (
	FilteredKindText = "text"
	FilteredKindDrop = "drop"
	FilteredKindHold = "hold"
)

func textFilteredInput(text string) FilteredInput {
	return FilteredInput{Kind: FilteredKindText, Text: &text}
}

// TerminalResponseFilter 每次消费一个 Ink 输入事件。
//
// Ink 在每个 ESC 处切分终端回复，所以 ESC]11;rgb:...ESC\ 会依次到达
// "]、"11;rgb:..."、"\"。开头的 "]" 会被暂扣，等下一个事件判断它是回复前缀
// 还是普通按键；没有后续事件时调用方用 FlushHeld 取回。
type TerminalResponseFilter struct {
	replyPrefix        string // "osc" | "dcs" | ""
	awaitingTerminator bool
	waitingSince       int64
	retentionMs        int64
}

// NewTerminalResponseFilter 创建过滤器；retentionMs 省略时默认 500。
//
// 永不终止的回复不能吞掉键盘：超过这个窗口就放弃等待，把输入当普通文本。
func NewTerminalResponseFilter(retentionMs ...int64) *TerminalResponseFilter {
	ms := int64(500)
	if len(retentionMs) > 0 {
		ms = retentionMs[0]
	}
	return &TerminalResponseFilter{retentionMs: ms}
}

// Consume 过滤一个输入事件；now 省略时取当前毫秒时间戳。
func (f *TerminalResponseFilter) Consume(input string, nowArg ...int64) FilteredInput {
	now := time.Now().UnixMilli()
	if len(nowArg) > 0 {
		now = nowArg[0]
	}
	printable := strings.TrimPrefix(input, "\x1b")
	strippedInput := strings.ReplaceAll(input, "\x1b", "")

	if oscReplyFirstEventRe.MatchString(input) {
		f.replyPrefix = "osc"
		f.waitingSince = now
		return FilteredInput{Kind: FilteredKindHold}
	}
	if IsTerminalResponseSequence(printable) || IsTerminalResponseSequence(strippedInput) {
		f.awaitingTerminator = false
		f.waitingSince = 0
		return FilteredInput{Kind: FilteredKindDrop}
	}
	if oscReplyStartRe.MatchString(printable) {
		f.awaitingTerminator = true
		f.waitingSince = now
		return FilteredInput{Kind: FilteredKindDrop}
	}
	if printable == "]" || printable == "P" {
		if printable == "]" {
			f.replyPrefix = "osc"
		} else {
			f.replyPrefix = "dcs"
		}
		f.waitingSince = now
		return FilteredInput{Kind: FilteredKindHold}
	}
	if f.replyPrefix != "" || printable != input {
		prefix := f.replyPrefix
		f.replyPrefix = ""
		if prefix == "" && printable != input {
			if IsTerminalResponseSequence(printable) {
				return FilteredInput{Kind: FilteredKindDrop}
			}
			return textFilteredInput(printable)
		}
		if prefix == "" {
			return FilteredInput{Kind: FilteredKindText}
		}
		payload := oscReplyPayloadRe
		if prefix == "dcs" {
			payload = dcsReplyPayloadRe
		}
		splitOscPayload := prefix == "osc" && oscReplyPayloadWithoutTermRe.MatchString(printable)
		if splitOscPayload {
			f.awaitingTerminator = true
			f.waitingSince = now
			return FilteredInput{Kind: FilteredKindDrop}
		}
		if now-f.waitingSince <= f.retentionMs && payload.MatchString(printable) {
			return FilteredInput{Kind: FilteredKindDrop}
		}
		flush := "P"
		if prefix == "osc" {
			flush = "]"
		}
		result := textFilteredInput(printable)
		result.Flush = flush
		return result
	}
	if f.awaitingTerminator {
		if now-f.waitingSince > f.retentionMs {
			f.awaitingTerminator = false
		} else {
			// 载荷可能带 BEL 终止符；ST 的反斜杠因 Ink 在 ESC 处切分而单独成一个事件。
			if bel := strings.Index(input, "\x07"); bel >= 0 {
				f.awaitingTerminator = false
				rest := input[bel+1:]
				if rest != "" {
					return textFilteredInput(rest)
				}
				return FilteredInput{Kind: FilteredKindDrop}
			}
			if strings.HasSuffix(input, "\\") {
				f.awaitingTerminator = false
			}
			return FilteredInput{Kind: FilteredKindDrop}
		}
	}

	if IsTerminalResponseSequence(printable) {
		return FilteredInput{Kind: FilteredKindDrop}
	}

	if printable == input {
		return FilteredInput{Kind: FilteredKindText}
	}
	return textFilteredInput(printable)
}

// FlushHeld 在没有后续事件时归还被暂扣的前缀；没有时返回空串。
func (f *TerminalResponseFilter) FlushHeld() string {
	prefix := f.replyPrefix
	f.replyPrefix = ""
	switch prefix {
	case "osc":
		return "]"
	case "dcs":
		return "P"
	default:
		return ""
	}
}

// Reset 丢弃半截回复（例如输入框被清空时）。
func (f *TerminalResponseFilter) Reset() {
	f.replyPrefix = ""
	f.awaitingTerminator = false
}

// BracketedPasteMarker 识别两种形式的括号粘贴标记：原始转义序列，
// 以及 Ink 去掉 ESC 后剩下的 `[200~` / `[201~`（Ink 6 总是给第二种）。
// 返回 "start"、"end"，否则空串。
func BracketedPasteMarker(input string) string {
	if input == "\x1b[200~" || input == "[200~" {
		return "start"
	}
	if input == "\x1b[201~" || input == "[201~" {
		return "end"
	}
	return ""
}

// PasteMarker 是输入事件中第一个粘贴标记的位置。
type PasteMarker struct {
	At     int
	Length int
	Kind   string // "start" | "end"
}

// FirstPasteMarker 在事件任意位置定位第一个粘贴标记。
//
// 终端会合并读取、Ink 只在 ESC 处切分，标记常与周围文本粘在一起；
// 若按整串相等匹配，粘着的结束标记会被吞进粘贴载荷，粘贴模式就永远卡住。
func FirstPasteMarker(input string) *PasteMarker {
	bareStart := strings.Index(input, "[200~")
	bareEnd := strings.Index(input, "[201~")
	if bareStart == -1 && bareEnd == -1 {
		return nil
	}
	bareAt := bareStart
	if bareStart == -1 {
		bareAt = bareEnd
	} else if bareEnd != -1 && bareEnd < bareStart {
		bareAt = bareEnd
	}
	kind := "end"
	if bareStart != -1 && (bareEnd == -1 || bareStart < bareEnd) {
		kind = "start"
	}
	at := bareAt
	if bareAt > 0 && input[bareAt-1] == '\x1b' {
		at = bareAt - 1
	}
	return &PasteMarker{At: at, Length: bareAt - at + 5, Kind: kind}
}
