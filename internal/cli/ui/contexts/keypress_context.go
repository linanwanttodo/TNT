// 键盘输入管线：原始字节 → Key 事件 → 优先级订阅广播。
// 这是 gemini-cli keypress provider 的 1:1 移植：esc 序列、OSC/DCS 应答、
// bracketed paste、backslash+Enter、快速回车折叠都在这里完成。
//
// 来源：extensions/cli/src/ui/contexts/KeypressContext.tsx
package contexts

import (
	"encoding/base64"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
)

const (
	// BackslashEnterTimeout 等待 "\" 之后是否是 Enter 的窗口（毫秒）。
	BackslashEnterTimeout = 5
	// EscTimeout 等待完整转义序列的窗口（毫秒）。
	EscTimeout = 50
	// PasteTimeout 粘贴缓冲超时（毫秒）。
	PasteTimeout = 30000
	// FastReturnTimeout 快速回车折叠窗口（毫秒）。
	FastReturnTimeout = 30
	// FastReturnBurstGap 粘贴突发中相邻可插入键的最大间隔（毫秒）。
	FastReturnBurstGap = 8
)

const (
	esc      = "\u001B"
	focusIn  = "\x1b[I"
	focusOut = "\x1b[O"
)

// KeypressPriority 是订阅者的优先级。
type KeypressPriority int

const (
	PriorityLow      KeypressPriority = -100
	PriorityNormal   KeypressPriority = 0
	PriorityHigh     KeypressPriority = 100
	PriorityCritical KeypressPriority = 200
)

// Key 是一个解析后的按键事件。
type Key struct {
	Name       string
	Shift      bool
	Alt        bool
	Ctrl       bool
	Cmd        bool
	Insertable bool
	Sequence   string
}

// KeypressHandler 处理按键；返回 true 表示事件已被消费，不再传给低优先级订阅者。
type KeypressHandler func(Key) bool

var sgrMouseRe = regexp.MustCompile(`^\x1b\[<(\d+);(\d+);(\d+)([mM])`)
var x11MouseRe = regexp.MustCompile(`^\x1b\[M([\s\S]{3})`)

func isMouseSequence(sequence string) bool {
	return sgrMouseRe.MatchString(sequence) || x11MouseRe.MatchString(sequence)
}

type keyInfo struct {
	name  string
	shift bool
	ctrl  bool
}

var keyInfoMap = map[string]keyInfo{
	"OM":    {name: "enter"},
	"[200~": {name: "paste-start"},
	"[201~": {name: "paste-end"},
	"[[A":   {name: "f1"},
	"[[B":   {name: "f2"},
	"[[C":   {name: "f3"},
	"[[D":   {name: "f4"},
	"[[E":   {name: "f5"},
	"[1~":   {name: "home"},
	"[2~":   {name: "insert"},
	"[3~":   {name: "delete"},
	"[4~":   {name: "end"},
	"[5~":   {name: "pageup"},
	"[6~":   {name: "pagedown"},
	"[7~":   {name: "home"},
	"[8~":   {name: "end"},
	"[11~":  {name: "f1"},
	"[12~":  {name: "f2"},
	"[13~":  {name: "f3"},
	"[14~":  {name: "f4"},
	"[15~":  {name: "f5"},
	"[17~":  {name: "f6"},
	"[18~":  {name: "f7"},
	"[19~":  {name: "f8"},
	"[20~":  {name: "f9"},
	"[21~":  {name: "f10"},
	"[23~":  {name: "f11"},
	"[24~":  {name: "f12"},
	"[25~":  {name: "f13"},
	"[26~":  {name: "f14"},
	"[28~":  {name: "f15"},
	"[29~":  {name: "f16"},
	"[31~":  {name: "f17"},
	"[32~":  {name: "f18"},
	"[33~":  {name: "f19"},
	"[34~":  {name: "f20"},
	"[A":    {name: "up"},
	"[B":    {name: "down"},
	"[C":    {name: "right"},
	"[D":    {name: "left"},
	"[E":    {name: "clear"},
	"[F":    {name: "end"},
	"[H":    {name: "home"},
	"[P":    {name: "f1"},
	"[Q":    {name: "f2"},
	"[R":    {name: "f3"},
	"[S":    {name: "f4"},
	"OA":    {name: "up"},
	"OB":    {name: "down"},
	"OC":    {name: "right"},
	"OD":    {name: "left"},
	"OE":    {name: "clear"},
	"OF":    {name: "end"},
	"OH":    {name: "home"},
	"OP":    {name: "f1"},
	"OQ":    {name: "f2"},
	"OR":    {name: "f3"},
	"OS":    {name: "f4"},
	"OZ":    {name: "tab", shift: true},
	"[[5~":  {name: "pageup"},
	"[[6~":  {name: "pagedown"},
	"[a":    {name: "up", shift: true},
	"[b":    {name: "down", shift: true},
	"[c":    {name: "right", shift: true},
	"[d":    {name: "left", shift: true},
	"[e":    {name: "clear", shift: true},
	"[2$":   {name: "insert", shift: true},
	"[3$":   {name: "delete", shift: true},
	"[5$":   {name: "pageup", shift: true},
	"[6$":   {name: "pagedown", shift: true},
	"[7$":   {name: "home", shift: true},
	"[8$":   {name: "end", shift: true},
	"[Z":    {name: "tab", shift: true},
	"Oa":    {name: "up", ctrl: true},
	"Ob":    {name: "down", ctrl: true},
	"Oc":    {name: "right", ctrl: true},
	"Od":    {name: "left", ctrl: true},
	"Oe":    {name: "clear", ctrl: true},
	"[2^":   {name: "insert", ctrl: true},
	"[3^":   {name: "delete", ctrl: true},
	"[5^":   {name: "pageup", ctrl: true},
	"[6^":   {name: "pagedown", ctrl: true},
	"[7^":   {name: "home", ctrl: true},
	"[8^":   {name: "end", ctrl: true},
}

