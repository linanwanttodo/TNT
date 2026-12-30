// 文本小工具：首字母大写、反转义、SVG 转义与 kebab-case 转换。
//
// 来源：core/util/text.ts
package util

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// CapitalizeFirstLetter 把字符串首字符转为大写；空串返回空串。
func CapitalizeFirstLetter(val string) string {
	if val == "" {
		return ""
	}
	r, size := utf8.DecodeRuneInString(val)
	return string(unicode.ToUpper(r)) + val[size:]
}

var (
	escapedCharRe    = regexp.MustCompile(`\\(n|t|r|\\|"|')`)
	kebabCamelRe     = regexp.MustCompile(`([a-z0-9])([A-Z])`)
	kebabSeparatorRe = regexp.MustCompile(`[\s_]+`)
	themeParenRe     = regexp.MustCompile(`[()]`)
	svgEscaper       = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;", "\n", `\n`, "\t", `\t`, "\r", `\r`)
)

// ReplaceEscapedCharacters 把字面量转义序列（\n \t \r \\ \" \'）还原为真实字符。
func ReplaceEscapedCharacters(str string) string {
	return escapedCharRe.ReplaceAllStringFunc(str, func(match string) string {
		switch match[1] {
		case 'n':
			return "\n"
		case 't':
			return "\t"
		case 'r':
			return "\r"
		case '\\':
			return "\\"
		case '"':
			return `"`
		case '\'':
			return "'"
		default:
			return match
		}
	})
}

// EscapeForSVG 按 SVG 文本节点需要转义实体与空白控制字符（& 必须最先处理）。
func EscapeForSVG(text string) string {
	return svgEscaper.Replace(text)
}

// KebabOfStr 把 camelCase/PascalCase/空格/下划线转成 kebab-case 并小写。
func KebabOfStr(str string) string {
	s := kebabCamelRe.ReplaceAllString(str, "$1-$2")
	s = kebabSeparatorRe.ReplaceAllString(s, "-")
	return strings.ToLower(s)
}

// KebabOfThemeStr 只做小写、空格/下划线转短横线并去掉括号，不拆 camelCase。
func KebabOfThemeStr(str string) string {
	s := strings.ToLower(str)
	s = kebabSeparatorRe.ReplaceAllString(s, "-")
	return themeParenRe.ReplaceAllString(s, "")
}
