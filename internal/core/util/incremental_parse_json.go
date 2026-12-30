// 增量 JSON 解析：完整 JSON 直接解析，截断中的 JSON 尽量解析出已出现的部分。
//
// 来源：core/util/incrementalParseJson.ts
package util

import (
	"encoding/json"
	"strings"
)

// IncrementalParseJSON 返回 (是否完整合法, 解析结果)。
// 不完整时第二个值尽量包含已解析的前缀；完全无法解析时为 map[string]any{}。
func IncrementalParseJSON(raw string) (bool, any) {
	var value any
	if err := json.Unmarshal([]byte(raw), &value); err == nil {
		return true, value
	}
	parsed, ok := parsePartialJSON(strings.TrimSpace(raw))
	if !ok {
		return false, map[string]any{}
	}
	return false, parsed
}

type partialParser struct {
	text string
	pos  int
}

func parsePartialJSON(text string) (any, bool) {
	if text == "" {
		return nil, false
	}
	parser := &partialParser{text: text}
	value, ok := parser.parseValue()
	if !ok {
		return nil, false
	}
	parser.skipSpace()
	if parser.pos != len(parser.text) {
		return nil, false
	}
	return value, true
}

func (p *partialParser) skipSpace() {
	for p.pos < len(p.text) {
		switch p.text[p.pos] {
		case ' ', '\t', '\n', '\r':
			p.pos++
		default:
			return
		}
	}
}

func (p *partialParser) eof() bool { return p.pos >= len(p.text) }

func (p *partialParser) parseValue() (any, bool) {
	p.skipSpace()
	if p.eof() {
		return nil, false
	}
	switch p.text[p.pos] {
	case '{':
		return p.parseObject()
	case '[':
		return p.parseArray()
	case '"':
		return p.parseString()
	case 't':
		return p.parseLiteral("true", true)
	case 'f':
		return p.parseLiteral("false", false)
	case 'n':
		return p.parseLiteral("null", nil)
	}
	if p.text[p.pos] == '-' || (p.text[p.pos] >= '0' && p.text[p.pos] <= '9') {
		return p.parseNumber()
	}
	return nil, false
}

func (p *partialParser) parseLiteral(literal string, value any) (any, bool) {
	if strings.HasPrefix(p.text[p.pos:], literal) {
		p.pos += len(literal)
		return value, true
	}
	return nil, false
}

func (p *partialParser) parseNumber() (any, bool) {
	start := p.pos
	for p.pos < len(p.text) {
		c := p.text[p.pos]
		if (c >= '0' && c <= '9') || c == '-' || c == '+' || c == '.' || c == 'e' || c == 'E' {
			p.pos++
			continue
		}
		break
	}
	token := p.text[start:p.pos]
	var number json.Number
	if err := json.Unmarshal([]byte(token), &number); err != nil {
		return nil, false
	}
	// 与 json.Unmarshal 对 any 的结果一致：数字是 float64。
	f, err := number.Float64()
	if err != nil {
		return token, true
	}
	return f, true
}

func (p *partialParser) parseString() (any, bool) {
	// 找到闭合引号；未闭合时退化为到文本末尾。
	p.pos++ // 跳过起始引号
	var builder strings.Builder
	for p.pos < len(p.text) {
		c := p.text[p.pos]
		if c == '"' {
			p.pos++
			return builder.String(), true
		}
		if c == '\\' {
			if p.pos+1 >= len(p.text) {
				p.pos = len(p.text)
				return builder.String(), true
			}
			var decoded string
			if err := json.Unmarshal([]byte(p.text[p.pos:p.pos+2]), &decoded); err == nil {
				builder.WriteString(decoded)
				p.pos += 2
				continue
			}
			if p.text[p.pos+1] == 'u' && p.pos+6 <= len(p.text) {
				if err := json.Unmarshal([]byte(`"`+p.text[p.pos:p.pos+6]+`"`), &decoded); err == nil {
					builder.WriteString(decoded)
					p.pos += 6
					continue
				}
			}
			return nil, false
		}
		builder.WriteByte(c)
		p.pos++
	}
	// 没有闭合引号：保留已出现的内容，容忍截断。
	return builder.String(), true
}

func (p *partialParser) parseObject() (any, bool) {
	p.pos++ // '{'
	result := map[string]any{}
	for {
		p.skipSpace()
		if p.eof() {
			return result, true
		}
		if p.text[p.pos] == '}' {
			p.pos++
			return result, true
		}
		if p.text[p.pos] != '"' {
			return nil, false
		}
		keyValue, ok := p.parseString()
		if !ok {
			return nil, false
		}
		key := keyValue.(string)
		p.skipSpace()
		if p.eof() || p.text[p.pos] != ':' {
			return nil, false
		}
		p.pos++
		p.skipSpace()
		if p.eof() {
			// 值还没出现就被截断：省略该键。
			return result, true
		}
		value, ok := p.parseValue()
		if !ok {
			return nil, false
		}
		result[key] = value
		p.skipSpace()
		if p.eof() {
			return result, true
		}
		if p.text[p.pos] == ',' {
			p.pos++
			continue
		}
		if p.text[p.pos] == '}' {
			p.pos++
			return result, true
		}
		return nil, false
	}
}

func (p *partialParser) parseArray() (any, bool) {
	p.pos++ // '['
	result := []any{}
	for {
		p.skipSpace()
		if p.eof() {
			return result, true
		}
		if p.text[p.pos] == ']' {
			p.pos++
			return result, true
		}
		value, ok := p.parseValue()
		if !ok {
			return nil, false
		}
		result = append(result, value)
		p.skipSpace()
		if p.eof() {
			return result, true
		}
		if p.text[p.pos] == ',' {
			p.pos++
			continue
		}
		if p.text[p.pos] == ']' {
			p.pos++
			return result, true
		}
		return nil, false
	}
}