type kittyCode struct {
	name     string
	sequence string
	hasSeq   bool
}

var kittyCodeMap = map[int]kittyCode{
	2: {name: "insert"}, 3: {name: "delete"}, 5: {name: "pageup"}, 6: {name: "pagedown"},
	9: {name: "tab"}, 13: {name: "enter"}, 14: {name: "up"}, 15: {name: "down"},
	16: {name: "right"}, 17: {name: "left"}, 27: {name: "escape"},
	32:    {name: "space", sequence: " ", hasSeq: true},
	127:   {name: "backspace"},
	57358: {name: "capslock"}, 57359: {name: "scrolllock"}, 57360: {name: "numlock"},
	57361: {name: "printscreen"}, 57362: {name: "pausebreak"},
	57409: {name: "numpad_decimal", sequence: ".", hasSeq: true},
	57410: {name: "numpad_divide", sequence: "/", hasSeq: true},
	57411: {name: "numpad_multiply", sequence: "*", hasSeq: true},
	57412: {name: "numpad_subtract", sequence: "-", hasSeq: true},
	57413: {name: "numpad_add", sequence: "+", hasSeq: true},
	57414: {name: "enter"},
	57416: {name: "numpad_separator", sequence: ",", hasSeq: true},
}

var numpadMap = map[string]string{
	"Oj": "*", "Ok": "+", "Om": "-", "Oo": "/", "Op": "0", "Oq": "1",
	"Or": "2", "Os": "3", "Ot": "4", "Ou": "5", "Ov": "6", "Ow": "7",
	"Ox": "8", "Oy": "9", "On": ".",
}

var macAltKeyCharacterMap = map[string]string{
	"\u222B": "b", "\u0192": "f", "\u00B5": "m", "\u03A9": "z", "\u00B8": "Z", "\u2202": "d",
}

func init() {
	for i := 0; i < 23; i++ {
		kittyCodeMap[302+i] = kittyCode{name: "f" + strconv.Itoa(13+i)}
	}
	for i := 0; i < 10; i++ {
		kittyCodeMap[57399+i] = kittyCode{name: "numpad" + strconv.Itoa(i), sequence: strconv.Itoa(i), hasSeq: true}
	}
}

func charLengthAt(str string, i int) int {
	if len(str) <= i {
		return 1
	}
	r := []rune(str[i:])
	if len(r) == 0 {
		return 1
	}
	if r[0] >= 0x10000 {
		return 2
	}
	return 1
}

// NonKeyboardEventFilter 吞掉鼠标序列与焦点事件。
func NonKeyboardEventFilter(handler KeypressHandler) KeypressHandler {
	return func(k Key) bool {
		if !isMouseSequence(k.Sequence) && k.Sequence != focusIn && k.Sequence != focusOut {
			return handler(k)
		}
		return false
	}
}

