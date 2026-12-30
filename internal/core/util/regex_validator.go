// ripgrep 正则校验与清洗：修正常见转义问题并把可疑模式作为 warning 返回。
//
// 来源：core/util/regexValidator.ts
package util

import (
	"fmt"
	"regexp"
	"strings"
)

// RegexValidationResult 是校验结果。
type RegexValidationResult struct {
	IsValid        bool   `json:"isValid"`
	SanitizedQuery string `json:"sanitizedQuery,omitempty"`
	Error          string `json:"error,omitempty"`
	Warning        string `json:"warning,omitempty"`
}

// ValidateAndSanitizeRegex 校验正则并尝试修复常见问题（三连反斜杠、原始制表符/换行）。
func ValidateAndSanitizeRegex(query string) RegexValidationResult {
	sanitizedQuery := query
	var warnings []string

	// 三连反斜杠会破坏参数解析，修正为两个反斜杠。
	if strings.Contains(query, `\\\`) {
		sanitizedQuery = strings.ReplaceAll(sanitizedQuery, `\\\`, `\\`)
		warnings = append(warnings, "Fixed: Triple backslash sequences may cause parsing errors")
	}

	// 未转义的括号只警告不自动修复，避免破坏有意的正则结构。
	if hasUnescapedBracket(sanitizedQuery) {
		warnings = append(warnings, "Warning: Unescaped brackets or parentheses")
	}
	if hasUnescapedNonQuantifierBrace(sanitizedQuery) {
		warnings = append(warnings, "Warning: Unescaped braces that don't appear to be quantifiers")
	}

	// 原始制表符/换行符需要转义。
	if strings.ContainsAny(sanitizedQuery, "\t\n\r") {
		sanitizedQuery = strings.NewReplacer("\t", `\t`, "\n", `\n`, "\r", `\r`).Replace(sanitizedQuery)
		warnings = append(warnings, "Fixed: Raw whitespace characters should be escaped")
	}

	// 用 Go 的 RE2 编译可见问题（JS 支持而 RE2 不支持的语法也会被标为“可能有语法问题”）。
	if _, err := regexp.Compile(sanitizedQuery); err != nil {
		warnings = append(warnings, fmt.Sprintf("Pattern may have syntax issues: %v", err))
	}

	if regexp.MustCompile(`\\[0-7]{3}`).MatchString(sanitizedQuery) {
		warnings = append(warnings, "Octal escape sequences may not work as expected in ripgrep")
	}
	if regexp.MustCompile(`\(\?[<!=]`).MatchString(sanitizedQuery) {
		warnings = append(warnings, "Lookahead/lookbehind assertions require ripgrep to be compiled with PCRE2")
	}

	warning := ""
	if len(warnings) > 0 {
		warning = strings.Join(warnings, "; ")
	}
	return RegexValidationResult{
		IsValid:        true,
		SanitizedQuery: sanitizedQuery,
		Warning:        warning,
	}
}

// hasUnescapedBracket 判断是否存在前面没有反斜杠的 []() 字符。
func hasUnescapedBracket(s string) bool {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '[', ']', '(', ')':
			if i == 0 || s[i-1] != '\\' {
				return true
			}
		}
	}
	return false
}

// hasUnescapedNonQuantifierBrace 判断是否有像 `{foo` 这样不像量词的未转义左花括号。
func hasUnescapedNonQuantifierBrace(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] != '{' {
			continue
		}
		if i > 0 && s[i-1] == '\\' {
			continue
		}
		// 后面若是 [0-9,}]*\} 则是量词，例如 {2,4} 或 {3}。
		quantifier := false
		for j := i + 1; j < len(s); j++ {
			c := s[j]
			if c == '}' {
				quantifier = true
				break
			}
			if !(c >= '0' && c <= '9') && c != ',' {
				break
			}
		}
		if !quantifier {
			return true
		}
	}
	return false
}

// EscapeLiteralForRegex 转义字面量字符串里的正则元字符。
func EscapeLiteralForRegex(literal string) string {
	var b strings.Builder
	b.Grow(len(literal))
	for _, r := range literal {
		switch r {
		case '.', '*', '+', '?', '^', '$', '{', '}', '(', ')', '|', '[', ']', '\\':
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

var (
	literalUnescapedMetachars = regexp.MustCompile(`[.*+?^${}()|\[\]]`)
	literalEscapedMetachars   = regexp.MustCompile(`\\[.*+?^${}()|\[\]\\]`)
	literalEscapeSequences    = regexp.MustCompile(`\\[dws]`)
	literalQuantifiers        = regexp.MustCompile(`\{[0-9,]+\}`)
	literalBracketPattern     = regexp.MustCompile(`\[[^\]]*\]`)
)

// LooksLikeLiteralSearch 判断查询更像字面量搜索而不是有意的正则。
func LooksLikeLiteralSearch(query string) bool {
	hasUnescapedMetachars := literalUnescapedMetachars.MatchString(query)
	hasEscapedMetachars := literalEscapedMetachars.MatchString(query)

	hasEscapeSequences := literalEscapeSequences.MatchString(query)
	hasQuantifiers := literalQuantifiers.MatchString(query)

	hasCharacterClasses := false
	for _, bracket := range literalBracketPattern.FindAllString(query, -1) {
		inside := bracket[1 : len(bracket)-1]
		if strings.Contains(inside, "-") || len(inside) > 1 || strings.HasPrefix(inside, "^") {
			hasCharacterClasses = true
			break
		}
	}

	hasRegexConstructs := hasEscapeSequences || hasQuantifiers || hasCharacterClasses
	return hasUnescapedMetachars && !hasEscapedMetachars && !hasRegexConstructs
}

// PreparedQuery 是发送给 ripgrep 的查询与提示。
type PreparedQuery struct {
	Query   string `json:"query"`
	Warning string `json:"warning,omitempty"`
}

// PrepareQueryForRipgrep 清洗查询并返回 warning（如有）。
func PrepareQueryForRipgrep(query string) PreparedQuery {
	validation := ValidateAndSanitizeRegex(query)
	sanitized := validation.SanitizedQuery
	if sanitized == "" {
		sanitized = query
	}
	return PreparedQuery{Query: sanitized, Warning: validation.Warning}
}
