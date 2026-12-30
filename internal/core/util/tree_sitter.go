// tree-sitter 语法注册与符号提取。
//
// 来源：core/util/treeSitter.ts
//
// 当前仓库尚未接入 tree-sitter 的 Go 绑定/语法包（需要第三方依赖），
// 因此这里保留完整的语言表、语法目录/查询解析与导出 API；语法解析器由
// 后续接入树解析后端的线程替换，符号提取先用轻量启发式实现保证可用。
// shortcut: 真实 tree-sitter 解析未接入，getSymbolsForFile 使用声明正则启发式，
// 接入 github.com/tree-sitter/go-tree-sitter（或等价绑定）后替换。
package util

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

// LanguageName 是支持的语法标识。
type LanguageName string

const (
	LanguageCPP              LanguageName = "cpp"
	LanguageCSharp           LanguageName = "c_sharp"
	LanguageC                LanguageName = "c"
	LanguageCSS              LanguageName = "css"
	LanguagePHP              LanguageName = "php"
	LanguageBash             LanguageName = "bash"
	LanguageJSON             LanguageName = "json"
	LanguageTypeScript       LanguageName = "typescript"
	LanguageTSX              LanguageName = "tsx"
	LanguageElm              LanguageName = "elm"
	LanguageJavaScript       LanguageName = "javascript"
	LanguagePython           LanguageName = "python"
	LanguageElisp            LanguageName = "elisp"
	LanguageElixir           LanguageName = "elixir"
	LanguageGo               LanguageName = "go"
	LanguageEmbeddedTemplate LanguageName = "embedded_template"
	LanguageHTML             LanguageName = "html"
	LanguageJava             LanguageName = "java"
	LanguageLua              LanguageName = "lua"
	LanguageOCaml            LanguageName = "ocaml"
	LanguageQL               LanguageName = "ql"
	LanguageRescript         LanguageName = "rescript"
	LanguageRuby             LanguageName = "ruby"
	LanguageRust             LanguageName = "rust"
	LanguageSystemRDL        LanguageName = "systemrdl"
	LanguageTOML             LanguageName = "toml"
	LanguageSolidity         LanguageName = "solidity"
)

// SupportedLanguages 是扩展名到语法的映射。
var SupportedLanguages = map[string]LanguageName{
	"cpp":   LanguageCPP,
	"hpp":   LanguageCPP,
	"cc":    LanguageCPP,
	"cxx":   LanguageCPP,
	"hxx":   LanguageCPP,
	"cp":    LanguageCPP,
	"hh":    LanguageCPP,
	"inc":   LanguageCPP,
	"cs":    LanguageCSharp,
	"c":     LanguageC,
	"h":     LanguageC,
	"css":   LanguageCSS,
	"php":   LanguagePHP,
	"phtml": LanguagePHP,
	"php3":  LanguagePHP,
	"php4":  LanguagePHP,
	"php5":  LanguagePHP,
	"php7":  LanguagePHP,
	"phps":  LanguagePHP,
	"php-s": LanguagePHP,
	"bash":  LanguageBash,
	"sh":    LanguageBash,
	"json":  LanguageJSON,
	"ts":    LanguageTypeScript,
	"mts":   LanguageTypeScript,
	"cts":   LanguageTypeScript,
	"tsx":   LanguageTSX,
	"elm":   LanguageElm,
	"js":    LanguageJavaScript,
	"jsx":   LanguageJavaScript,
	"mjs":   LanguageJavaScript,
	"cjs":   LanguageJavaScript,
	"py":    LanguagePython,
	"pyw":   LanguagePython,
	"pyi":   LanguagePython,
	"el":    LanguageElisp,
	"emacs": LanguageElisp,
	"ex":    LanguageElixir,
	"exs":   LanguageElixir,
	"go":    LanguageGo,
	"eex":   LanguageEmbeddedTemplate,
	"heex":  LanguageEmbeddedTemplate,
	"leex":  LanguageEmbeddedTemplate,
	"html":  LanguageHTML,
	"htm":   LanguageHTML,
	"java":  LanguageJava,
	"lua":   LanguageLua,
	"luau":  LanguageLua,
	"ocaml": LanguageOCaml,
	"ml":    LanguageOCaml,
	"mli":   LanguageOCaml,
	"ql":    LanguageQL,
	"res":   LanguageRescript,
	"resi":  LanguageRescript,
	"rb":    LanguageRuby,
	"erb":   LanguageRuby,
	"rs":    LanguageRust,
	"rdl":   LanguageSystemRDL,
	"toml":  LanguageTOML,
	"sol":   LanguageSolidity,
}

var nodeModulesIgnoreRe = regexp.MustCompile(`.*node_modules`)

// IgnorePathPatterns 是各语法需要忽略的路径模式。
var IgnorePathPatterns = map[LanguageName][]*regexp.Regexp{
	LanguageTypeScript: {nodeModulesIgnoreRe},
	LanguageJavaScript: {nodeModulesIgnoreRe},
}

// Position 是语法树里的行列位置（0-based）。
type Position struct {
	Row    int
	Column int
}

