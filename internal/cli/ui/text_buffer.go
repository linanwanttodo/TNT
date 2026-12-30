// 输入缓冲：文本、光标、粘贴折叠占位符、图片占位符与终端应答过滤。
// 本文件同时内联了 TS 版依赖的 bufferLimits / pasteMode / composerTerminalFilter /
// terminalResponses 四个辅助模块（对应批次 19 的 utils 包尚未落盘），保证本包可独立编译。
//
// 来源：extensions/cli/src/ui/TextBuffer.ts
package ui

import (
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// 粘贴折叠阈值与图片限制（对应 utils/bufferLimits.ts）。
const (
	// RAPIDInputThreshold 是触发快速输入（整段粘贴）检测的最小字符数。
	RAPIDInputThreshold = 200
	// COLLAPSE_SIZE 是触发粘贴折叠的字符阈值。
	COLLAPSE_SIZE = 500
	// COLLAPSE_LINES 是触发粘贴折叠的行数阈值。
	COLLAPSE_LINES = 8
	// MAX_IMAGE_SIZE 单张图片上限（10MB）。
	MAX_IMAGE_SIZE = 10 * 1024 * 1024
	// MAX_IMAGE_COUNT 图片数量上限。
	MAX_IMAGE_COUNT = 20
	// MAX_TOTAL_IMAGE_MEMORY 图片总内存上限（50MB）。
	MAX_TOTAL_IMAGE_MEMORY = 50 * 1024 * 1024
	// pasteSilenceMS 是粘贴模式等待后续数据的静默窗口。
	pasteSilenceMS = 250
)

func shouldCollapsePaste(text string) bool {
	if utf8.RuneCountInString(text) >= COLLAPSE_SIZE {
		return true
	}
	return pasteLineCount(text) >= COLLAPSE_LINES
}

func pasteLineCount(text string) int {
	count := 1
	for i := 0; i < len(text); i++ {
		if text[i] == '\r' {
			count++
			if i+1 < len(text) && text[i+1] == '\n' {
				i++
			}
		} else if text[i] == '\n' {
			count++
		}
	}
	return count
}

func normalizeLineEndings(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return strings.ReplaceAll(text, "\r", "\n")
}

// TextBufferKey 是 Buffer 需要的最小按键信息（对应 Ink 的 Key）。
type TextBufferKey struct {
	Name       string
	Ctrl       bool
	Alt        bool
	Meta       bool
	Shift      bool
	Backspace  bool
	Delete     bool
	LeftArrow  bool
	RightArrow bool
	UpArrow    bool
	DownArrow  bool
	Return     bool
	Tab        bool
	Escape     bool
}

// RenderWithCursorResult 是 RenderWithCursor 的返回值。
type RenderWithCursorResult struct {
	Text           string
	CursorPosition int
}

// pasteMarker 是输入里找到的 bracketed paste 标记。
type pasteMarker struct {
	at     int
	length int
	kind   string // "start" | "end"
}

// firstPasteMarker 在输入中定位第一个粘贴标记；两种形式都接受：
// 带 ESC 的原始序列与 Ink 6 去掉 ESC 后的裸标记（[200~ / [201~）。
func firstPasteMarker(input string) *pasteMarker {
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
	if bareAt > 0 && input[bareAt-1] == 0x1b {
		at = bareAt - 1
	}
	return &pasteMarker{at: at, length: bareAt - at + 5, kind: kind}
}

// ---- 终端应答过滤（对应 utils/terminalResponses.ts） ----

var (
	oscColorReplyRe  = regexp.MustCompile(`^\x1b?\](?:1[01]|4(?:;\d+)?);rgb:[0-9a-fA-F]{1,4}(?:/[0-9a-fA-F]{1,4}){2}(?:\x1b?\\|\x07)$`)
	escStrippedOscRe = regexp.MustCompile(`^\](?:1[01]|4(?:;\d+)?);rgb:[0-9a-fA-F]{1,4}(?:/[0-9a-fA-F]{1,4}){2}\\$`)
	dcsReplyRe       = regexp.MustCompile(`^P(?:\d+\$r|[>|])[^\x1b\x07]*(?:\x1b?\\|\x07)$`)
	rawDcsReplyRe    = regexp.MustCompile(`^\x1bP(?:\d+\$r|[>|])[^\x1b\x07]*(?:\x1b?\\|\x07)$`)
	oscReplyPayload  = regexp.MustCompile(`^(?:1[01]|4(?:;\d+)?);rgb:[0-9a-fA-F]{1,4}(?:/[0-9a-fA-F]{1,4}){2}(?:\x1b?\\|\x07)$`)
	oscReplyNoTerm   = regexp.MustCompile(`^(?:1[01]|4(?:;\d+)?);rgb:[0-9a-fA-F]{1,4}(?:/[0-9a-fA-F]{1,4}){2}$`)
	dcsReplyPayload  = regexp.MustCompile(`^(?:\d+\$r|[>|])[^\x1b\x07]*(?:\x1b?\\|\x07)$`)
	oscReplyStartRe  = regexp.MustCompile(`^\x1b?\](?:1[01]|4(?:;\d+)?);rgb:[0-9a-fA-F]{1,4}(?:/[0-9a-fA-F]{1,4}){2}$`)
	oscFirstEventRe  = regexp.MustCompile(`^\x1b\]$`)
)

func isTerminalResponseSequence(input string) bool {
	return oscColorReplyRe.MatchString(input) ||
		escStrippedOscRe.MatchString(input) ||
		dcsReplyRe.MatchString(input) ||
		rawDcsReplyRe.MatchString(input)
}

type filteredInput struct {
	flush   string
	hasFl   bool
	kind    string // "text" | "drop" | "hold"
	text    string
	hasText bool
}

// terminalResponseFilter 逐事件识别分片到达的终端应答；
// 为什么按事件而不是整串匹配：Ink 在每个 ESC 处分裂输入，OSC/DCS 应答会拆成多段。
type terminalResponseFilter struct {
	replyPrefix        string // "" | "osc" | "dcs"
	awaitingTerminator bool
	waitingSince       int64
	retentionMs        int64
}

func newTerminalResponseFilter() *terminalResponseFilter {
	return &terminalResponseFilter{retentionMs: 500}
}

func stripLeadingESC(s string) string {
	return strings.TrimPrefix(s, "\x1b")
}

func (f *terminalResponseFilter) consume(input string, now int64) filteredInput {
	printable := stripLeadingESC(input)
	strippedInput := strings.ReplaceAll(input, "\x1b", "")
	if oscFirstEventRe.MatchString(input) {
		f.replyPrefix = "osc"
		f.waitingSince = now
		return filteredInput{kind: "hold"}
	}
	if isTerminalResponseSequence(printable) || isTerminalResponseSequence(strippedInput) {
		f.awaitingTerminator = false
		f.waitingSince = 0
		return filteredInput{kind: "drop"}
	}
	if oscReplyStartRe.MatchString(printable) {
		f.awaitingTerminator = true
		f.waitingSince = now
		return filteredInput{kind: "drop"}
	}
	if printable == "]" || printable == "P" {
		if printable == "]" {
			f.replyPrefix = "osc"
		} else {
			f.replyPrefix = "dcs"
		}
		f.waitingSince = now
		return filteredInput{kind: "hold"}
	}
	if f.replyPrefix != "" || printable != input {
		prefix := f.replyPrefix
		f.replyPrefix = ""
		if prefix == "" && printable != input {
			if isTerminalResponseSequence(printable) {
				return filteredInput{kind: "drop"}
			}
			return filteredInput{kind: "text", text: printable, hasText: true}
		}
		if prefix == "" {
			return filteredInput{kind: "text"}
		}
		payload := dcsReplyPayload
		if prefix == "osc" {
			payload = oscReplyPayload
		}
		if prefix == "osc" && oscReplyNoTerm.MatchString(printable) {
			f.awaitingTerminator = true
			f.waitingSince = now
			return filteredInput{kind: "drop"}
		}
		if now-f.waitingSince <= f.retentionMs && payload.MatchString(printable) {
			return filteredInput{kind: "drop"}
		}
		flush := "P"
		if prefix == "osc" {
			flush = "]"
		}
		return filteredInput{kind: "text", flush: flush, hasFl: true, text: printable, hasText: true}
	}
	if f.awaitingTerminator {
		if now-f.waitingSince > f.retentionMs {
			f.awaitingTerminator = false
		} else {
			bel := strings.IndexByte(input, 0x07)
			if bel >= 0 {
				f.awaitingTerminator = false
				rest := input[bel+1:]
				if rest != "" {
					return filteredInput{kind: "text", text: rest, hasText: true}
				}
				return filteredInput{kind: "drop"}
			}
			if strings.HasSuffix(input, "\\") {
				f.awaitingTerminator = false
			}
			return filteredInput{kind: "drop"}
		}
	}
	if isTerminalResponseSequence(printable) {
		return filteredInput{kind: "drop"}
	}
	if printable == input {
		return filteredInput{kind: "text"}
	}
	return filteredInput{kind: "text", text: printable, hasText: true}
}

func (f *terminalResponseFilter) flushHeld() (string, bool) {
	prefix := f.replyPrefix
	f.replyPrefix = ""
	switch prefix {
	case "osc":
		return "]", true
	case "dcs":
		return "P", true
	default:
		return "", false
	}
}

func (f *terminalResponseFilter) reset() {
	f.replyPrefix = ""
	f.awaitingTerminator = false
}

// composerTerminalFilter 是带一次 hold 的过滤器：单独的 "]" 或 "P" 先挂起，
// 看后续事件是否构成应答，否则按普通输入插入。
type composerTerminalFilter struct {
	mu         sync.Mutex
	filter     *terminalResponseFilter
	flushTimer *time.Timer
	flushGen   int
	insertText func(string)
	onChange   func()
}

func newComposerTerminalFilter(insertText func(string), onChange func()) *composerTerminalFilter {
	return &composerTerminalFilter{
		filter:     newTerminalResponseFilter(),
		insertText: insertText,
		onChange:   onChange,
	}
}

func (c *composerTerminalFilter) armFlushLocked() {
	c.flushGen++
	gen := c.flushGen
	if c.flushTimer != nil {
		c.flushTimer.Stop()
	}
	c.flushTimer = time.AfterFunc(0, func() {
		c.mu.Lock()
		if c.flushGen != gen {
			c.mu.Unlock()
			return
		}
		c.flushTimer = nil
		held, ok := c.filter.flushHeld()
		c.mu.Unlock()
		if ok {
			c.insertText(held)
			c.onChange()
		}
	})
}

func (c *composerTerminalFilter) clearFlushLocked() {
	c.flushGen++
	if c.flushTimer != nil {
		c.flushTimer.Stop()
		c.flushTimer = nil
	}
}

func (c *composerTerminalFilter) consume(input string, disabled bool) *string {
	if disabled {
		return nil
	}
	c.mu.Lock()
	now := time.Now().UnixMilli()
	filtered := c.filter.consume(input, now)
	c.clearFlushLocked()
	var flushText string
	hasFlush := filtered.hasFl
	if filtered.hasFl {
		flushText = filtered.flush
	}
	hold := filtered.kind == "hold"
	if hold {
		c.armFlushLocked()
	}
	kind := filtered.kind
	text := filtered.text
	hasText := filtered.hasText
	c.mu.Unlock()

	if hasFlush {
		c.insertText(flushText)
		c.onChange()
	}
	if kind == "drop" || hold {
		return nil
	}
	if strings.HasPrefix(input, "\x1b") {
		return &input
	}
	if hasText {
		t := text
		return &t
	}
	return &input
}

func (c *composerTerminalFilter) reset() {
	c.mu.Lock()
	c.clearFlushLocked()
	c.filter.reset()
	c.mu.Unlock()
}

// TextBuffer 是 composer 的文本缓冲。
type TextBuffer struct {
	mu sync.Mutex

	text          string
	cursor        int
	rapidInput    string
	rapidStartPos int
	lastInputTime int64
	rapidTimer    *time.Timer
	rapidTimerGen int
	onStateChange func()

	pasteMap     map[string]string // 占位符 -> 原始内容
	pasteCounter int

	inPasteMode  bool
	pasteBuffer  string
	pasteTimer   *time.Timer
	pasteGen     int
	pasteOnState func()

	imageMap     map[string][]byte
	imageCounter int

	terminalFilter *composerTerminalFilter
}

// NewTextBuffer 创建缓冲；initialText 可选，光标落在末尾。
func NewTextBuffer(initialText ...string) *TextBuffer {
	initial := ""
	if len(initialText) > 0 {
		initial = initialText[0]
	}
	b := &TextBuffer{
		text:         initial,
		cursor:       utf8.RuneCountInString(initial),
		pasteMap:     map[string]string{},
		imageMap:     map[string][]byte{},
		imageCounter: 0,
	}
	b.terminalFilter = newComposerTerminalFilter(
		func(t string) { b.InsertText(t) },
		func() { b.notifyStateChange() },
	)
	return b
}

func (b *TextBuffer) notifyStateChange() {
	b.mu.Lock()
	cb := b.onStateChange
	b.mu.Unlock()
	if cb != nil {
		cb()
	}
}

// Text 返回当前文本。
func (b *TextBuffer) Text() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.text
}

