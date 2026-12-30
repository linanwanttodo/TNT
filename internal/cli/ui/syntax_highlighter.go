// 语法高亮：按语言把代码切成带颜色的文本片段，并缓存同一请求的结果。
// TS 版用 lowlight（highlight.js 语法）+ React 元素；Go 版用 chroma lexer
// 产出同等主题颜色的片段，流式渲染时可复用缓存，避免每个 delta 都重新分词。
//
// 来源：extensions/cli/src/ui/SyntaxHighlighter.ts
package ui

import (
	"path"
	"regexp"
	"strings"
	"sync"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
)

// SyntaxHighlighterTheme 是各 token 类型对应的颜色名，字段与 TS 主题结构一致。
type SyntaxHighlighterTheme struct {
	Keyword     string `json:"keyword"`
	String      string `json:"string"`
	Comment     string `json:"comment"`
	Number      string `json:"number"`
	Operator    string `json:"operator"`
	Punctuation string `json:"punctuation"`
	Function    string `json:"function"`
	Variable    string `json:"variable"`
	Property    string `json:"property"`
	Class       string `json:"class"`
	Constant    string `json:"constant"`
	Regex       string `json:"regex"`
	Default     string `json:"default"`
}

// DefaultSyntaxTheme 是默认语法配色，与 defaultTheme 一致。
var DefaultSyntaxTheme = SyntaxHighlighterTheme{
	Keyword:     "magenta",
	String:      "green",
	Comment:     "gray",
	Number:      "cyan",
	Operator:    "white",
	Punctuation: "white",
	Function:    "yellow",
	Variable:    "white",
	Property:    "blue",
	Class:       "yellow",
	Constant:    "cyan",
	Regex:       "red",
	Default:     "white",
}

// tokenColorMap 把 highlight.js 的 token 类型映射到主题字段名。
var tokenColorMap = map[string]string{
	"keyword":     "keyword",
	"string":      "string",
	"comment":     "comment",
	"number":      "number",
	"operator":    "operator",
	"punctuation": "punctuation",
	"function":    "function",
	"variable":    "variable",
	"property":    "property",
	"class":       "class",
	"constant":    "constant",
	"regexp":      "regex",
	"boolean":     "constant",
	"null":        "constant",
	"undefined":   "constant",
	"builtin":     "keyword",
	"tag":         "keyword",
	"attr":        "property",
	"attribute":   "property",
	"selector":    "property",
	"important":   "keyword",
	"atrule":      "keyword",
	"rule":        "keyword",
	"entity":      "constant",
	"url":         "string",
	"symbol":      "constant",
	"prolog":      "comment",
	"doctype":     "comment",
	"cdata":       "comment",
	"title":       "function",
	"section":     "keyword",
	"name":        "function",
	"strong":      "keyword",
	"emphasis":    "string",
	"quote":       "string",
	"built_in":    "keyword",
	"literal":     "constant",
	"type":        "class",
	"params":      "variable",
	"meta":        "comment",
	"link":        "string",
}

// HighlightDecoration 是给每个片段的附加样式（diff 行背景色、变暗）。
type HighlightDecoration struct {
	BackgroundColor string
	DimColor        bool
}

// HighlightSpan 是渲染出的一个文本片段，对应 TS 的 React Text 元素。
type HighlightSpan struct {
	Text            string
	Color           string
	BackgroundColor string
	DimColor        bool
}

// highlightCache 按主题缓存；每主题最多 64 条，超限整体清空，与 TS 实现一致。
var (
	highlightCacheMu sync.Mutex
	highlightCache   = map[SyntaxHighlighterTheme]map[string][]HighlightSpan{}
)

const highlightCacheLimit = 64