// BufferFastReturn 把机器速度突发里的回车折叠成 shift+enter（换行而非提交）。
// 为什么：老终端不加 bracketed paste 时整段粘贴的末尾回车会紧跟字符到达，
// 人的输入速度要慢一个数量级，因此按时间差区分。
func BufferFastReturn(handler KeypressHandler) KeypressHandler {
	var lastKeyTime int64
	lastGap := int64(-1) // -1 表示无穷
	nowMs := func() int64 { return time.Now().UnixMilli() }
	return func(k Key) bool {
		now := nowMs()
		sinceLast := int64(1 << 60)
		if lastKeyTime > 0 {
			sinceLast = now - lastKeyTime
		}
		lastGapOK := lastGap >= 0 && lastGap <= FastReturnBurstGap
		if k.Name == "enter" && lastKeyTime > 0 && sinceLast <= FastReturnTimeout && lastGapOK {
			newKey := k
			newKey.Name = "enter"
			newKey.Shift = true
			newKey.Alt = false
			newKey.Ctrl = false
			newKey.Cmd = false
			newKey.Sequence = "\r"
			newKey.Insertable = true
			handler(newKey)
			lastKeyTime = now
			lastGap = 0
			return false
		}
		result := handler(k)
		if k.Insertable {
			lastGap = sinceLast
			if lastGap > 1<<59 {
				lastGap = -1
			}
			lastKeyTime = now
		} else {
			lastGap = -1
			lastKeyTime = 0
		}
		return result
	}
}

// BufferBackslashEnter 缓冲 "\" 看下一个键是不是 Enter；是则改写为换行。
type backslashEnterBuffer struct {
	mu      sync.Mutex
	handler KeypressHandler
	pending *Key
	timer   *time.Timer
}

// BufferBackslashEnter 返回带状态的处理器。
func BufferBackslashEnter(handler KeypressHandler) KeypressHandler {
	b := &backslashEnterBuffer{handler: handler}
	return b.handle
}

func (b *backslashEnterBuffer) handle(k Key) bool {
	b.mu.Lock()
	if b.pending != nil {
		pending := *b.pending
		b.pending = nil
		if b.timer != nil {
			b.timer.Stop()
			b.timer = nil
		}
		if k.Name == "enter" {
			b.mu.Unlock()
			next := k
			next.Shift = true
			next.Sequence = "\r"
			return b.handler(next)
		}
		b.mu.Unlock()
		b.handler(pending)
		return b.handler(k)
	}
	if k.Sequence == "\\" {
		kk := k
		b.pending = &kk
		b.timer = time.AfterFunc(BackslashEnterTimeout*time.Millisecond, func() {
			b.mu.Lock()
			p := b.pending
			b.pending = nil
			b.timer = nil
			b.mu.Unlock()
			if p != nil {
				b.handler(*p)
			}
		})
		b.mu.Unlock()
		return false
	}
	b.mu.Unlock()
	return b.handler(k)
}

// BufferPaste 把 paste-start 与 paste-end 之间的键合并成一个 paste 事件。
type pasteBuffer struct {
	mu       sync.Mutex
	handler  KeypressHandler
	inPaste  bool
	buffer   string
	timer    *time.Timer
	finished bool
}

// BufferPaste 返回带状态的处理器。
func BufferPaste(handler KeypressHandler) KeypressHandler {
	p := &pasteBuffer{handler: handler}
	return p.handle
}

func (p *pasteBuffer) handle(k Key) bool {
	p.mu.Lock()
	if !p.inPaste {
		if k.Name != "paste-start" {
			p.mu.Unlock()
			return p.handler(k)
		}
		p.inPaste = true
		p.buffer = ""
		p.armLocked()
		p.mu.Unlock()
		return false
	}
	if k.Name == "paste-end" {
		p.stopTimerLocked()
		p.inPaste = false
		buf := p.buffer
		p.buffer = ""
		p.mu.Unlock()
		if len(buf) > 0 {
			p.handler(Key{Name: "paste", Insertable: true, Sequence: buf})
		}
		return false
	}
	p.buffer += k.Sequence
	p.armLocked()
	p.mu.Unlock()
	return false
}

func (p *pasteBuffer) stopTimerLocked() {
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
}