// Cursor 返回当前光标（rune 偏移）。
func (b *TextBuffer) Cursor() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.cursor
}

// SetText 替换文本并保留光标（超出时夹到末尾）。
func (b *TextBuffer) SetText(text string) {
	b.mu.Lock()
	b.text = text
	if n := utf8.RuneCountInString(text); b.cursor > n {
		b.cursor = n
	}
	b.mu.Unlock()
}

// SetCursor 设置光标并夹到 [0, 文本长度]。
func (b *TextBuffer) SetCursor(position int) {
	b.mu.Lock()
	b.setCursorLocked(position)
	b.mu.Unlock()
}

func (b *TextBuffer) setCursorLocked(position int) {
	n := utf8.RuneCountInString(b.text)
	if position < 0 {
		position = 0
	}
	if position > n {
		position = n
	}
	b.cursor = position
}

// InsertText 在光标处插入文本（换行统一为 \n）。
func (b *TextBuffer) InsertText(text string) {
	b.mu.Lock()
	b.insertTextLocked(text)
	b.mu.Unlock()
}

func (b *TextBuffer) insertTextLocked(text string) {
	normalized := normalizeLineEndings(text)
	runes := []rune(b.text)
	insert := []rune(normalized)
	next := make([]rune, 0, len(runes)+len(insert))
	next = append(next, runes[:b.cursor]...)
	next = append(next, insert...)
	next = append(next, runes[b.cursor:]...)
	b.text = string(next)
	b.cursor += len(insert)
}