// HighlightCode 返回高亮片段；相同语言/主题/装饰/代码的第二次调用直接复用缓存。
func HighlightCode(code string, language string, theme SyntaxHighlighterTheme, decoration *HighlightDecoration) []HighlightSpan {
	if language == "" {
		language = "javascript"
	}
	key := language + "\x00" + decorationKey(decoration) + "\x00" + code
	highlightCacheMu.Lock()
	byKey := highlightCache[theme]
	if byKey == nil {
		byKey = map[string][]HighlightSpan{}
		highlightCache[theme] = byKey
	}
	if cached, ok := byKey[key]; ok {
		highlightCacheMu.Unlock()
		return cached
	}
	highlightCacheMu.Unlock()

	result := highlightTokens(code, language, theme, decoration)

	highlightCacheMu.Lock()
	byKey = highlightCache[theme]
	if byKey == nil {
		byKey = map[string][]HighlightSpan{}
		highlightCache[theme] = byKey
	}
	if len(byKey) >= highlightCacheLimit {
		byKey = map[string][]HighlightSpan{}
		highlightCache[theme] = byKey
	}
	byKey[key] = result
	highlightCacheMu.Unlock()
	return result
}

func decorationKey(decoration *HighlightDecoration) string {
	if decoration == nil {
		return ""
	}
	key := "\\"
	if decoration.BackgroundColor != "" {
		key += "b=" + decoration.BackgroundColor
	}
	if decoration.DimColor {
		key += "d=1"
	}
	return key
}

func highlightTokens(code, language string, theme SyntaxHighlighterTheme, decoration *HighlightDecoration) []HighlightSpan {
	lexer := lexers.Get(language)
	if lexer == nil {
		// 与 lowlight 不支持该语言时抛错、回退纯文本的行为一致。
		return []HighlightSpan{decorateSpan(code, theme.Default, decoration)}
	}
	iterator, err := lexer.Tokenise(nil, code)
	if err != nil {
		return []HighlightSpan{decorateSpan(code, theme.Default, decoration)}
	}
	spans := make([]HighlightSpan, 0, 16)
	for _, token := range iterator.Tokens() {
		if token.Value == "" {
			continue
		}
		class := chromaTokenClass(token.Type)
		colorKey := "default"
		if mapped, ok := tokenColorMap[class]; ok {
			colorKey = mapped
		}
		spans = append(spans, decorateSpan(token.Value, themeColorForKey(theme, colorKey), decoration))
	}
	if len(spans) == 0 && code != "" {
		spans = append(spans, decorateSpan(code, theme.Default, decoration))
	}
	return spans
}

func decorateSpan(text, color string, decoration *HighlightDecoration) HighlightSpan {
	span := HighlightSpan{Text: text, Color: color}
	if decoration != nil {
		span.BackgroundColor = decoration.BackgroundColor
		span.DimColor = decoration.DimColor
	}
	return span
}

func themeColorForKey(theme SyntaxHighlighterTheme, key string) string {
	switch key {
	case "keyword":
		return theme.Keyword
	case "string":
		return theme.String
	case "comment":
		return theme.Comment
	case "number":
		return theme.Number
	case "operator":
		return theme.Operator
	case "punctuation":
		return theme.Punctuation
	case "function":
		return theme.Function
	case "variable":
		return theme.Variable
	case "property":
		return theme.Property
	case "class":
		return theme.Class
	case "constant":
		return theme.Constant
	case "regex":
		return theme.Regex
	default:
		return theme.Default
	}
}

