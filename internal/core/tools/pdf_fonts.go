// PDF 字体解码：ToUnicode CMap（codespacerange/bfchar/bfrange）、Differences 与 WinAnsi 回退。
// 来源：core/tools/pdfFonts.ts
package tools

import (
	"bytes"
	"encoding/hex"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
)

// FontDecoder 把内容流中的字符串字节按字体编码解码为文本。
type FontDecoder struct {
	CodeLength int
	Decode     func(bytes []byte) string
}

type toUnicodeMap struct {
	Map        map[string]string
	CodeLength int
}

var glyphNames = map[string]string{
	"space": " ", "exclam": "!", "quotedbl": `"`, "numbersign": "#",
	"dollar": "$", "percent": "%", "ampersand": "&", "quotesingle": "'",
	"parenleft": "(", "parenright": ")", "asterisk": "*", "plus": "+",
	"comma": ",", "hyphen": "-", "period": ".", "slash": "/",
	"zero": "0", "one": "1", "two": "2", "three": "3", "four": "4",
	"five": "5", "six": "6", "seven": "7", "eight": "8", "nine": "9",
	"colon": ":", "semicolon": ";", "less": "<", "equal": "=", "greater": ">",
	"question": "?", "at": "@", "bracketleft": "[", "backslash": `\`,
	"bracketright": "]", "asciicircum": "^", "underscore": "_", "grave": "`",
	"braceleft": "{", "bar": "|", "braceright": "}", "asciitilde": "~",
	"quoteleft": "\u2018", "quoteright": "\u2019",
	"quotedblleft": "\u201c", "quotedblright": "\u201d",
	"endash": "\u2013", "emdash": "\u2014", "bullet": "\u2022", "ellipsis": "\u2026",
	"fi": "fi", "fl": "fl", "ff": "ff", "ffi": "ffi", "ffl": "ffl", "nbspace": " ",
}

var cp1252 = map[byte]rune{
	0x80: 0x20ac, 0x82: 0x201a, 0x83: 0x0192, 0x84: 0x201e, 0x85: 0x2026,
	0x86: 0x2020, 0x87: 0x2021, 0x88: 0x02c6, 0x89: 0x2030, 0x8a: 0x0160,
	0x8b: 0x2039, 0x8c: 0x0152, 0x8e: 0x017d, 0x91: 0x2018, 0x92: 0x2019,
	0x93: 0x201c, 0x94: 0x201d, 0x95: 0x2022, 0x96: 0x2013, 0x97: 0x2014,
	0x98: 0x02dc, 0x99: 0x2122, 0x9a: 0x0161, 0x9b: 0x203a, 0x9c: 0x0153,
	0x9e: 0x017e, 0x9f: 0x0178,
}

var uniGlyphRe = regexp.MustCompile(`^uni([0-9A-Fa-f]{4})$`)
var uGlyphRe = regexp.MustCompile(`^u([0-9A-Fa-f]{4,6})$`)

func glyphNameToUnicode(name string) (string, bool) {
	if len(name) == 1 {
		return name, true
	}
	if mapped, ok := glyphNames[name]; ok {
		return mapped, true
	}
	if m := uniGlyphRe.FindStringSubmatch(name); m != nil {
		n, _ := strconv.ParseUint(m[1], 16, 32)
		return string(rune(n)), true
	}
	if m := uGlyphRe.FindStringSubmatch(name); m != nil {
		n, _ := strconv.ParseUint(m[1], 16, 32)
		return string(rune(n)), true
	}
	return "", false
}

func winAnsiChar(b byte) string {
	if mapped, ok := cp1252[b]; ok {
		return string(mapped)
	}
	return string(rune(b))
}

func decodeUtf16Be(hexStr string) string {
	if len(hexStr)%2 == 1 {
		hexStr += "0"
	}
	data, err := hex.DecodeString(hexStr)
	if err != nil {
		return ""
	}
	units := make([]uint16, 0, len(data)/2)
	for i := 0; i+1 < len(data); i += 2 {
		units = append(units, uint16(data[i])<<8|uint16(data[i+1]))
	}
	var b strings.Builder
	for _, r := range utf16.Decode(units) {
		b.WriteRune(r)
	}
	if len(data) == 1 {
		b.WriteRune(rune(data[0]))
	}
	return b.String()
}

func codeKey(code int, width int) string {
	s := strings.ToUpper(strconv.FormatInt(int64(code), 16))
	if len(s) < width {
		s = strings.Repeat("0", width-len(s)) + s
	}
	return s
}

var codeSpaceBlockRe = regexp.MustCompile(`(?s)begincodespacerange(.*?)endcodespacerange`)
var codeSpacePairRe = regexp.MustCompile(`<([0-9A-Fa-f]+)>\s*<([0-9A-Fa-f]+)>`)

func parseCodeSpaces(text string) int {
	codeLength := 1
	for _, block := range codeSpaceBlockRe.FindAllStringSubmatch(text, -1) {
		if pair := codeSpacePairRe.FindStringSubmatch(block[1]); pair != nil {
			codeLength = max(1, (len(pair[1])+1)/2)
		}
	}
	return codeLength
}

var bfCharBlockRe = regexp.MustCompile(`(?s)beginbfchar(.*?)endbfchar`)
var bfCharPairRe = regexp.MustCompile(`<([0-9A-Fa-f]+)>\s*<([0-9A-Fa-f]*)>`)

func parseBfChar(text string, m map[string]string, currentCodeLength int) int {
	codeLength := currentCodeLength
	for _, block := range bfCharBlockRe.FindAllStringSubmatch(text, -1) {
		for _, pair := range bfCharPairRe.FindAllStringSubmatch(block[1], -1) {
			codeLength = max(codeLength, (len(pair[1])+1)/2)
			m[strings.ToUpper(pair[1])] = decodeUtf16Be(pair[2])
		}
	}
	return codeLength
}