// DeleteCharAt 删除指定位置的字符；删除光标前的字符时同步左移光标。
func (b *TextBuffer) DeleteCharAt(position int) {
	b.mu.Lock()
	b.deleteCharAtLocked(position)
	b.mu.Unlock()
}

func (b *TextBuffer) deleteCharAtLocked(position int) {
	runes := []rune(b.text)
	if position < 0 || position >= len(runes) {
		return
	}
	b.text = string(append(runes[:position], runes[position+1:]...))
	if b.cursor > position {
		b.cursor--
	}
}

// DeleteBackward 删除光标前一个字符。
func (b *TextBuffer) DeleteBackward() {
	b.mu.Lock()
	if b.cursor > 0 {
		b.deleteCharAtLocked(b.cursor - 1)
	}
	b.mu.Unlock()
}

// DeleteForward 删除光标处字符。
func (b *TextBuffer) DeleteForward() {
	b.mu.Lock()
	if b.cursor < utf8.RuneCountInString(b.text) {
		b.deleteCharAtLocked(b.cursor)
	}
	b.mu.Unlock()
}

func (b *TextBuffer) findWordBoundaryLocked(position int, direction string) int {
	runes := []rune(b.text)
	if direction == "left" {
		pos := position - 1
		if pos < 0 {
			pos = 0
		}
		for pos > 0 && unicode.IsSpace(runes[pos]) {
			pos--
		}
		for pos > 0 && !unicode.IsSpace(runes[pos-1]) {
			pos--
		}
		return pos
	}
	pos := position
	for pos < len(runes) && unicode.IsSpace(runes[pos]) {
		pos++
	}
	for pos < len(runes) && !unicode.IsSpace(runes[pos]) {
		pos++
	}
	return pos
}

