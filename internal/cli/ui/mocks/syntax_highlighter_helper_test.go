// 语法高亮器的测试替身：不依赖真实高亮库，只返回纯文本与默认主题。
// 来源：extensions/cli/src/ui/__mocks__/SyntaxHighlighter.ts
package mocks

// SyntaxHighlighterTheme 是高亮颜色主题。
type SyntaxHighlighterTheme struct {
	Keyword  string
	String   string
	Comment  string
	Number   string
	Operator string
}

// DefaultTheme 是测试替身使用的默认配色。
var DefaultTheme = SyntaxHighlighterTheme{
	Keyword:  "blue",
	String:   "green",
	Comment:  "gray",
	Number:   "yellow",
	Operator: "cyan",
}

// HighlightCode 是替身实现：把代码原样作为一行返回。
func HighlightCode(code string) []string {
	return []string{code}
}

// DetectLanguage 是替身实现，固定返回 javascript。
func DetectLanguage() string {
	return "javascript"
}