// chromaTokenClass 把 chroma token 归类到 highlight.js 的 token 名。
func chromaTokenClass(t chroma.TokenType) string {
	switch t {
	case chroma.Keyword, chroma.KeywordConstant, chroma.KeywordDeclaration, chroma.KeywordNamespace,
		chroma.KeywordPseudo, chroma.KeywordReserved, chroma.KeywordType:
		return "keyword"
	case chroma.Comment, chroma.CommentHashbang, chroma.CommentMultiline, chroma.CommentPreproc,
		chroma.CommentPreprocFile, chroma.CommentSingle, chroma.CommentSpecial:
		return "comment"
	case chroma.LiteralString, chroma.LiteralStringAffix, chroma.LiteralStringBacktick,
		chroma.LiteralStringChar, chroma.LiteralStringDelimiter, chroma.LiteralStringDoc,
		chroma.LiteralStringEscape, chroma.LiteralStringHeredoc, chroma.LiteralStringInterpol,
		chroma.LiteralStringOther, chroma.LiteralStringRegex:
		if t == chroma.LiteralStringRegex {
			return "regexp"
		}
		return "string"
	case chroma.LiteralNumber, chroma.LiteralNumberBin, chroma.LiteralNumberFloat,
		chroma.LiteralNumberHex, chroma.LiteralNumberInteger, chroma.LiteralNumberIntegerLong,
		chroma.LiteralNumberOct:
		return "number"
	case chroma.Operator, chroma.OperatorWord:
		return "operator"
	case chroma.Punctuation:
		return "punctuation"
	case chroma.NameFunction, chroma.NameFunctionMagic:
		return "function"
	case chroma.NameAttribute:
		return "property"
	case chroma.NameClass, chroma.NameNamespace, chroma.NameDecorator:
		return "class"
	case chroma.NameConstant, chroma.NameEntity, chroma.NameException:
		return "constant"
	case chroma.NameBuiltin, chroma.NameBuiltinPseudo:
		return "builtin"
	case chroma.NameTag:
		return "tag"
	case chroma.NameVariable, chroma.NameVariableAnonymous, chroma.NameVariableClass,
		chroma.NameVariableGlobal, chroma.NameVariableInstance, chroma.NameVariableMagic:
		return "variable"
	case chroma.Literal, chroma.LiteralDate, chroma.LiteralOther:
		return "literal"
	case chroma.GenericHeading, chroma.GenericSubheading:
		return "title"
	case chroma.GenericDeleted:
		return "deleted"
	case chroma.GenericEmph:
		return "emphasis"
	case chroma.GenericError:
		return "error"
	case chroma.GenericInserted:
		return "inserted"
	case chroma.GenericPrompt:
		return "prompt"
	case chroma.GenericStrong:
		return "strong"
	case chroma.GenericTraceback:
		return "traceback"
	case chroma.Error:
		return "error"
	}
	if t.InCategory(chroma.Keyword) {
		return "keyword"
	}
	if t.InCategory(chroma.Comment) {
		return "comment"
	}
	if t.InCategory(chroma.LiteralString) {
		return "string"
	}
	if t.InCategory(chroma.LiteralNumber) {
		return "number"
	}
	if t.InCategory(chroma.NameVariable) {
		return "variable"
	}
	if t.InCategory(chroma.NameFunction) {
		return "function"
	}
	if t.InCategory(chroma.Name) {
		return "name"
	}
	return ""
}

// extensionLanguage 是文件扩展名到 lowlight 语言名的映射。
var extensionLanguage = map[string]string{
	"ts":       "typescript",
	"tsx":      "typescript",
	"mts":      "typescript",
	"cts":      "typescript",
	"js":       "javascript",
	"jsx":      "javascript",
	"mjs":      "javascript",
	"cjs":      "javascript",
	"py":       "python",
	"rs":       "rust",
	"go":       "go",
	"java":     "java",
	"c":        "c",
	"h":        "c",
	"cpp":      "cpp",
	"cc":       "cpp",
	"hpp":      "cpp",
	"cs":       "csharp",
	"php":      "php",
	"rb":       "ruby",
	"sh":       "bash",
	"bash":     "bash",
	"zsh":      "bash",
	"json":     "json",
	"yaml":     "yaml",
	"yml":      "yaml",
	"md":       "markdown",
	"markdown": "markdown",
	"html":     "xml",
	"htm":      "xml",
	"xml":      "xml",
	"css":      "css",
	"scss":     "scss",
	"less":     "less",
	"sql":      "sql",
	"swift":    "swift",
	"kt":       "kotlin",
	"lua":      "lua",
	"toml":     "ini",
	"ini":      "ini",
}