// MoveWordLeft 光标移到当前/上一个单词开头。
func (b *TextBuffer) MoveWordLeft() {
	b.mu.Lock()
	b.cursor = b.findWordBoundaryLocked(b.cursor, "left")
	b.mu.Unlock()
}

// MoveWordRight 光标移到当前/下一个单词末尾。
func (b *TextBuffer) MoveWordRight() {
	b.mu.Lock()
	b.cursor = b.findWordBoundaryLocked(b.cursor, "right")
	b.mu.Unlock()
}

// DeleteWordBackward 删除光标前一个单词。
func (b *TextBuffer) DeleteWordBackward() {
	b.mu.Lock()
	wordStart := b.findWordBoundaryLocked(b.cursor, "left")
	if wordStart < b.cursor {
		runes := []rune(b.text)
		b.text = string(append(runes[:wordStart:wordStart], runes[b.cursor:]...))
		b.cursor = wordStart
	}
	b.mu.Unlock()
}

// DeleteWordForward 删除光标后一个单词。
func (b *TextBuffer) DeleteWordForward() {
	b.mu.Lock()
	wordEnd := b.findWordBoundaryLocked(b.cursor, "right")
	if wordEnd > b.cursor {
		runes := []rune(b.text)
		b.text = string(append(runes[:b.cursor:b.cursor], runes[wordEnd:]...))
	}
	b.mu.Unlock()
}

