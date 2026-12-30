// PDF 值模型与值解析器：名称、引用、字典、数组、字符串与数值/关键字的解析。
// 来源：core/tools/pdfValue.ts
package tools

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"
)

// PdfName 是 PDF 名称对象 `/Name`。
type PdfName struct {
	Name string
}

// PdfRef 是间接引用 `n g R`（此处只保留对象号）。
type PdfRef struct {
	Ref int
}

// PdfDict 是 PDF 字典对象。
type PdfDict map[string]any

// PdfObject 是对象值及其可选数据流。
type PdfObject struct {
	Value  any
	Stream []byte
}

// PDFWhitespace 是 PDF 空白字节集合。
var PDFWhitespace = map[byte]bool{
	0x00: true, 0x09: true, 0x0a: true, 0x0c: true, 0x0d: true, 0x20: true,
}

// PDFDelimiters 是 PDF 定界符字节集合。
var PDFDelimiters = map[byte]bool{
	0x28: true, 0x29: true, 0x3c: true, 0x3e: true, 0x5b: true, 0x5d: true,
	0x7b: true, 0x7d: true, 0x2f: true, 0x25: true,
}

// IsNameLike 判断值是否为 PdfName 或具有 string name 字段的同类对象。
func IsNameLike(value any) (string, bool) {
	switch v := value.(type) {
	case PdfName:
		return v.Name, true
	case *PdfName:
		if v != nil {
			return v.Name, true
		}
	}
	return "", false
}

// IsName 判断值是否为指定名称。
func IsName(value any, name string) bool {
	got, ok := IsNameLike(value)
	return ok && got == name
}

// DictOf 在值是字典时返回其 PdfDict。
func DictOf(value any) (PdfDict, bool) {
	switch v := value.(type) {
	case PdfDict:
		return v, v != nil
	case map[string]any:
		return PdfDict(v), v != nil
	}
	return nil, false
}

// ResolveValue 若值是间接引用则从对象表取出目标值，否则原样返回。
func ResolveValue(objects map[int]PdfObject, value any) any {
	if ref, ok := value.(PdfRef); ok {
		if obj, exists := objects[ref.Ref]; exists {
			return obj.Value
		}
		return nil
	}
	if ref, ok := value.(*PdfRef); ok && ref != nil {
		if obj, exists := objects[ref.Ref]; exists {
			return obj.Value
		}
		return nil
	}
	return value
}

// ResolveObject 若值是间接引用则返回目标对象。
func ResolveObject(objects map[int]PdfObject, value any) *PdfObject {
	var ref PdfRef
	switch v := value.(type) {
	case PdfRef:
		ref = v
	case *PdfRef:
		if v == nil {
			return nil
		}
		ref = *v
	default:
		return nil
	}
	obj, ok := objects[ref.Ref]
	if !ok {
		return nil
	}
	return &obj
}

// ValueParser 是一次在文本上扫描 PDF 值的游标。Text 以 latin1 解码为字节串（每字节一字符）。
type ValueParser struct {
	Text string
	Pos  int
}

// NewValueParser 创建解析器。
func NewValueParser(text string, pos int) *ValueParser {
	return &ValueParser{Text: text, Pos: pos}
}

func (p *ValueParser) skipWhitespaceAndComments() {
	for p.Pos < len(p.Text) {
		code := p.Text[p.Pos]
		if PDFWhitespace[code] {
			p.Pos++
			continue
		}
		if code == 0x25 {
			for p.Pos < len(p.Text) && p.Text[p.Pos] != 0x0a && p.Text[p.Pos] != 0x0d {
				p.Pos++
			}
			continue
		}
		break
	}
}

// ParseValue 解析下一个 PDF 值。
func (p *ValueParser) ParseValue() any {
	p.skipWhitespaceAndComments()
	if p.Pos >= len(p.Text) {
		return nil
	}
	ch := p.Text[p.Pos]
	switch ch {
	case '<':
		if p.Pos+1 < len(p.Text) && p.Text[p.Pos+1] == '<' {
			return p.parseDict()
		}
		return p.ParseHexString()
	case '[':
		return p.parseArray()
	case '(':
		return p.ParseLiteralString()
	case '/':
		return p.parseName()
	case ']':
		p.Pos++
		return nil
	}
	return p.parseNumberOrKeyword()
}

func (p *ValueParser) parseDict() PdfDict {
	p.Pos += 2
	dict := PdfDict{}
	for p.Pos < len(p.Text) {
		p.skipWhitespaceAndComments()
		if p.Pos >= len(p.Text) {
			break
		}
		if strings.HasPrefix(p.Text[p.Pos:], ">>") {
			p.Pos += 2
			break
		}
		if p.Text[p.Pos] != '/' {
			p.Pos++
			continue
		}
		key := p.parseName().Name
		if p.Pos < len(p.Text) && strings.HasPrefix(p.Text[p.Pos:], ">>") {
			dict[key] = nil
			continue
		}
		dict[key] = p.ParseValue()
	}
	return dict
}

func (p *ValueParser) parseArray() []any {
	p.Pos++
	items := []any{}
	for p.Pos < len(p.Text) {
		p.skipWhitespaceAndComments()
		if p.Pos < len(p.Text) && p.Text[p.Pos] == ']' {
			p.Pos++
			break
		}
		items = append(items, p.ParseValue())
	}
	return items
}

