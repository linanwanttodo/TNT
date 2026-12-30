// 语言信息表：各语言的顶层关键字、单行注释符、行尾符与行/字符过滤器。
//
// 来源：core/util/languageInfo.ts
package util

import (
	"iter"
	"regexp"
	"strings"
)

// LineFilterArgs 是行过滤器的输入（对应 TS 的 { lines, fullStop }）。
type LineFilterArgs struct {
	Lines    iter.Seq[string]
	FullStop func()
}

// LineFilter 过滤补全流中的行。
type LineFilter func(args LineFilterArgs) iter.Seq[string]

// CharacterFilterArgs 是字符过滤器的输入。
type CharacterFilterArgs struct {
	Chars     iter.Seq[string]
	Prefix    string
	Suffix    string
	Filepath  string
	Multiline bool
}

// CharacterFilter 过滤补全流中的字符块。
type CharacterFilter func(args CharacterFilterArgs) iter.Seq[string]

// LanguageInfo 描述一门语言的补全提示词/解析信息。
type LanguageInfo struct {
	Name              string
	TopLevelKeywords  []string
	SingleLineComment string
	EndOfLine         []string
	LineFilters       []LineFilter
	CharFilters       []CharacterFilter
	UseMultiline      func(prefix, suffix string) bool
}

// TypeScript
var Typescript = LanguageInfo{
	Name:              "TypeScript",
	TopLevelKeywords:  []string{"function", "class", "module", "export", "import"},
	SingleLineComment: "//",
	EndOfLine:         []string{";"},
}

// JavaScript
var JavaScript = LanguageInfo{
	Name:              "JavaScript",
	TopLevelKeywords:  []string{"function", "class", "module", "export", "import"},
	SingleLineComment: "//",
	EndOfLine:         []string{";"},
}

// Python
var Python = LanguageInfo{
	Name: "Python",
	// `"""#` 用于 .ipynb：我们给 markdown 块加了 `"""` 包裹，这里阻止模型补全新的 markdown 块开头。
	TopLevelKeywords:  []string{"def", "class", `"""#`},
	SingleLineComment: "#",
	EndOfLine:         []string{},
}

// Java
var Java = LanguageInfo{
	Name:              "Java",
	TopLevelKeywords:  []string{"class", "function"},
	SingleLineComment: "//",
	EndOfLine:         []string{";"},
}

// C++
var Cpp = LanguageInfo{
	Name:              "C++",
	TopLevelKeywords:  []string{"class", "namespace", "template"},
	SingleLineComment: "//",
	EndOfLine:         []string{";"},
}

// C#
var CSharp = LanguageInfo{
	Name:              "C#",
	TopLevelKeywords:  []string{"class", "namespace", "void"},
	SingleLineComment: "//",
	EndOfLine:         []string{";"},
}

// C
var C = LanguageInfo{
	Name:              "C",
	TopLevelKeywords:  []string{"if", "else", "while", "for", "switch", "case"},
	SingleLineComment: "//",
	EndOfLine:         []string{";"},
}

// Scala
var Scala = LanguageInfo{
	Name:              "Scala",
	TopLevelKeywords:  []string{"def", "val", "var", "class", "object", "trait"},
	SingleLineComment: "//",
	EndOfLine:         []string{";"},
}

// Go
var Go = LanguageInfo{
	Name:              "Go",
	TopLevelKeywords:  []string{"func", "package", "import", "type"},
	SingleLineComment: "//",
	EndOfLine:         []string{},
}

// Rust
var Rust = LanguageInfo{
	Name:              "Rust",
	TopLevelKeywords:  []string{"fn", "mod", "pub", "struct", "enum", "trait"},
	SingleLineComment: "//",
	EndOfLine:         []string{";"},
}

// Haskell
var Haskell = LanguageInfo{
	Name: "Haskell",
	TopLevelKeywords: []string{
		"data", "type", "newtype", "class", "instance", "let", "in", "where",
	},
	SingleLineComment: "--",
	EndOfLine:         []string{},
}

