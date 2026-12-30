// tree-sitter 语法注册与符号提取。
//
// 来源：core/util/treeSitter.ts
//
// 解析后端使用 github.com/tree-sitter/go-tree-sitter（cgo）与各语言的官方
// grammar 包；语法按文件扩展名选择，未接入 grammar 的语言返回明确错误。
package util

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sync"
	"unsafe"

	sitter "github.com/tree-sitter/go-tree-sitter"
	tree_sitter_bash "github.com/tree-sitter/tree-sitter-bash/bindings/go"
	tree_sitter_c "github.com/tree-sitter/tree-sitter-c/bindings/go"
	tree_sitter_cpp "github.com/tree-sitter/tree-sitter-cpp/bindings/go"
	tree_sitter_go "github.com/tree-sitter/tree-sitter-go/bindings/go"
	tree_sitter_java "github.com/tree-sitter/tree-sitter-java/bindings/go"
	tree_sitter_javascript "github.com/tree-sitter/tree-sitter-javascript/bindings/go"
	tree_sitter_json "github.com/tree-sitter/tree-sitter-json/bindings/go"
	tree_sitter_python "github.com/tree-sitter/tree-sitter-python/bindings/go"
	tree_sitter_rust "github.com/tree-sitter/tree-sitter-rust/bindings/go"
	tree_sitter_typescript "github.com/tree-sitter/tree-sitter-typescript/bindings/go"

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

// grammarLoaders 只注册已引入的 grammar 包；其余语言在解析时返回明确错误。
var grammarLoaders = map[LanguageName]func() unsafe.Pointer{
	LanguageGo:         tree_sitter_go.Language,
	LanguageTypeScript: tree_sitter_typescript.LanguageTypescript,
	LanguageTSX:        tree_sitter_typescript.LanguageTSX,
	LanguageJavaScript: tree_sitter_javascript.Language,
	LanguagePython:     tree_sitter_python.Language,
	LanguageRust:       tree_sitter_rust.Language,
	LanguageJava:       tree_sitter_java.Language,
	LanguageC:          tree_sitter_c.Language,
	LanguageCPP:        tree_sitter_cpp.Language,
	LanguageJSON:       tree_sitter_json.Language,
	LanguageBash:       tree_sitter_bash.Language,
}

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

// Language 是语法描述，持有官方 grammar 的原生语言对象。
type Language struct {
	Name   LanguageName
	native *sitter.Language
}

// Query 是编译后的 tree-sitter 查询。
type Query struct {
	Source string
	native *sitter.Query
}

// QueryCapture 是查询命中里的一个捕获。
type QueryCapture struct {
	Name          string
	Text          string
	Type          string
	StartPosition Position
	EndPosition   Position
}

// QueryMatch 是一次查询命中。
type QueryMatch struct {
	Captures []QueryCapture
}

// Query 编译查询源码；语言没有 grammar 时返回错误。
func (l *Language) Query(source string) (*Query, error) {
	if l == nil || l.native == nil {
		return nil, fmt.Errorf("tree-sitter grammar not available for language %q", l.Name)
	}
	native, queryErr := sitter.NewQuery(l.native, source)
	if queryErr != nil {
		return nil, fmt.Errorf("invalid tree-sitter query: %s", queryErr.Message)
	}
	return &Query{Source: source, native: native}, nil
}

// Delete 释放编译后的查询资源。
func (q *Query) Delete() {
	if q != nil && q.native != nil {
		q.native.Close()
		q.native = nil
	}
}