func (b *TextBuffer) deleteLineBackwardLocked() {
	if b.cursor == 0 {
		return
	}
	runes := []rune(b.text)
	lastNewline := -1
	for i := b.cursor - 1; i >= 0; i-- {
		if runes[i] == '\n' {
			lastNewline = i
			break
		}
	}
	lineStart := 0
	if lastNewline != -1 {
		lineStart = lastNewline + 1
	}
	if lineStart == b.cursor {
		return
	}
	b.text = string(append(runes[:lineStart:lineStart], runes[b.cursor:]...))
	b.cursor = lineStart
}

func (b *TextBuffer) deleteLineForwardLocked() {
	runes := []rune(b.text)
	if b.cursor >= len(runes) {
		return
	}
	lineEnd := len(runes)
	for i := b.cursor; i < len(runes); i++ {
		if runes[i] == '\n' {
			lineEnd = i
			break
		}
	}
	if lineEnd == b.cursor {
		return
	}
	b.text = string(append(runes[:b.cursor:b.cursor], runes[lineEnd:]...))
}

// MoveToStart 光标移到文本开头。
func (b *TextBuffer) MoveToStart() {
	b.mu.Lock()
	b.cursor = 0
	b.mu.Unlock()
}

// MoveToEnd 光标移到文本末尾。
func (b *TextBuffer) MoveToEnd() {
	b.mu.Lock()
	b.cursor = utf8.RuneCountInString(b.text)
	b.mu.Unlock()
}

// MoveLeft 光标左移一位。
func (b *TextBuffer) MoveLeft() {
	b.mu.Lock()
	if b.cursor > 0 {
		b.cursor--
	}
	b.mu.Unlock()
}

// MoveRight 光标右移一位。
func (b *TextBuffer) MoveRight() {
	b.mu.Lock()
	if b.cursor < utf8.RuneCountInString(b.text) {
		b.cursor++
	}
	b.mu.Unlock()
}

// Clear 清空文本、占位符、图片与所有计时器状态。
func (b *TextBuffer) Clear() {
	b.mu.Lock()
	b.text = ""
	b.cursor = 0
	b.clearLocked()
	b.mu.Unlock()
	b.terminalFilter.reset()
}

func (b *TextBuffer) clearLocked() {
	b.pasteMap = map[string]string{}
	b.pasteCounter = 0
	b.imageMap = map[string][]byte{}
	b.imageCounter = 0
	b.clearPasteLocked()
	b.rapidInput = ""
	b.rapidStartPos = 0
	b.lastInputTime = 0
	b.rapidTimerGen++
	if b.rapidTimer != nil {
		b.rapidTimer.Stop()
		b.rapidTimer = nil
	}
}

// IsInPasteMode 报告当前是否处于 bracketed paste 缓冲中。
func (b *TextBuffer) IsInPasteMode() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.inPasteMode
}

// IsInRapidInputMode 报告是否正在缓冲快速输入。
func (b *TextBuffer) IsInRapidInputMode() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.rapidInput) > 0
}

// SetStateChangeCallback 设置状态变化回调（粘贴静默刷新时触发）。
func (b *TextBuffer) SetStateChangeCallback(callback func()) {
	b.mu.Lock()
	b.onStateChange = callback
	b.mu.Unlock()
}

// ExpandAllPasteBlocks 把占位符展开回原文（Enter 提交前调用）。
func (b *TextBuffer) ExpandAllPasteBlocks() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for placeholder, original := range b.pasteMap {
		normalized := normalizeLineEndings(original)
		b.text = strings.ReplaceAll(b.text, placeholder, normalized)
	}
	b.pasteMap = map[string]string{}
}

// AddImage 追加图片占位符，超过大小/数量/总内存限制时返回错误。
func (b *TextBuffer) AddImage(image []byte) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(image) > MAX_IMAGE_SIZE {
		size := float64(len(image)) / 1024 / 1024
		return "", errors.New(i18n.T("ui.imageTooLarge", map[string]any{
			"size": fmt.Sprintf("%.1f", size),
			"max":  MAX_IMAGE_SIZE / 1024 / 1024,
		}))
	}
	if len(b.imageMap) >= MAX_IMAGE_COUNT {
		return "", errors.New(i18n.T("ui.tooManyImages", map[string]any{
			"count": MAX_IMAGE_COUNT,
		}))
	}
	current := 0
	for _, buf := range b.imageMap {
		current += len(buf)
	}
	if current+len(image) > MAX_TOTAL_IMAGE_MEMORY {
		return "", errors.New(i18n.T("ui.imageMemoryLimit", map[string]any{
			"current": fmt.Sprintf("%.1f", float64(current)/1024/1024),
			"max":     MAX_TOTAL_IMAGE_MEMORY / 1024 / 1024,
		}))
	}
	b.imageCounter++
	placeholder := fmt.Sprintf("[Image #%d]", b.imageCounter)
	b.imageMap[placeholder] = append([]byte(nil), image...)
	b.insertTextLocked(placeholder)
	return placeholder, nil
}

