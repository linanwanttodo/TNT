// 文本工具：ASCII art 宽度、码点级切片、显示用清洗、ANSI 转义、终端字符串宽度缓存。
// 来源：extensions/cli/src/ui/utils/textUtils.ts
package utils

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"
)

// lruBufferPerfCacheLimit 与 internal/cli/ui/constants.go 的 LRUBufferPerfCacheLimit 一致；
// 不直接 import ui 包，避免 ui ↔ ui/utils 循环依赖。
const lruBufferPerfCacheLimit = 20000

// maxStringLengthToCache 是需要进码点缓存的字符串长度上限。
const maxStringLengthToCache = 1000

// GetAsciiArtWidth 返回多行 ASCII art 中最长一行的宽度。
func GetAsciiArtWidth(asciiArt string) int {
	if asciiArt == "" {
		return 0
	}
	maxWidth := 0
	for _, line := range strings.Split(asciiArt, "\n") {
		if w := utf8.RuneCountInString(line); w > maxWidth {
			maxWidth = w
		}
	}
	return maxWidth
}

// IsAscii 报告字符串是否只含 ASCII 字符（0-127）。
func IsAscii(str string) bool {
	for i := 0; i < len(str); i++ {
		if str[i] > 127 {
			return false
		}
	}
	return true
}

var (
	codePointCacheMu sync.Mutex
	codePointCache   = map[string][]rune{}
)

// ToCodePoints 把字符串拆成码点（对应 TS 的 Array.from(str)，按码点而非 UTF-16 码元）。
// 返回的切片是缓存共享的，调用方不得修改。
func ToCodePoints(str string) []rune {
	if IsAscii(str) {
		runes := make([]rune, len(str))
		for i := 0; i < len(str); i++ {
			runes[i] = rune(str[i])
		}
		return runes
	}

	cacheable := len(str) <= maxStringLengthToCache
	if cacheable {
		codePointCacheMu.Lock()
		if cached, ok := codePointCache[str]; ok {
			codePointCacheMu.Unlock()
			return cached
		}
		codePointCacheMu.Unlock()
	}

	result := []rune(str)
	if cacheable {
		codePointCacheMu.Lock()
		if len(codePointCache) >= lruBufferPerfCacheLimit {
			codePointCache = map[string][]rune{}
		}
		codePointCache[str] = result
		codePointCacheMu.Unlock()
	}
	return result
}

// CpLen 返回字符串的码点数量。
func CpLen(str string) int {
	if IsAscii(str) {
		return len(str)
	}
	return len(ToCodePoints(str))
}

// CpIndexToOffset 把码点下标换算成字节偏移（Go 侧切片用字节下标；TS 版本返回 UTF-16 偏移）。
func CpIndexToOffset(str string, cpIndex int) int {
	if cpIndex <= 0 {
		return 0
	}
	if IsAscii(str) {
		if cpIndex > len(str) {
			return len(str)
		}
		return cpIndex
	}
	count := 0
	for offset := range str {
		if count == cpIndex {
			return offset
		}
		count++
	}
	return len(str)
}

// CpSlice 按码点下标切片，语义同 JS 的 str.slice(start, end)（支持负下标）。
func CpSlice(str string, start int, end ...int) string {
	if IsAscii(str) {
		return sliceIndices(str, start, end...)
	}
	runes := ToCodePoints(str)
	return string(sliceGeneric(runes, start, end...))
}

func sliceIndices(str string, start int, end ...int) string {
	length := len(str)
	from, to := resolveSliceBounds(length, start, end...)
	return str[from:to]
}

func sliceGeneric[T any](values []T, start int, end ...int) []T {
	length := len(values)
	from, to := resolveSliceBounds(length, start, end...)
	return values[from:to]
}

// resolveSliceBounds 复刻 JS Array.prototype.slice 的下标归一化。
func resolveSliceBounds(length, start int, end ...int) (int, int) {
	from := start
	if from < 0 {
		from = length + from
	}
	if from < 0 {
		from = 0
	}
	if from > length {
		from = length
	}
	to := length
	if len(end) > 0 {
		to = end[0]
		if to < 0 {
			to = length + to
		}
		if to < 0 {
			to = 0
		}
		if to > length {
			to = length
		}
	}
	if to < from {
		to = from
	}
	return from, to
}

