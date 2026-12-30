// 补全语言信息的兼容路径：唯一实现位于 internal/core/util/languageInfo。
//
// 来源：core/autocomplete/constants/AutocompleteLanguageInfo.ts
package constants

import "github.com/linanwanttodo/TNT/internal/core/util"

// AutocompleteLanguageInfo 是 util.LanguageInfo 的别名。
type AutocompleteLanguageInfo = util.LanguageInfo

// LineFilter / CharacterFilter 及输入参数类型别名。
type (
	LineFilter          = util.LineFilter
	LineFilterArgs      = util.LineFilterArgs
	CharacterFilter     = util.CharacterFilter
	CharacterFilterArgs = util.CharacterFilterArgs
)

// 各语言的语言信息表（与 TS 导出保持一致）。
var (
	Typescript  = util.Typescript
	JavaScript  = util.JavaScript
	Python      = util.Python
	Java        = util.Java
	Cpp         = util.Cpp
	CSharp      = util.CSharp
	C           = util.C
	Scala       = util.Scala
	Go          = util.Go
	Rust        = util.Rust
	Haskell     = util.Haskell
	PHP         = util.PHP
	RubyOnRails = util.RubyOnRails
	Swift       = util.Swift
	Kotlin      = util.Kotlin
	Ruby        = util.Ruby
	Clojure     = util.Clojure
	Julia       = util.Julia
	FSharp      = util.FSharp
	R           = util.R
	Dart        = util.Dart
	Solidity    = util.Solidity
	Lua         = util.Lua
	YAML        = util.YAML
	Json        = util.Json
	Markdown    = util.Markdown
	LANGUAGES   = util.LANGUAGES
)

// LanguageForFilepath 根据文件 URI 返回语言信息。
func LanguageForFilepath(fileURI string) util.LanguageInfo {
	return util.LanguageForFilepath(fileURI)
}