func (p *pasteBuffer) armLocked() {
	p.stopTimerLocked()
	p.timer = time.AfterFunc(PasteTimeout*time.Millisecond, func() {
		p.mu.Lock()
		if !p.inPaste {
			p.mu.Unlock()
			return
		}
		p.inPaste = false
		p.timer = nil
		buf := p.buffer
		p.buffer = ""
		p.mu.Unlock()
		if len(buf) > 0 {
			p.handler(Key{Name: "paste", Insertable: true, Sequence: buf})
		}
	})
}

// ---- 原始字节解析 ----

var (
	csiTildeRe  = regexp.MustCompile(`^(\d+)(?:;(\d+))?(?:;(\d+))?([~^$u])$`)
	csiLetterRe = regexp.MustCompile(`^(\d+)?(?:;(\d+))?([A-Za-z])$`)
	osc52Re     = regexp.MustCompile(`^52;[cp];(.*)$`)
)

// keypressParser 把原始输入流解析为 Key 事件；残片留在缓冲里等待更多数据或超时。
type keypressParser struct {
	mu      sync.Mutex
	handler KeypressHandler
	buf     string
	timer   *time.Timer
	gen     int
}

func newKeypressParser(handler KeypressHandler) *keypressParser {
	return &keypressParser{handler: handler}
}

// Feed 追加一段原始输入并尽可能多地解析事件。
func (p *keypressParser) Feed(data string) {
	p.mu.Lock()
	p.buf += data
	p.processLocked(false)
	p.mu.Unlock()
}

func (p *keypressParser) armTimeoutLocked() {
	p.gen++
	gen := p.gen
	if p.timer != nil {
		p.timer.Stop()
	}
	p.timer = time.AfterFunc(EscTimeout*time.Millisecond, func() {
		p.mu.Lock()
		if p.gen != gen {
			p.mu.Unlock()
			return
		}
		p.timer = nil
		p.processLocked(true)
		p.mu.Unlock()
	})
}

func (p *keypressParser) clearTimeoutLocked() {
	p.gen++
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
}

func (p *keypressParser) processLocked(flush bool) {
	for len(p.buf) > 0 {
		n, key, more := parseKeyAt(p.buf, flush)
		if more {
			if flush {
				// 丢弃无法识别的残片，避免下次重复处理。
				p.buf = ""
				p.clearTimeoutLocked()
				return
			}
			p.armTimeoutLocked()
			return
		}
		p.clearTimeoutLocked()
		if n <= 0 {
			p.buf = ""
			return
		}
		p.buf = p.buf[n:]
		if key != nil {
			p.handler(*key)
		}
	}
	p.clearTimeoutLocked()
}

// parseKeyAt 尝试从 buf 头部解析一个 Key；返回消耗字节数、事件与是否需要更多数据。
func parseKeyAt(buf string, flush bool) (int, *Key, bool) {
	if len(buf) == 0 {
		return 0, nil, false
	}
	if buf[0] != 0x1b {
		return parsePlainKey(buf)
	}
	if len(buf) == 1 {
		if !flush {
			return 0, nil, true
		}
		return 1, &Key{Name: "escape", Sequence: esc}, false
	}
	c2 := buf[1]
	switch c2 {
	case 0x1b:
		// Double escape: 发出第一个 escape，再继续处理第二个 ESC 开头的序列。
		return 1, &Key{Name: "escape", Sequence: esc}, false
	case ']':
		return parseOSC(buf, flush)
	case '[':
		return parseCSI(buf, flush)
	case 'O':
		return parseSS3(buf)
	case 'P':
		if len(buf) == 2 {
			if !flush {
				return 0, nil, true
			}
			return 2, &Key{Name: "", Alt: true, Sequence: esc + "P"}, false
		}
		marker := buf[2]
		if marker == '>' {
			// XTVERSION 应答：吞到 BEL 或 ESC \。
			j := 3
			for j < len(buf) {
				if buf[j] == 0x07 {
					return j + 1, nil, false
				}
				if buf[j] == 0x1b {
					if j+1 < len(buf) {
						if buf[j+1] == '\\' {
							return j + 2, nil, false
						}
						j += 2
						continue
					}
					if !flush {
						return 0, nil, true
					}
					return len(buf), nil, false
				}
				j++
			}
			if !flush {
				return 0, nil, true
			}
			return len(buf), nil, false
		}
		// ALT+P 组合键后，紧跟的字符照常输入。
		return 2, &Key{Name: "", Alt: true, Sequence: esc + "P"}, false
	default:
		// Alt + 字符。
		return parseAltKey(buf)
	}
}