// unsafeRune 报告码点是否是要从显示文本里剔除的控制字符：
// C0（除 TAB/LF/CR）、C1、BiDi 控制符与零宽字符（保留 ZWJ/ZWNJ 以支持复合 emoji）。
func unsafeRune(r rune) bool {
	return (r >= 0x00 && r <= 0x08) ||
		r == 0x0B || r == 0x0C ||
		(r >= 0x0E && r <= 0x1F) ||
		(r >= 0x80 && r <= 0x9F) ||
		r == 0x200E || r == 0x200F ||
		(r >= 0x202A && r <= 0x202E) ||
		(r >= 0x2066 && r <= 0x2069) ||
		r == 0x200B || r == 0xFEFF
}

// StripUnsafeCharacters 剥离会破坏终端渲染的字符：ANSI/VT 序列、C0/C1 控制符、
// BiDi 控制符与零宽字符（保留 TAB/LF/CR、ZWJ、ZWNJ 与可打印 Unicode）。
func StripUnsafeCharacters(str string) string {
	strippedAnsi := ansi.Strip(str)

	// 先用字符集剔除 C0/C1 等，比多次替换更省，也避免 C1（如 0x90 DCS）
	// 被后续 VT 清理误当成序列开头而丢数据。
	var b strings.Builder
	b.Grow(len(strippedAnsi))
	for _, r := range strippedAnsi {
		if unsafeRune(r) {
			continue
		}
		b.WriteRune(r)
	}
	// 正则覆盖不到的残留 VT 序列再剥一次。
	return ansi.Strip(b.String())
}

// SanitizeForDisplay 清洗行内 UI 组件显示用的字符串：去 ANSI 与控制字符、
// 空白折叠为单个空格，并按 maxLength（码点数）截断加省略号。
func SanitizeForDisplay(str string, maxLength ...int) string {
	if str == "" {
		return ""
	}

	var b strings.Builder
	inSpace := false
	for _, r := range StripUnsafeCharacters(str) {
		if unicode.IsSpace(r) {
			if !inSpace {
				b.WriteByte(' ')
				inSpace = true
			}
			continue
		}
		inSpace = false
		b.WriteRune(r)
	}
	sanitized := b.String()

	if len(maxLength) > 0 && maxLength[0] > 0 {
		limit := maxLength[0]
		runes := []rune(sanitized)
		if len(runes) > limit {
			keep := limit - 3
			if keep < 0 {
				keep = 0
			}
			sanitized = string(runes[:keep]) + "..."
		}
	}

	return sanitized
}

// NormalizeEscapedNewlines 把转义写法的 \r\n 与 \n 还原为真实换行。
func NormalizeEscapedNewlines(value string) string {
	value = strings.ReplaceAll(value, `\r\n`, "\n")
	return strings.ReplaceAll(value, `\n`, "\n")
}

var (
	stringWidthMu   sync.Mutex
	stringWidthMemo = map[string]int{}
	// ambiguousWide 报告歧义宽度字符是否按两格计算。
	ambiguousWide bool
	// ambiguousWideCondition 是按两格计算歧义字符时的 runewidth 条件。
	ambiguousWideCondition = func() *runewidth.Condition {
		cond := runewidth.NewCondition()
		cond.EastAsianWidth = true
		return cond
	}()
)

// 泰文 SARA AM（U+0E33）与老挝文 SARA AM（U+0EB3）按 wcwidth 各占 1 列，
// 但它们是 SpacingMark，会被字素聚簇合并进前一个基字符而忽略宽度；
// 换成 1 列的空格保证各算一列。
var saraAmPattern = regexp.MustCompile(`[\x{0E33}\x{0EB3}]`)

// SetAmbiguousCharactersWide 配置歧义宽度字符（边框、省略号、箭头……）按一格还是两格计算。
//
// 多数终端按一格渲染，但部分终端与 CJK 字体按两格；按一格测量会让每一行边框
// 宽于终端而折行，增量渲染器随后在每次渲染留下上一帧的副本。
// 切换时必须清空宽度缓存，否则旧测量值会被继续复用。
func SetAmbiguousCharactersWide(wide bool) {
	stringWidthMu.Lock()
	defer stringWidthMu.Unlock()
	if wide == ambiguousWide {
		return
	}
	ambiguousWide = wide
	stringWidthMemo = map[string]int{}
}