// Matches 在解析树上执行查询，按捕获出现顺序返回每次命中。
func (q *Query) Matches(tree *Tree) []QueryMatch {
	if q == nil || q.native == nil || tree == nil || tree.native == nil {
		return nil
	}
	source := []byte(tree.source)
	cursor := sitter.NewQueryCursor()
	defer cursor.Close()
	matches := cursor.Matches(q.native, tree.native.RootNode(), source)
	names := q.native.CaptureNames()
	out := make([]QueryMatch, 0)
	for match := matches.Next(); match != nil; match = matches.Next() {
		captures := make([]QueryCapture, 0, len(match.Captures))
		for _, capture := range match.Captures {
			node := capture.Node
			name := ""
			if int(capture.Index) < len(names) {
				name = names[capture.Index]
			}
			start := node.StartPosition()
			end := node.EndPosition()
			captures = append(captures, QueryCapture{
				Name:          name,
				Text:          nodeText(&node, tree.source),
				Type:          node.Kind(),
				StartPosition: Position{Row: int(start.Row), Column: int(start.Column)},
				EndPosition:   Position{Row: int(end.Row), Column: int(end.Column)},
			})
		}
		out = append(out, QueryMatch{Captures: captures})
	}
	return out
}

// Tree 是解析树。
type Tree struct {
	RootNode *SyntaxNode
	native   *sitter.Tree
	source   string
}

// Delete 释放解析树资源。
func (t *Tree) Delete() {
	if t != nil && t.native != nil {
		t.native.Close()
		t.native = nil
	}
}

// Parser 是语法解析器入口。
type Parser struct {
	language *Language
	native   *sitter.Parser
}

// SetLanguage 设置解析器语言。
func (p *Parser) SetLanguage(language *Language) {
	p.language = language
	if language == nil || language.native == nil {
		p.native = nil
		return
	}
	if p.native == nil {
		p.native = sitter.NewParser()
	}
	_ = p.native.SetLanguage(language.native)
}

// Parse 解析源码并构造简化的语法树。
func (p *Parser) Parse(contents string) (*Tree, error) {
	if p == nil || p.language == nil || p.language.native == nil {
		return nil, fmt.Errorf("tree-sitter grammar backend is not available for this language")
	}
	if p.native == nil {
		p.native = sitter.NewParser()
		if err := p.native.SetLanguage(p.language.native); err != nil {
			return nil, fmt.Errorf("failed to set tree-sitter language %q: %w", p.language.Name, err)
		}
	}
	native := p.native.Parse([]byte(contents), nil)
	if native == nil {
		return nil, fmt.Errorf("tree-sitter failed to parse content for language %q", p.language.Name)
	}
	root := convertNode(native.RootNode(), contents)
	if root == nil {
		native.Close()
		return nil, fmt.Errorf("tree-sitter returned an empty syntax tree for language %q", p.language.Name)
	}
	return &Tree{RootNode: root, native: native, source: contents}, nil
}

func nodeText(node *sitter.Node, source string) string {
	start := int(node.StartByte())
	end := int(node.EndByte())
	if start < 0 {
		start = 0
	}
	if end > len(source) {
		end = len(source)
	}
	if start > end {
		return ""
	}
	return source[start:end]
}

func convertNode(node *sitter.Node, source string) *SyntaxNode {
	if node == nil {
		return nil
	}
	start := node.StartPosition()
	end := node.EndPosition()
	converted := &SyntaxNode{
		Type:          node.Kind(),
		Text:          nodeText(node, source),
		NamedNode:     node.IsNamed(),
		ErrorNode:     node.IsError(),
		MissingNode:   node.IsMissing(),
		StartPosition: Position{Row: int(start.Row), Column: int(start.Column)},
		EndPosition:   Position{Row: int(end.Row), Column: int(end.Column)},
	}
	count := int(node.ChildCount())
	if count == 0 {
		return converted
	}
	converted.Children = make([]*SyntaxNode, 0, count)
	converted.NamedChildren = make([]*SyntaxNode, 0, int(node.NamedChildCount()))
	fields := make(map[string]*SyntaxNode)
	for i := 0; i < count; i++ {
		child := node.Child(uint(i))
		if child == nil {
			continue
		}
		childNode := convertNode(child, source)
		if childNode == nil {
			continue
		}
		converted.Children = append(converted.Children, childNode)
		if childNode.NamedNode {
			converted.NamedChildren = append(converted.NamedChildren, childNode)
		}
		if field := node.FieldNameForChild(uint32(i)); field != "" {
			if _, exists := fields[field]; !exists {
				fields[field] = childNode
			}
		}
	}
	if len(fields) > 0 {
		converted.FieldNames = fields
	}
	return converted
}