func parseOSC(buf string, flush bool) (int, *Key, bool) {
	// buf 以 ESC ] 开头，寻找 BEL 或 ESC \ 结束。
	j := 2
	for j < len(buf) {
		if buf[j] == 0x07 {
			content := buf[2:j]
			if m := osc52Re.FindStringSubmatch(content); m != nil {
				if decoded, err := base64.StdEncoding.DecodeString(m[1]); err == nil {
					return j + 1, &Key{Name: "paste", Insertable: true, Sequence: string(decoded)}, false
				}
			}
			return j + 1, nil, false
		}
		if buf[j] == 0x1b {
			if j+1 < len(buf) {
				if buf[j+1] == '\\' {
					content := buf[2:j]
					if m := osc52Re.FindStringSubmatch(content); m != nil {
						if decoded, err := base64.StdEncoding.DecodeString(m[1]); err == nil {
							return j + 2, &Key{Name: "paste", Insertable: true, Sequence: string(decoded)}, false
						}
					}
					return j + 2, nil, false
				}
				j += 2
				continue
			}
			if !flush {
				return 0, nil, true
			}
			return len(buf), nil, false
		}
		j++
	}
	if !flush {
		return 0, nil, true
	}
	return len(buf), nil, false
}

func parseSS3(buf string) (int, *Key, bool) {
	// buf: ESC O [modifier] char
	if len(buf) < 3 {
		return 0, nil, true
	}
	i := 2
	modifier := 0
	ch := buf[i]
	i++
	if ch >= '0' && ch <= '9' {
		modifier = int(ch-'0') - 1
		if i >= len(buf) {
			return 0, nil, true
		}
		ch = buf[i]
		i++
	}
	code := "O" + string(ch)
	key := buildKeyFromCode(code, modifier, buf[:i])
	key.Sequence = buf[:i]
	return i, key, false
}

func parseCSI(buf string, flush bool) (int, *Key, bool) {
	i := 2
	if i >= len(buf) {
		if !flush {
			return 0, nil, true
		}
		return len(buf), nil, false
	}
	if buf[i] == '[' {
		// ESC [ [ X
		i++
		if i >= len(buf) {
			if !flush {
				return 0, nil, true
			}
			return len(buf), nil, false
		}
	}
	c := buf[i]
	if c == '?' || c == '>' || c == '=' {
		// 私有 CSI 应答（设备属性、kitty 标志等）：整段丢弃。
		j := i + 1
		for j < len(buf) && !(buf[j] >= '@' && buf[j] <= '~') {
			j++
		}
		if j >= len(buf) {
			if !flush {
				return 0, nil, true
			}
			return len(buf), nil, false
		}
		return j + 1, nil, false
	}
	// 找到终止字节（数字、;、< 和 M/m 之外的 @..~）。
	j := i
	if c == '<' {
		// SGR 鼠标：<digits;digits;digits M/m
		j = i + 1
		for j < len(buf) && (buf[j] == ';' || (buf[j] >= '0' && buf[j] <= '9')) {
			j++
		}
		if j >= len(buf) {
			if !flush {
				return 0, nil, true
			}
			return len(buf), nil, false
		}
		if buf[j] != 'm' && buf[j] != 'M' {
			return j, nil, false
		}
		// 鼠标序列在后续 nonKeyboardEventFilter 或被上层忽略；按 SGR 序列生成文本 key 会被丢弃。
		return j + 1, nil, false
	}
	if c == 'M' {
		// X11 鼠标：ESC [ M + 3 bytes
		if i+4 > len(buf) {
			if !flush {
				return 0, nil, true
			}
			return len(buf), nil, false
		}
		return i + 4, nil, false
	}
	for j < len(buf) {
		b := buf[j]
		if b >= '@' && b <= '~' && b != '<' {
			break
		}
		j++
	}
	if j >= len(buf) {
		if !flush {
			return 0, nil, true
		}
		return len(buf), nil, false
	}
	cmdPart := buf[i : j+1]
	key := buildCSIKey(cmdPart)
	key.Sequence = buf[:j+1]
	return j + 1, key, false
}