// SyntaxNode 是简化的语法树节点，供 structural_search 匹配引擎使用。
type SyntaxNode struct {
	Type          string
	Text          string
	Children      []*SyntaxNode
	NamedChildren []*SyntaxNode
	FieldNames    map[string]*SyntaxNode
	NamedNode     bool
	ErrorNode     bool
	MissingNode   bool
	StartPosition Position
	EndPosition   Position
}

// IsNamed 返回节点是否为具名节点。
func (n *SyntaxNode) IsNamed() bool { return n.NamedNode }

// NamedChildCount 返回具名子节点数量。
func (n *SyntaxNode) NamedChildCount() int { return len(n.NamedChildren) }

// NamedChild 返回第 i 个具名子节点。
func (n *SyntaxNode) NamedChild(i int) *SyntaxNode {
	if i < 0 || i >= len(n.NamedChildren) {
		return nil
	}
	return n.NamedChildren[i]
}

// ChildCount 返回全部子节点数量。
func (n *SyntaxNode) ChildCount() int { return len(n.Children) }

// HasError 递归判断子树是否含错误节点。
func (n *SyntaxNode) HasError() bool {
	if n.ErrorNode || n.MissingNode {
		return true
	}
	for _, child := range n.Children {
		if child.HasError() {
			return true
		}
	}
	return false
}

// IsError 返回是否为错误节点。
func (n *SyntaxNode) IsError() bool { return n.ErrorNode }

// IsMissing 返回是否为缺失节点。
func (n *SyntaxNode) IsMissing() bool { return n.MissingNode }

// ChildForFieldName 返回字段名对应的子节点。
func (n *SyntaxNode) ChildForFieldName(name string) *SyntaxNode {
	if n.FieldNames == nil {
		return nil
	}
	return n.FieldNames[name]
}

// Language 是语法描述（真实解析后端未接入）。
type Language struct {
	Name LanguageName
}

// Query 是查询源码（真实编译后端未接入）。
type Query struct {
	Source string
}

// Query 创建查询；后端未接入时只保存源码。
func (l *Language) Query(source string) (*Query, error) {
	return &Query{Source: source}, nil
}

// Tree 是解析树。
type Tree struct {
	RootNode *SyntaxNode
}

// Delete 释放解析树资源（占位无操作）。
func (t *Tree) Delete() {}

// Parser 是语法解析器入口；当前没有可用的解析后端。
type Parser struct {
	language *Language
}

// SetLanguage 设置解析器语言。
func (p *Parser) SetLanguage(language *Language) { p.language = language }

// Parse 解析源码；后端未接入时返回错误。
func (p *Parser) Parse(contents string) (*Tree, error) {
	return nil, errors.New("tree-sitter grammar backend is not available")
}

var nameToLanguage = map[LanguageName]*Language{}

// GetParserForFile 返回文件对应的解析器；不支持的语言返回 nil。
func GetParserForFile(filepath string) (*Parser, error) {
	language, ok := GetLanguageForFile(filepath)
	if !ok || language == nil {
		return nil, nil
	}
	parser := &Parser{}
	parser.SetLanguage(language)
	return parser, nil
}

// GetLanguageForFile 返回文件扩展名对应的语言；不支持时返回 nil。
func GetLanguageForFile(filepath string) (*Language, bool) {
	extension := GetURIFileExtension(filepath)
	languageName, ok := SupportedLanguages[extension]
	if !ok {
		return nil, false
	}
	if cached, ok := nameToLanguage[languageName]; ok {
		return cached, true
	}
	language := &Language{Name: languageName}
	nameToLanguage[languageName] = language
	return language, true
}

// GetFullLanguageName 返回文件扩展名对应的语言名；不支持时为空串。
func GetFullLanguageName(filepath string) LanguageName {
	extension := GetURIFileExtension(filepath)
	return SupportedLanguages[extension]
}

func moduleDir() string {
	if _, file, _, ok := runtime.Caller(0); ok {
		return filepath.Dir(file)
	}
	if exe, err := os.Executable(); err == nil {
		return filepath.Dir(exe)
	}
	return "."
}