// PHP
var PHP = LanguageInfo{
	Name:              "PHP",
	TopLevelKeywords:  []string{"function", "class", "namespace", "use"},
	SingleLineComment: "//",
	EndOfLine:         []string{";"},
}

// Ruby on Rails
var RubyOnRails = LanguageInfo{
	Name:              "Ruby on Rails",
	TopLevelKeywords:  []string{"def", "class", "module"},
	SingleLineComment: "#",
	EndOfLine:         []string{},
}

// Swift
var Swift = LanguageInfo{
	Name:              "Swift",
	TopLevelKeywords:  []string{"func", "class", "struct", "import"},
	SingleLineComment: "//",
	EndOfLine:         []string{";"},
}

// Kotlin
var Kotlin = LanguageInfo{
	Name:              "Kotlin",
	TopLevelKeywords:  []string{"fun", "class", "package", "import"},
	SingleLineComment: "//",
	EndOfLine:         []string{";"},
}

// Ruby
var Ruby = LanguageInfo{
	Name:              "Ruby",
	TopLevelKeywords:  []string{"class", "module", "def"},
	SingleLineComment: "#",
	EndOfLine:         []string{},
}

// Clojure
var Clojure = LanguageInfo{
	Name:              "Clojure",
	TopLevelKeywords:  []string{"def", "fn", "let", "do", "if", "defn", "ns", "defmacro"},
	SingleLineComment: ";",
	EndOfLine:         []string{},
}

// Julia
var Julia = LanguageInfo{
	Name: "Julia",
	TopLevelKeywords: []string{
		"function", "macro", "if", "else", "elseif", "while", "for", "begin", "end", "module",
	},
	SingleLineComment: "#",
	EndOfLine:         []string{";"},
}

// F#
var FSharp = LanguageInfo{
	Name: "F#",
	TopLevelKeywords: []string{
		"let", "type", "module", "namespace", "open", "if", "then", "else", "match", "with",
	},
	SingleLineComment: "//",
	EndOfLine:         []string{},
}

// R
var R = LanguageInfo{
	Name: "R",
	TopLevelKeywords: []string{
		"function", "if", "else", "for", "while", "repeat", "library", "require",
	},
	SingleLineComment: "#",
	EndOfLine:         []string{},
}

// Dart
var Dart = LanguageInfo{
	Name:              "Dart",
	TopLevelKeywords:  []string{"class", "import", "void", "enum"},
	SingleLineComment: "//",
	EndOfLine:         []string{";"},
}

// Solidity
var Solidity = LanguageInfo{
	Name: "Solidity",
	TopLevelKeywords: []string{
		"contract", "event", "modifier", "function", "constructor", "for",
		"require", "emit", "interface", "error", "library", "struct", "enum", "type",
	},
	SingleLineComment: "//",
	EndOfLine:         []string{";"},
}

// Lua
var Lua = LanguageInfo{
	Name:              "Lua",
	TopLevelKeywords:  []string{"function"},
	SingleLineComment: "--",
	EndOfLine:         []string{},
}

// yamlOnlyOneListItem 只显示一个列表项，遇到第二个 "- " 项时停止。
func yamlOnlyOneListItem(args LineFilterArgs) iter.Seq[string] {
	return func(yield func(string) bool) {
		seenListItem := false
		for line := range args.Lines {
			if strings.HasPrefix(strings.TrimSpace(line), "- ") {
				if seenListItem {
					if args.FullStop != nil {
						args.FullStop()
					}
					return
				}
				seenListItem = true
			}
			if !yield(line) {
				return
			}
		}
	}
}