func buildCSIKey(cmdPart string) *Key {
	code := "["
	modifier := 0
	if m := csiTildeRe.FindStringSubmatch(cmdPart); m != nil {
		if m[1] == "27" && m[3] != "" && m[4] == "~" {
			code += m[3] + "u"
			if m[2] != "" {
				modifier, _ = strconv.Atoi(m[2])
				modifier--
			}
		} else {
			code += m[1] + m[4]
			if m[2] != "" {
				modifier, _ = strconv.Atoi(m[2])
				modifier--
			}
		}
	} else if m := csiLetterRe.FindStringSubmatch(cmdPart); m != nil {
		code += m[3]
		num := m[2]
		if num == "" {
			num = m[1]
		}
		if num != "" {
			modifier, _ = strconv.Atoi(num)
			modifier--
		}
	} else {
		code += cmdPart
	}
	return buildKeyFromCode(code, modifier, cmdPart)
}

func buildKeyFromCode(code string, modifier int, sequence string) *Key {
	shift := modifier&1 != 0
	alt := modifier&2 != 0
	ctrl := modifier&4 != 0
	cmd := modifier&8 != 0

	name := ""
	insertable := false
	if info, ok := keyInfoMap[code]; ok {
		name = info.name
		if info.shift {
			shift = true
		}
		if info.ctrl {
			ctrl = true
		}
		if name == "space" && !ctrl && !cmd && !alt {
			sequence = " "
			insertable = true
		}
	} else if np, ok := numpadMap[code]; ok {
		name = np
		if !ctrl && !cmd && !alt {
			sequence = np
			insertable = true
		}
	} else {
		name = "undefined"
		if strings.HasSuffix(code, "u") || strings.HasSuffix(code, "~") {
			num, err := strconv.Atoi(code[1 : len(code)-1])
			if err == nil {
				if mapped, ok := kittyCodeMap[num]; ok {
					name = mapped.name
					if mapped.hasSeq && !ctrl && !cmd && !alt {
						sequence = mapped.sequence
						insertable = true
					}
				} else if num >= 33 && num <= 0x10ffff && (num < 0xd800 || num > 0xdfff) {
					char := string(rune(num))
					name = strings.ToLower(char)
					if char != name {
						shift = true
					}
					if !ctrl && !cmd && !alt {
						sequence = char
						insertable = true
					}
				}
			}
		}
	}
	return &Key{Name: name, Shift: shift, Alt: alt, Ctrl: ctrl, Cmd: cmd, Insertable: insertable, Sequence: sequence}
}

func parseAltKey(buf string) (int, *Key, bool) {
	// buf 以 ESC 后跟一个非特殊字符开头。
	rest := buf[1:]
	if strings.HasPrefix(rest, "\r") {
		return 2, &Key{Name: "enter", Alt: true, Sequence: buf[:2]}, false
	}
	if strings.HasPrefix(rest, "\n") {
		return 2, &Key{Name: "enter", Alt: true, Sequence: buf[:2]}, false
	}
	if strings.HasPrefix(rest, "\t") {
		return 2, &Key{Name: "tab", Alt: true, Sequence: buf[:2]}, false
	}
	r := []rune(rest)
	if len(r) == 0 {
		return 0, nil, true
	}
	ch := r[0]
	n := 1 + len(string(ch))
	if ch == '\b' || ch == 0x7f {
		return n, &Key{Name: "backspace", Alt: true, Sequence: buf[:n]}, false
	}
	if ch == ' ' {
		return n, &Key{Name: "space", Alt: true, Insertable: true, Sequence: buf[:n]}, false
	}
	if (ch >= '0' && ch <= '9') || (ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z') {
		ns := strings.ToLower(string(ch))
		return n, &Key{Name: ns, Shift: ch >= 'A' && ch <= 'Z', Alt: true, Insertable: true, Sequence: string(ch)}, false
	}
	if mapped, ok := macAltKeyCharacterMap[string(ch)]; ok {
		ns := strings.ToLower(mapped)
		return n, &Key{Name: ns, Shift: mapped != ns, Alt: true, Sequence: string(ch)}, false
	}
	return n, &Key{Name: "", Alt: true, Sequence: buf[:n]}, false
}