// GetAllImages 返回图片占位符到数据的副本。
func (b *TextBuffer) GetAllImages() map[string][]byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make(map[string][]byte, len(b.imageMap))
	for k, v := range b.imageMap {
		out[k] = append([]byte(nil), v...)
	}
	return out
}

// ClearImages 清空图片占位符。
func (b *TextBuffer) ClearImages() {
	b.mu.Lock()
	b.imageMap = map[string][]byte{}
	b.imageCounter = 0
	b.mu.Unlock()
}

// FlushPendingInput 立即结束快速输入缓冲（测试辅助）。
func (b *TextBuffer) FlushPendingInput() bool {
	b.mu.Lock()
	if b.rapidTimer == nil {
		b.mu.Unlock()
		return false
	}
	b.rapidTimer.Stop()
	b.rapidTimer = nil
	b.rapidTimerGen++
	b.finalizeRapidInputLocked()
	b.mu.Unlock()
	return true
}

// FlushPasteMode 把尚未结束的粘贴内容刷入文本（提交前调用）。
func (b *TextBuffer) FlushPasteMode() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.inPasteMode {
		return false
	}
	b.exitPasteLocked()
	return true
}

func (b *TextBuffer) createPlaceholderLocked(originalText string) string {
	b.pasteCounter++
	lineCount := pasteLineCount(originalText)
	if lineCount == 1 {
		return fmt.Sprintf("[Pasted Text #%d · %d chars]", b.pasteCounter, utf8.RuneCountInString(originalText))
	}
	return fmt.Sprintf("[Pasted Text #%d · %d lines]", b.pasteCounter, lineCount)
}

func (b *TextBuffer) armRapidTimerLocked(delay time.Duration) {
	b.rapidTimerGen++
	gen := b.rapidTimerGen
	if b.rapidTimer != nil {
		b.rapidTimer.Stop()
	}
	b.rapidTimer = time.AfterFunc(delay, func() {
		b.mu.Lock()
		if b.rapidTimerGen != gen {
			b.mu.Unlock()
			return
		}
		b.rapidTimer = nil
		b.finalizeRapidInputLocked()
		cb := b.onStateChange
		b.mu.Unlock()
		if cb != nil {
			cb()
		}
	})
}

func isCJKStart(input string) bool {
	if input == "" {
		return false
	}
	r, _ := utf8.DecodeRuneInString(input)
	return unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r)
}

func runeCount(s string) int { return utf8.RuneCountInString(s) }

// handleRapidInputLocked 兜底粘贴检测：按时间与大小识别快速分块。
func (b *TextBuffer) handleRapidInputLocked(input string) bool {
	if isCJKStart(input) {
		b.lastInputTime = time.Now().UnixMilli()
		return false
	}
	now := time.Now().UnixMilli()
	timeSinceLast := now - b.lastInputTime

	if len(b.rapidInput) > 0 && timeSinceLast < 200 {
		isLikelyTyping := len(input) < 50 && timeSinceLast >= 50
		if !isLikelyTyping {
			b.rapidInput += input
			b.lastInputTime = now
			b.armRapidTimerLocked(200 * time.Millisecond)
			return true
		}
	}

	if runeCount(input) > RAPIDInputThreshold || (runeCount(input) >= 50 && len(b.rapidInput) == 0) {
		b.rapidStartPos = b.cursor
		b.rapidInput = input
		b.lastInputTime = now
		b.armRapidTimerLocked(200 * time.Millisecond)
		return true
	}

	b.lastInputTime = now
	return false
}

func (b *TextBuffer) finalizeRapidInputLocked() {
	if shouldCollapsePaste(b.rapidInput) {
		placeholder := b.createPlaceholderLocked(b.rapidInput)
		b.pasteMap[placeholder] = b.rapidInput
		runes := []rune(b.text)
		pos := b.rapidStartPos
		if pos > len(runes) {
			pos = len(runes)
		}
		ph := []rune(placeholder)
		next := make([]rune, 0, len(runes)+len(ph))
		next = append(next, runes[:pos]...)
		next = append(next, ph...)
		next = append(next, runes[pos:]...)
		b.text = string(next)
		b.cursor = pos + len(ph)
	} else {
		b.insertTextLocked(b.rapidInput)
	}
	b.rapidInput = ""
	b.rapidStartPos = 0
	b.rapidTimer = nil
}