// yamlNoConsecutiveSameKey 不允许连续两行相同 key。
func yamlNoConsecutiveSameKey(args LineFilterArgs) iter.Seq[string] {
	return func(yield func(string) bool) {
		lastKey := ""
		hasLastKey := false
		for line := range args.Lines {
			if idx := strings.Index(line, ":"); idx >= 0 {
				key := line[:idx]
				if hasLastKey && key == lastKey {
					return
				}
				if !yield(line) {
					return
				}
				lastKey = key
				hasLastKey = true
			} else if !yield(line) {
				return
			}
		}
	}
}

// YAML
var YAML = LanguageInfo{
	Name:              "YAML",
	TopLevelKeywords:  []string{},
	SingleLineComment: "#",
	EndOfLine:         []string{},
	LineFilters: []LineFilter{
		yamlOnlyOneListItem,
		yamlNoConsecutiveSameKey,
	},
}

// Json
var Json = LanguageInfo{
	Name:              "JSON",
	TopLevelKeywords:  []string{},
	SingleLineComment: "//",
	EndOfLine:         []string{",", "}", "]"},
	CharFilters: []CharacterFilter{
		func(args CharacterFilterArgs) iter.Seq[string] {
			bracketMatchingService := &BracketMatchingService{}
			return bracketMatchingService.StopOnUnmatchedClosingBracket(
				args.Chars,
				args.Prefix,
				args.Suffix,
				args.Filepath,
				args.Multiline,
			)
		},
	},
}

var markdownOrderedListPattern = regexp.MustCompile(`^\d+\. `)
var markdownHeadingPattern = regexp.MustCompile(`^#{1,6} `)

// Markdown
var Markdown = LanguageInfo{
	Name:              "Markdown",
	TopLevelKeywords:  []string{},
	SingleLineComment: "",
	EndOfLine:         []string{},
	UseMultiline: func(prefix, suffix string) bool {
		lines := strings.Split(prefix, "\n")
		currentLine := lines[len(lines)-1]
		if currentLine == "" {
			return true
		}
		currentLine = strings.TrimSpace(currentLine)
		for _, starter := range []string{"- ", "* ", "> ", "```"} {
			if strings.HasPrefix(currentLine, starter) {
				return false
			}
		}
		if markdownOrderedListPattern.MatchString(currentLine) || markdownHeadingPattern.MatchString(currentLine) {
			return false
		}
		return true
	},
}

// LANGUAGES 按文件扩展名索引语言信息。
var LANGUAGES = map[string]LanguageInfo{
	"ts":       Typescript,
	"js":       JavaScript,
	"tsx":      Typescript,
	"json":     Json,
	"jsx":      Typescript,
	"ipynb":    Python,
	"py":       Python,
	"pyi":      Python,
	"java":     Java,
	"cpp":      Cpp,
	"cxx":      Cpp,
	"h":        Cpp,
	"hpp":      Cpp,
	"cs":       CSharp,
	"c":        C,
	"scala":    Scala,
	"sc":       Scala,
	"go":       Go,
	"rs":       Rust,
	"hs":       Haskell,
	"php":      PHP,
	"rb":       Ruby,
	"rails":    RubyOnRails,
	"swift":    Swift,
	"kt":       Kotlin,
	"clj":      Clojure,
	"cljs":     Clojure,
	"cljc":     Clojure,
	"jl":       Julia,
	"fs":       FSharp,
	"fsi":      FSharp,
	"fsx":      FSharp,
	"fsscript": FSharp,
	"r":        R,
	"R":        R,
	"dart":     Dart,
	"sol":      Solidity,
	"yaml":     YAML,
	"yml":      YAML,
	"md":       Markdown,
	"lua":      Lua,
	"luau":     Lua,
}

// LanguageForFilepath 按 URI 扩展名返回语言信息；未知扩展名回退 TypeScript。
func LanguageForFilepath(fileURI string) LanguageInfo {
	extension := GetURIFileExtension(fileURI)
	if lang, ok := LANGUAGES[extension]; ok {
		return lang
	}
	return Typescript
}