func (p *ValueParser) parseName() PdfName {
	p.Pos++
	var name strings.Builder
	for p.Pos < len(p.Text) {
		code := p.Text[p.Pos]
		if PDFWhitespace[code] || PDFDelimiters[code] {
			break
		}
		if code == 0x23 && p.Pos+2 < len(p.Text) {
			hex := p.Text[p.Pos+1 : p.Pos+3]
			if isHex2(hex) {
				n, _ := strconv.ParseUint(hex, 16, 16)
				name.WriteByte(byte(n))
				p.Pos += 3
				continue
			}
		}
		name.WriteByte(code)
		p.Pos++
	}
	return PdfName{Name: name.String()}
}

func isHex2(s string) bool {
	if len(s) != 2 {
		return false
	}
	for i := 0; i < 2; i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func (p *ValueParser) decodeEscape(esc byte) (value int, skip bool) {
	switch esc {
	case 'n':
		return 0x0a, false
	case 'r':
		return 0x0d, false
	case 't':
		return 0x09, false
	case 'b':
		return 0x08, false
	case 'f':
		return 0x0c, false
	case '\n':
		return 0, true
	case '\r':
		if p.Pos+1 < len(p.Text) && p.Text[p.Pos+1] == '\n' {
			p.Pos++
		}
		return 0, true
	}
	if esc >= '0' && esc <= '7' {
		octal := string(esc)
		p.Pos++
		for i := 0; i < 2; i++ {
			if p.Pos < len(p.Text) && p.Text[p.Pos] >= '0' && p.Text[p.Pos] <= '7' {
				octal += string(p.Text[p.Pos])
				p.Pos++
			} else {
				break
			}
		}
		n, _ := strconv.ParseInt(octal, 8, 32)
		return int(n) & 0xff, false
	}
	return int(esc) & 0xff, false
}

// ParseLiteralString 解析 PDF 字面字符串 `(...)` 为原始字节。
func (p *ValueParser) ParseLiteralString() []byte {
	p.Pos++
	bytesOut := make([]byte, 0)
	depth := 1
	for p.Pos < len(p.Text) {
		ch := p.Text[p.Pos]
		if ch == '\\' {
			p.Pos++
			if p.Pos >= len(p.Text) {
				break
			}
			value, skip := p.decodeEscape(p.Text[p.Pos])
			if skip {
				p.Pos++
				continue
			}
			bytesOut = append(bytesOut, byte(value))
			p.Pos++
			continue
		}
		if ch == '(' {
			depth++
		} else if ch == ')' {
			depth--
			p.Pos++
			if depth == 0 {
				break
			}
			bytesOut = append(bytesOut, 0x29)
			continue
		}
		bytesOut = append(bytesOut, p.Text[p.Pos])
		p.Pos++
	}
	return bytesOut
}

// ParseHexString 解析十六进制字符串 `<...>` 为字节。
func (p *ValueParser) ParseHexString() []byte {
	p.Pos++
	var hex strings.Builder
	for p.Pos < len(p.Text) && p.Text[p.Pos] != '>' {
		ch := p.Text[p.Pos]
		p.Pos++
		if (ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F') {
			hex.WriteByte(ch)
		}
	}
	if p.Pos < len(p.Text) && p.Text[p.Pos] == '>' {
		p.Pos++
	}
	s := hex.String()
	if len(s)%2 == 1 {
		s += "0"
	}
	out := make([]byte, len(s)/2)
	for i := 0; i < len(out); i++ {
		n, _ := strconv.ParseUint(s[i*2:i*2+2], 16, 8)
		out[i] = byte(n)
	}
	return out
}

var pdfNumberPattern = regexp.MustCompile(`^[+-]?(?:\d+\.?\d*|\.\d+)$`)

func (p *ValueParser) parseNumberOrKeyword() any {
	start := p.Pos
	for p.Pos < len(p.Text) {
		code := p.Text[p.Pos]
		if PDFWhitespace[code] || PDFDelimiters[code] {
			break
		}
		p.Pos++
	}
	token := p.Text[start:p.Pos]
	switch token {
	case "true":
		return true
	case "false":
		return false
	case "null":
		return nil
	}
	if !pdfNumberPattern.MatchString(token) {
		return nil
	}
	value, _ := strconv.ParseFloat(token, 64)
	if value != float64(int64(value)) {
		return value
	}
	return p.tryReference(int64(value))
}

func (p *ValueParser) tryReference(value int64) any {
	saved := p.Pos
	p.skipWhitespaceAndComments()
	genStart := p.Pos
	for p.Pos < len(p.Text) && p.Text[p.Pos] >= '0' && p.Text[p.Pos] <= '9' {
		p.Pos++
	}
	if p.Pos > genStart {
		p.skipWhitespaceAndComments()
		var next byte
		hasNext := p.Pos+1 < len(p.Text)
		if hasNext {
			next = p.Text[p.Pos+1]
		}
		boundary := !hasNext || PDFWhitespace[next] || PDFDelimiters[next]
		if p.Pos < len(p.Text) && p.Text[p.Pos] == 'R' && boundary {
			p.Pos++
			return PdfRef{Ref: int(value)}
		}
	}
	p.Pos = saved
	return float64(value)
}

// latin1String 把字节流按 latin1 映射为字符串，便于按单字节游标扫描。
func latin1String(data []byte) string {
	var b bytes.Buffer
	b.Grow(len(data))
	for _, c := range data {
		b.WriteRune(rune(c))
	}
	return b.String()
}