func (b *TextBuffer) handleOptionKeyLocked(sequence string) bool {
	if sequence == "\u0008" || sequence == "\u007f" {
		wordStart := b.findWordBoundaryLocked(b.cursor, "left")
		if wordStart < b.cursor {
			runes := []rune(b.text)
			b.text = string(append(runes[:wordStart:wordStart], runes[b.cursor:]...))
			b.cursor = wordStart
		}
		return true
	}
	return true
}

func (b *TextBuffer) handleCtrlKeyLocked(input string) bool {
	switch input {
	case "a":
		b.cursor = 0
		return true
	case "e":
		b.cursor = utf8.RuneCountInString(b.text)
		return true
	case "u":
		b.deleteLineBackwardLocked()
		return true
	case "k":
		b.deleteLineForwardLocked()
		return true
	case "w":
		wordStart := b.findWordBoundaryLocked(b.cursor, "left")
		if wordStart < b.cursor {
			runes := []rune(b.text)
			b.text = string(append(runes[:wordStart:wordStart], runes[b.cursor:]...))
			b.cursor = wordStart
		}
		return true
	case "d":
		wordEnd := b.findWordBoundaryLocked(b.cursor, "right")
		if wordEnd > b.cursor {
			runes := []rune(b.text)
			b.text = string(append(runes[:b.cursor:b.cursor], runes[wordEnd:]...))
		}
		return true
	default:
		return false
	}
}

func (b *TextBuffer) handleMetaKeyLocked(input string, key TextBufferKey) bool {
	if key.Backspace {
		b.deleteLineBackwardLocked()
		return true
	}
	if key.Delete {
		b.deleteLineForwardLocked()
		return true
	}
	if key.LeftArrow {
		b.cursor = b.findWordBoundaryLocked(b.cursor, "left")
		return true
	}
	if key.RightArrow {
		b.cursor = b.findWordBoundaryLocked(b.cursor, "right")
		return true
	}
	if input == "b" {
		b.cursor = b.findWordBoundaryLocked(b.cursor, "left")
		return true
	}
	if input == "f" {
		b.cursor = b.findWordBoundaryLocked(b.cursor, "right")
		return true
	}
	return false
}

func (b *TextBuffer) handleSpecialKeysLocked(input string, key TextBufferKey) bool {
	isOptionKey := strings.HasPrefix(input, "\x1b") && len(input) > 1
	if isOptionKey {
		return b.handleOptionKeyLocked(input[1:])
	}
	if key.Ctrl && b.handleCtrlKeyLocked(input) {
		return true
	}
	if key.Meta && b.handleMetaKeyLocked(input, key) {
		return true
	}
	if key.LeftArrow && !key.Meta {
		if b.cursor > 0 {
			b.cursor--
		}
		return true
	}
	if key.RightArrow && !key.Meta {
		if b.cursor < utf8.RuneCountInString(b.text) {
			b.cursor++
		}
		return true
	}
	if (key.Delete || key.Backspace) && !key.Meta {
		if b.cursor > 0 {
			b.deleteCharAtLocked(b.cursor - 1)
		}
		return true
	}
	return false
}

func (b *TextBuffer) handleTextInputLocked(input string) bool {
	if isCJKStart(input) {
		b.insertTextLocked(input)
		b.lastInputTime = time.Now().UnixMilli()
		return true
	}
	looksLikePaste := runeCount(input) > COLLAPSE_SIZE ||
		(runeCount(input) > 1 && strings.Contains(input, "\n"))
	if looksLikePaste && len(b.rapidInput) == 0 {
		b.rapidStartPos = b.cursor
		b.rapidInput = input
		b.lastInputTime = time.Now().UnixMilli()
		b.armRapidTimerLocked(250 * time.Millisecond)
		return true
	}
	if b.handleRapidInputLocked(input) {
		return true
	}
	b.insertTextLocked(input)
	return true
}

// FilterTerminalInput 消费一个终端输入事件，返回 composer 该处理的文本；
// 被识别为终端应答时返回 nil。
func (b *TextBuffer) FilterTerminalInput(input string, disabled bool) *string {
	return b.terminalFilter.consume(input, disabled)
}