func resolveQueryPath(queryPath string) string {
	cwd, _ := os.Getwd()
	candidates := []string{
		filepath.Join(moduleDir(), "..", "indexing", "tree-sitter-queries", queryPath),
		filepath.Join(cwd, "core", "indexing", "tree-sitter-queries", queryPath),
		filepath.Join(cwd, "indexing", "tree-sitter-queries", queryPath),
		filepath.Join(moduleDir(), "..", "tree-sitter", queryPath),
	}
	for _, candidate := range candidates {
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return candidates[0]
}

// GetQueryForFile 读取并构建查询；语言不支持或查询文件不存在时返回 nil。
func GetQueryForFile(filepath, queryPath string) (*Query, bool) {
	language, ok := GetLanguageForFile(filepath)
	if !ok || language == nil {
		return nil, false
	}
	sourcePath := resolveQueryPath(queryPath)
	if _, err := os.Stat(sourcePath); err != nil {
		return nil, false
	}
	data, err := os.ReadFile(sourcePath)
	if err != nil {
		return nil, false
	}
	query, err := language.Query(string(data))
	if err != nil {
		return nil, false
	}
	return query, true
}

// ResolveGrammarDir 返回语法 .wasm 目录；找不到时返回空串。
func ResolveGrammarDir() string {
	module := moduleDir()
	cwd, _ := os.Getwd()
	candidates := []string{
		os.Getenv("TNT_TREE_SITTER_WASMS_DIR"),
		filepath.Join(module, "tree-sitter-wasms"),
		filepath.Join(module, "..", "..", "node_modules", "tree-sitter-wasms", "out"),
		filepath.Join(module, "..", "node_modules", "tree-sitter-wasms", "out"),
		filepath.Join(cwd, "node_modules", "tree-sitter-wasms", "out"),
	}
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		if _, err := os.Stat(filepath.Join(candidate, "tree-sitter-typescript.wasm")); err == nil {
			return candidate
		}
	}
	return ""
}

type symbolPattern struct {
	re       *regexp.Regexp
	nodeType string
}

var symbolPatterns = []symbolPattern{
	{regexp.MustCompile(`(?m)^[\t ]*(?:export\s+)?(?:default\s+)?(?:async\s+)?function\s*\*?\s*([A-Za-z_$][A-Za-z0-9_$]*)`), "function_declaration"},
	{regexp.MustCompile(`(?m)^[\t ]*(?:export\s+)?(?:default\s+)?(?:abstract\s+)?class\s+([A-Za-z_$][A-Za-z0-9_$]*)`), "class_declaration"},
	{regexp.MustCompile(`(?m)^[\t ]*func\s+(?:\([^)]*\)\s*)?([A-Za-z_][A-Za-z0-9_]*)`), "function_declaration"},
	{regexp.MustCompile(`(?m)^[\t ]*(?:async\s+)?def\s+([A-Za-z_][A-Za-z0-9_]*)`), "function_definition"},
}

func offsetToPosition(source string, offset int) Position {
	row := 0
	lastNewline := -1
	for i := 0; i < offset && i < len(source); i++ {
		if source[i] == '\n' {
			row++
			lastNewline = i
		}
	}
	return Position{Row: row, Column: offset - lastNewline - 1}
}

func extractSymbolsHeuristic(filepath, contents string) []core.SymbolWithRange {
	symbols := make([]core.SymbolWithRange, 0)
	seen := make(map[int]struct{})
	for _, pattern := range symbolPatterns {
		for _, loc := range pattern.re.FindAllStringSubmatchIndex(contents, -1) {
			if len(loc) < 4 || loc[2] < 0 {
				continue
			}
			start := loc[0]
			if _, dup := seen[loc[2]]; dup {
				continue
			}
			seen[loc[2]] = struct{}{}
			name := contents[loc[2]:loc[3]]
			end := loc[1]
			// 尝试按花括号配对取完整函数体。
			if brace := strings.IndexByte(contents[loc[1]:], '{'); brace >= 0 {
				open := loc[1] + brace
				depth := 0
				for i := open; i < len(contents); i++ {
					switch contents[i] {
					case '{':
						depth++
					case '}':
						depth--
						if depth == 0 {
							end = i + 1
							i = len(contents)
						}
					}
				}
			}
			startPos := offsetToPosition(contents, loc[0])
			endPos := offsetToPosition(contents, end)
			symbols = append(symbols, core.SymbolWithRange{
				RangeInFile: core.RangeInFile{
					Filepath: filepath,
					Range: core.Range{
						Start: core.Position{Line: startPos.Row, Character: startPos.Column},
						End:   core.Position{Line: endPos.Row + 1, Character: endPos.Column + 1},
					},
				},
				Type:    pattern.nodeType,
				Name:    name,
				Content: contents[start:end],
			})
		}
	}
	return symbols
}

// GetSymbolsForFile 提取文件中的类/函数符号；语言不支持时返回 nil。
func GetSymbolsForFile(filepath, contents string) ([]core.SymbolWithRange, error) {
	if _, ok := GetLanguageForFile(filepath); !ok {
		return nil, nil
	}
	return extractSymbolsHeuristic(filepath, contents), nil
}

// FileContentReader 读取文件内容（用于批量提取符号）。
type FileContentReader interface {
	ReadFile(ctx context.Context, uri string) (string, error)
}

// GetSymbolsForManyFiles 并发读取并提取多个文件的符号。
func GetSymbolsForManyFiles(ctx context.Context, uris []string, reader FileContentReader) (core.FileSymbolMap, error) {
	result := make(core.FileSymbolMap, len(uris))
	for _, uri := range uris {
		contents, err := reader.ReadFile(ctx, uri)
		if err != nil {
			return nil, err
		}
		symbols, err := GetSymbolsForFile(uri, contents)
		if err != nil {
			return nil, err
		}
		if symbols == nil {
			symbols = []core.SymbolWithRange{}
		}
		result[uri] = symbols
	}
	return result, nil
}