var dockerfilePattern = regexp.MustCompile(`(?i)^dockerfile$`)

// LanguageFromFileName 按扩展名选 lowlight 语言；未知扩展名返回空串由调用方回退纯文本。
func LanguageFromFileName(filePath string) string {
	base := path.Base(strings.ReplaceAll(filePath, "\\", "/"))
	if dockerfilePattern.MatchString(base) {
		return "bash"
	}
	if !strings.Contains(base, ".") {
		return ""
	}
	ext := base[strings.LastIndex(base, ".")+1:]
	return extensionLanguage[strings.ToLower(ext)]
}

var (
	diffPlusPattern  = regexp.MustCompile(`^\+\+\+ (?:b/)?(.+?)(?:\t.*)?$`)
	diffMinusPattern = regexp.MustCompile(`^--- (?:a/)?(.+?)(?:\t.*)?$`)
)

// DiffFilePath 从 unified diff 的 +++/--- 头里取文件路径。
func DiffFilePath(diffText string) string {
	for _, line := range strings.Split(diffText, "\n") {
		if plus := diffPlusPattern.FindStringSubmatch(line); plus != nil && plus[1] != "/dev/null" {
			return plus[1]
		}
		if minus := diffMinusPattern.FindStringSubmatch(line); minus != nil && minus[1] != "/dev/null" {
			return minus[1]
		}
	}
	return ""
}

type detectPattern struct {
	regex    *regexp.Regexp
	language string
}

var detectPatterns = []detectPattern{
	{regexp.MustCompile(`^\s*import\s+.*from\s+['"]`), "javascript"},
	{regexp.MustCompile(`^\s*const\s+\w+\s*=\s*require\s*\(`), "javascript"},
	{regexp.MustCompile(`^\s*function\s+\w+\s*\(`), "javascript"},
	{regexp.MustCompile(`^\s*interface\s+\w+`), "typescript"},
	{regexp.MustCompile(`^\s*type\s+\w+\s*=`), "typescript"},
	{regexp.MustCompile(`^\s*def\s+\w+.*:`), "python"},
	{regexp.MustCompile(`^\s*class\s+\w+.*:`), "python"},
	{regexp.MustCompile(`^\s*public\s+class\s+\w+`), "java"},
	{regexp.MustCompile(`^\s*#include\s*<`), "c"},
	{regexp.MustCompile(`^\s*using\s+namespace\s+`), "cpp"},
	{regexp.MustCompile(`^\s*using\s+System\s*;`), "csharp"},
	{regexp.MustCompile(`^\s*package\s+main`), "go"},
	{regexp.MustCompile(`^\s*fn\s+\w+\s*\(`), "rust"},
	{regexp.MustCompile(`^\s*<\?php`), "php"},
	{regexp.MustCompile(`(?i)^\s*SELECT\s+.*FROM\s+`), "sql"},
	{regexp.MustCompile(`^\s*\{\s*$`), "json"},
	{regexp.MustCompile(`^\s*---\s*$`), "yaml"},
	{regexp.MustCompile(`^\s*#!/`), "bash"},
	{regexp.MustCompile(`(?i)^\s*<(!DOCTYPE html|html)`), "html"},
	{regexp.MustCompile(`^\s*@media\s+`), "css"},
	{regexp.MustCompile(`^\s*#\s+`), "markdown"},
}

// DetectLanguage 逐行匹配常见特征，默认 javascript。
func DetectLanguage(code string) string {
	for _, line := range strings.Split(code, "\n") {
		for _, pattern := range detectPatterns {
			if pattern.regex.MatchString(line) {
				return pattern.language
			}
		}
	}
	return "javascript"
}