var (
	languageMu     sync.Mutex
	nameToLanguage = map[LanguageName]*Language{}
)

func languageForName(name LanguageName) *Language {
	loader, ok := grammarLoaders[name]
	if !ok {
		return nil
	}
	languageMu.Lock()
	defer languageMu.Unlock()
	if cached, ok := nameToLanguage[name]; ok {
		return cached
	}
	native := sitter.NewLanguage(loader())
	if native == nil {
		return nil
	}
	language := &Language{Name: name, native: native}
	nameToLanguage[name] = language
	return language
}

// GetParserForFile 返回文件对应的解析器；不支持或未接入 grammar 的语言返回明确错误。
func GetParserForFile(filepath string) (*Parser, error) {
	extension := GetURIFileExtension(filepath)
	languageName, ok := SupportedLanguages[extension]
	if !ok {
		return nil, fmt.Errorf("unsupported language for file %s", filepath)
	}
	language := languageForName(languageName)
	if language == nil {
		return nil, fmt.Errorf("tree-sitter grammar not available for language %q (file %s)", languageName, filepath)
	}
	parser := &Parser{}
	parser.SetLanguage(language)
	return parser, nil
}

// GetLanguageForFile 返回文件扩展名对应的语言；不支持或未接入 grammar 时返回 nil 与 false。
func GetLanguageForFile(filepath string) (*Language, bool) {
	extension := GetURIFileExtension(filepath)
	languageName, ok := SupportedLanguages[extension]
	if !ok {
		return nil, false
	}
	language := languageForName(languageName)
	if language == nil {
		return nil, false
	}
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

var symbolNodeTypes = map[string]struct{}{
	"class_declaration":              {},
	"class_definition":               {},
	"function_item":                  {},
	"function_declaration":           {},
	"function_definition":            {},
	"method_declaration":             {},
	"method_definition":              {},
	"generator_function_declaration": {},
}

func symbolIdentifier(node *SyntaxNode) *SyntaxNode {
	if node == nil {
		return nil
	}
	if identifier := node.ChildForFieldName("name"); identifier != nil {
		return identifier
	}
	for i := len(node.Children) - 1; i >= 0; i-- {
		child := node.Children[i]
		if child.Type == "identifier" || child.Type == "property_identifier" {
			return child
		}
	}
	return nil
}

func collectSymbols(filepath string, node *SyntaxNode, out *[]core.SymbolWithRange) {
	if node == nil {
		return
	}
	if _, ok := symbolNodeTypes[node.Type]; ok {
		if identifier := symbolIdentifier(node); identifier != nil && identifier.Text != "" {
			*out = append(*out, core.SymbolWithRange{
				RangeInFile: core.RangeInFile{
					Filepath: filepath,
					Range: core.Range{
						Start: core.Position{Line: node.StartPosition.Row, Character: node.StartPosition.Column},
						End:   core.Position{Line: node.EndPosition.Row + 1, Character: node.EndPosition.Column + 1},
					},
				},
				Type:    node.Type,
				Name:    identifier.Text,
				Content: node.Text,
			})
		}
	}
	for _, child := range node.Children {
		collectSymbols(filepath, child, out)
	}
}

// GetSymbolsForFile 提取文件中的类/函数符号；语言不支持时返回 nil。
func GetSymbolsForFile(filepath, contents string) ([]core.SymbolWithRange, error) {
	parser, err := GetParserForFile(filepath)
	if err != nil || parser == nil {
		return nil, err
	}
	tree, err := parser.Parse(contents)
	if err != nil || tree == nil || tree.RootNode == nil {
		return nil, err
	}
	defer tree.Delete()
	symbols := make([]core.SymbolWithRange, 0)
	collectSymbols(filepath, tree.RootNode, &symbols)
	return symbols, nil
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