var arrayHexItemsRe = regexp.MustCompile(`<([0-9A-Fa-f]*)>`)

func addRangeMap(m map[string]string, lo, hi, width int, target string) {
	isArray := strings.HasPrefix(target, "[")
	var items []string
	if isArray {
		for _, item := range arrayHexItemsRe.FindAllStringSubmatch(target, -1) {
			items = append(items, item[1])
		}
	}
	var baseBytes []byte
	if !isArray {
		hexStr := target
		if len(hexStr)%2 == 1 {
			hexStr += "0"
		}
		baseBytes, _ = hex.DecodeString(hexStr)
	}
	for code := lo; code <= hi; code++ {
		var value string
		if isArray {
			index := code - lo
			if index >= len(items) {
				break
			}
			value = decodeUtf16Be(items[index])
		} else {
			bytesOut := append([]byte(nil), baseBytes...)
			carry := code - lo
			for i := len(bytesOut) - 1; i >= 0 && carry > 0; i-- {
				next := int(bytesOut[i]) + carry
				bytesOut[i] = byte(next & 0xff)
				carry = next >> 8
			}
			value = decodeUtf16Be(hex.EncodeToString(bytesOut))
		}
		m[codeKey(code, width)] = value
	}
}

var bfRangeBlockRe = regexp.MustCompile(`(?s)beginbfrange(.*?)endbfrange`)
var bfRangeItemRe = regexp.MustCompile(`<([0-9A-Fa-f]+)>\s*<([0-9A-Fa-f]+)>\s*(?:<([0-9A-Fa-f]*)>|\[(.*?)\])`)

func parseBfRange(text string, m map[string]string, currentCodeLength int) int {
	codeLength := currentCodeLength
	for _, block := range bfRangeBlockRe.FindAllStringSubmatch(text, -1) {
		for _, r := range bfRangeItemRe.FindAllStringSubmatch(block[1], -1) {
			lo, _ := strconv.ParseInt(r[1], 16, 64)
			hi, _ := strconv.ParseInt(r[2], 16, 64)
			codeLength = max(codeLength, (len(r[1])+1)/2)
			if hi < lo || hi-lo > 65_535 {
				continue
			}
			target := r[3]
			if r[4] != "" {
				target = "[" + r[4] + "]"
			}
			addRangeMap(m, int(lo), int(hi), len(r[1]), target)
		}
	}
	return codeLength
}

func parseToUnicode(data []byte) toUnicodeMap {
	text := latin1String(data)
	m := map[string]string{}
	codeLength := parseCodeSpaces(text)
	codeLength = parseBfChar(text, m, codeLength)
	codeLength = parseBfRange(text, m, codeLength)
	return toUnicodeMap{Map: m, CodeLength: codeLength}
}

func parseDifferences(encodingDict PdfDict, objects map[int]PdfObject) map[int]string {
	differences := map[int]string{}
	diffs := ResolveValue(objects, encodingDict["Differences"])
	items, ok := diffs.([]any)
	if !ok {
		return differences
	}
	code := 0
	for _, item := range items {
		switch v := item.(type) {
		case float64:
			code = int(v)
		case int:
			code = v
		case int64:
			code = int(v)
		default:
			if name, ok := IsNameLike(item); ok {
				if ch, ok := glyphNameToUnicode(name); ok {
					differences[code] = ch
				}
				code++
			}
		}
	}
	return differences
}

// BuildFontDecoder 为字体对象构建解码器：优先 ToUnicode CMap，其次 Differences/WinAnsi。
func BuildFontDecoder(objects map[int]PdfObject, fontValue any) FontDecoder {
	fontDict, hasFontDict := DictOf(ResolveValue(objects, fontValue))
	var toUnicode *toUnicodeMap
	codeLength := 1
	differences := map[int]string{}
	if hasFontDict {
		if IsName(fontDict["Subtype"], "Type0") {
			codeLength = 2
		}
		if toUnicodeObj := ResolveObject(objects, fontDict["ToUnicode"]); toUnicodeObj != nil && len(toUnicodeObj.Stream) > 0 {
			parsed := parseToUnicode(DecodeStream(*toUnicodeObj))
			toUnicode = &parsed
			codeLength = parsed.CodeLength
		}
		if encodingDict, ok := DictOf(ResolveValue(objects, fontDict["Encoding"])); ok {
			differences = parseDifferences(encodingDict, objects)
		}
	}
	return FontDecoder{
		CodeLength: codeLength,
		Decode: func(data []byte) string {
			var out strings.Builder
			for i := 0; i < len(data); i += codeLength {
				end := min(i+codeLength, len(data))
				chunk := data[i:end]
				if len(chunk) == 0 {
					break
				}
				key := strings.ToUpper(hex.EncodeToString(chunk))
				if toUnicode != nil {
					if mapped, ok := toUnicode.Map[key]; ok {
						out.WriteString(mapped)
						continue
					}
				}
				if codeLength == 1 {
					if mapped, ok := differences[int(chunk[0])]; ok {
						out.WriteString(mapped)
					} else {
						out.WriteString(winAnsiChar(chunk[0]))
					}
				} else {
					// 没有 ToUnicode 条目的 CID 字形没有已知字符，用替换符保留位置。
					out.WriteString("\ufffd")
				}
			}
			return out.String()
		},
	}
}

// LATIN1_FALLBACK 是无字体信息时按 WinAnsi 解码的兜底解码器。
var LATIN1_FALLBACK = FontDecoder{
	CodeLength: 1,
	Decode: func(data []byte) string {
		var b bytes.Buffer
		for _, c := range data {
			b.WriteString(winAnsiChar(c))
		}
		return b.String()
	},
}