func parsePlainKey(buf string) (int, *Key, bool) {
	r := []rune(buf)
	if len(r) == 0 {
		return 0, nil, false
	}
	ch := r[0]
	n := len(string(ch))
	seq := string(ch)
	var key Key
	key.Sequence = seq
	switch {
	case ch == '\r':
		key.Name = "enter"
	case ch == '\n':
		// 裸换行（LF）作为换行插入而非提交；与 TS 的 ctrl+j 分支一致的行为。
		key.Name = "newline"
		key.Insertable = true
	case ch == '\t':
		key.Name = "tab"
	case ch == '\b' || ch == 0x7f:
		key.Name = "backspace"
	case ch == ' ':
		key.Name = "space"
		key.Insertable = true
	case ch <= 0x1a:
		key.Name = string(rune(ch - 1 + 'a'))
		key.Ctrl = true
	case (ch >= '0' && ch <= '9') || (ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z'):
		key.Name = strings.ToLower(string(ch))
		key.Shift = ch >= 'A' && ch <= 'Z'
		key.Insertable = true
	default:
		if mapped, ok := macAltKeyCharacterMap[string(ch)]; ok {
			ns := strings.ToLower(mapped)
			key.Name = ns
			key.Shift = mapped != ns
			key.Alt = true
		} else {
			ns := strings.ToLower(string(ch))
			key.Name = ns
			key.Shift = string(ch) != ns
			key.Insertable = true
		}
	}
	return n, &key, false
}

// KeypressContext 是优先级订阅总线（对应 React Context 的 subscribe/unsubscribe）。
// Go 的函数值不可比较，所以每个订阅分配一个 id，返回退订函数。
type KeypressContext struct {
	mu     sync.Mutex
	nextID int
	subs   []keypressSub
}

type keypressSub struct {
	id       int
	handler  KeypressHandler
	priority KeypressPriority
}

// NewKeypressContext 创建空总线。
func NewKeypressContext() *KeypressContext {
	return &KeypressContext{}
}

// Subscribe 以优先级登记处理器；同一优先级内后订阅者先处理。
func (c *KeypressContext) Subscribe(handler KeypressHandler, priority KeypressPriority) func() {
	c.mu.Lock()
	c.nextID++
	id := c.nextID
	c.subs = append(c.subs, keypressSub{id: id, handler: handler, priority: priority})
	c.mu.Unlock()
	return func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		for i, s := range c.subs {
			if s.id == id {
				c.subs = append(c.subs[:i], c.subs[i+1:]...)
				return
			}
		}
	}
}

// Broadcast 按优先级从高到低广播；同优先级按订阅逆序，返回 true 即停。
func (c *KeypressContext) Broadcast(key Key) {
	c.mu.Lock()
	subs := append([]keypressSub(nil), c.subs...)
	c.mu.Unlock()
	// 稳定排序：优先级降序；同优先级反转订阅顺序（栈行为）。
	for i := 1; i < len(subs); i++ {
		for j := i; j > 0 && subs[j].priority > subs[j-1].priority; j-- {
			subs[j], subs[j-1] = subs[j-1], subs[j]
		}
	}
	for i := 0; i < len(subs); {
		j := i
		for j < len(subs) && subs[j].priority == subs[i].priority {
			j++
		}
		for k := j - 1; k >= i; k-- {
			if subs[k].handler(key) {
				return
			}
		}
		i = j
	}
}

// KeypressProcessor 组合完整输入管线（非键盘过滤 → 快速回车 → 反斜杠回车 → 粘贴 → 解析）。
type KeypressProcessor struct {
	mu      sync.Mutex
	handler KeypressHandler
	buffer  *backslashEnterBuffer
	paste   *pasteBuffer
	parser  *keypressParser
}

// NewKeypressProcessor 创建管线；useKittyProtocol 为 true 时不做快速回车折叠。
func NewKeypressProcessor(handler KeypressHandler, useKittyProtocol bool) *KeypressProcessor {
	proc := &KeypressProcessor{handler: handler}
	var h KeypressHandler = handler
	if !useKittyProtocol {
		h = BufferFastReturn(h)
	}
	h = NonKeyboardEventFilter(h)
	b := &backslashEnterBuffer{handler: h}
	h = b.handle
	p := &pasteBuffer{handler: h}
	h = p.handle
	proc.buffer = b
	proc.paste = p
	proc.handler = h
	proc.parser = newKeypressParser(h)
	return proc
}

// Feed 处理一段原始输入。
func (p *KeypressProcessor) Feed(data string) {
	p.parser.Feed(data)
}

// utf16Length 保持与原实现 UTF-16 计数相近的辅助函数。
func utf16Length(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += len(utf16.Encode([]rune{r}))
		} else {
			n++
		}
	}
	return n
}