// AreAmbiguousCharactersWide 报告歧义宽度字符当前是否按两格计算。
func AreAmbiguousCharactersWide() bool {
	stringWidthMu.Lock()
	defer stringWidthMu.Unlock()
	return ambiguousWide
}

// GetCachedStringWidth 返回字符串在终端占用的列数（带缓存，对应 TS 的 getCachedStringWidth）。
// 纯 ASCII 可打印单字符走常数快路径。
func GetCachedStringWidth(str string) int {
	if len(str) == 1 {
		code := str[0]
		if code >= 0x20 && code <= 0x7e {
			return 1
		}
	}

	stringWidthMu.Lock()
	if cached, ok := stringWidthMemo[str]; ok {
		stringWidthMu.Unlock()
		return cached
	}
	wide := ambiguousWide
	stringWidthMu.Unlock()

	width := measureStringWidth(str, wide)

	stringWidthMu.Lock()
	if len(stringWidthMemo) >= lruBufferPerfCacheLimit {
		stringWidthMemo = map[string]int{}
	}
	stringWidthMemo[str] = width
	stringWidthMu.Unlock()

	return width
}

// measureStringWidth 用 runewidth 计算显示宽度；异常输入回退为剥离 ANSI 后的码点数。
func measureStringWidth(str string, wide bool) (width int) {
	defer func() {
		if recovered := recover(); recovered != nil {
			// 某些字符会让宽度计算库崩溃时的兜底（参考 gemini-cli issue 16418）。
			width = len(ToCodePoints(ansi.Strip(str)))
		}
	}()

	cleaned := saraAmPattern.ReplaceAllString(str, " ")
	if wide {
		return ambiguousWideCondition.StringWidth(cleaned)
	}
	return runewidth.StringWidth(cleaned)
}

// ansiEscapePattern 等价于 TS 依赖的 ansi-regex：匹配 CSI、OSC 等转义序列。
var ansiEscapePattern = regexp.MustCompile("[\\x1b\\x9b][[\\]()#;?]*(?:(?:(?:[a-zA-Z\\d]*(?:;[a-zA-Z\\d/#&.:=?%@~_-]*)*)?\\x07)|(?:(?:\\d{1,4}(?:;\\d{0,4})*)?[\\dA-PR-TZcf-nq-uy=><~]))")

// jsonEscapeAnsiSequence 与 TS 的 JSON.stringify(match).slice(1, -1) 等价：
// 去掉首尾引号，其余控制字符转成 \uXXXX。
func jsonEscapeAnsiSequence(match string) string {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(match); err != nil {
		return match
	}
	encoded := strings.TrimSuffix(buf.String(), "\n")
	if len(encoded) >= 2 {
		encoded = encoded[1 : len(encoded)-1]
	}
	return encoded
}

// EscapeAnsiCtrlCodes 递归转义 JSON 结构里的 ANSI 控制序列（字符串、[]any、map[string]any）。
//
// 采用 copy-on-write：没有任何值需要转义时返回原值本身。
// shortcut: 只递归 string / []any / map[string]any，typed struct 原样返回；
// 需要时再补反射遍历。
func EscapeAnsiCtrlCodes[T any](obj T) T {
	escaped, changed := escapeAnsiValue(any(obj))
	if !changed {
		return obj
	}
	if out, ok := escaped.(T); ok {
		return out
	}
	return obj
}

func escapeAnsiValue(value any) (any, bool) {
	switch typed := value.(type) {
	case string:
		if !ansiEscapePattern.MatchString(typed) {
			return typed, false
		}
		return ansiEscapePattern.ReplaceAllStringFunc(typed, jsonEscapeAnsiSequence), true
	case nil:
		return nil, false
	case []any:
		var copied []any
		for i, item := range typed {
			escaped, changed := escapeAnsiValue(item)
			if changed {
				if copied == nil {
					copied = append([]any{}, typed...)
				}
				copied[i] = escaped
			}
		}
		if copied == nil {
			return typed, false
		}
		return copied, true
	case map[string]any:
		var copied map[string]any
		for key, item := range typed {
			escaped, changed := escapeAnsiValue(item)
			if changed {
				if copied == nil {
					copied = make(map[string]any, len(typed))
					for k, v := range typed {
						copied[k] = v
					}
				}
				copied[key] = escaped
			}
		}
		if copied == nil {
			return typed, false
		}
		return copied, true
	default:
		return value, false
	}
}