// HandleInput 处理一个输入事件，返回是否消费。
func (b *TextBuffer) HandleInput(input string, key TextBufferKey) bool {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.inPasteMode || firstPasteMarker(input) != nil {
		if b.consumePasteLocked(input) {
			return true
		}
	}

	if b.handleSpecialKeysLocked(input, key) {
		return true
	}
	isOptionKey := strings.HasPrefix(input, "\x1b") && len(input) > 1
	if input != "" && len(input) >= 1 && !key.Ctrl && !key.Meta && !isOptionKey {
		return b.handleTextInputLocked(input)
	}
	return false
}

// ---- 粘贴模式状态机 ----

func hasNonASCII(text string) bool {
	for _, r := range text {
		if r > 0x7f {
			return true
		}
	}
	return false
}

func isKeystrokePayload(text string) bool {
	return runeCount(text) == 1 && text != "\n" && text != "\r"
}

func (b *TextBuffer) consumePasteLocked(input string) bool {
	rest := input
	consumed := false
	for rest != "" {
		marker := firstPasteMarker(rest)
		if marker == nil {
			if b.inPasteMode {
				b.takePastePayloadLocked(rest)
				consumed = true
			} else if consumed {
				b.insertTextLocked(rest)
				consumed = true
			}
			break
		}
		before := rest[:marker.at]
		rest = rest[marker.at+marker.length:]
		if before != "" {
			if b.inPasteMode {
				b.takePastePayloadLocked(before)
			} else {
				b.insertTextLocked(before)
			}
		}
		if marker.kind == "start" {
			b.enterPasteLocked()
		} else {
			b.exitPasteLocked()
		}
		consumed = true
	}
	return consumed
}

func (b *TextBuffer) takePastePayloadLocked(text string) {
	if hasNonASCII(text) || isKeystrokePayload(text) {
		b.insertTextLocked(text)
		return
	}
	b.pasteBuffer += text
	b.armPasteTimerLocked()
}

func (b *TextBuffer) enterPasteLocked() {
	if b.inPasteMode {
		b.exitPasteLocked()
	}
	b.clearRapidTimerLocked()
	b.inPasteMode = true
	b.pasteBuffer = ""
	b.armPasteTimerLocked()
}

func (b *TextBuffer) exitPasteLocked() {
	b.clearPasteTimerLocked()
	b.inPasteMode = false
	buffered := b.pasteBuffer
	b.pasteBuffer = ""
	if buffered == "" {
		return
	}
	if shouldCollapsePaste(buffered) {
		placeholder := b.createPlaceholderLocked(buffered)
		b.pasteMap[placeholder] = buffered
		b.insertTextLocked(placeholder)
	} else {
		b.insertTextLocked(buffered)
	}
}

func (b *TextBuffer) clearRapidTimerLocked() {
	b.rapidTimerGen++
	if b.rapidTimer != nil {
		b.rapidTimer.Stop()
		b.rapidTimer = nil
	}
}

func (b *TextBuffer) armPasteTimerLocked() {
	b.clearPasteTimerLocked()
	gen := b.pasteGen
	b.pasteTimer = time.AfterFunc(pasteSilenceMS*time.Millisecond, func() {
		b.mu.Lock()
		if b.pasteGen != gen || !b.inPasteMode {
			b.mu.Unlock()
			return
		}
		b.pasteTimer = nil
		b.exitPasteLocked()
		cb := b.onStateChange
		b.mu.Unlock()
		if cb != nil {
			cb()
		}
	})
}

func (b *TextBuffer) clearPasteTimerLocked() {
	b.pasteGen++
	if b.pasteTimer != nil {
		b.pasteTimer.Stop()
		b.pasteTimer = nil
	}
}

func (b *TextBuffer) clearPasteLocked() {
	b.clearPasteTimerLocked()
	b.inPasteMode = false
	b.pasteBuffer = ""
}

// RenderWithCursor 返回渲染文本与光标位置；文本为空时返回占位符。
func (b *TextBuffer) RenderWithCursor(placeholder ...string) RenderWithCursorResult {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.text == "" && len(placeholder) > 0 && placeholder[0] != "" {
		return RenderWithCursorResult{Text: placeholder[0], CursorPosition: 0}
	}
	return RenderWithCursorResult{Text: b.text, CursorPosition: b.cursor}
}

// base64Decode 用于 OSC 52 剪贴板应答解码（供 Keypress 解析器复用）。
func base64Decode(data string) (string, error) {
	decoded, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return "", err
	}
	return string(decoded), nil
}
