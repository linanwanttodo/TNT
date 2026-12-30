// 结构化（形状）代码搜索：用目标语言语法解析模式，`$NAME` 绑定单个节点，
// `$$$NAME` 绑定任意数量的兄弟节点。
//
// 来源：core/util/structuralSearch.ts
//
// shortcut: 解析后端尚未接入（见 tree_sitter.go），当前语法解析不可用时
// compileStructuralPattern 返回 unsupported-language；模式编译与匹配引擎已完整移植，
// 接入后端后即可工作。
package util

import (
	"regexp"
	"strings"
	"sync"
)

const (
	singlePrefix      = "__TNT_META_1_"
	splatPrefix       = "__TNT_META_2_"
	placeholderSuffix = "__"
	anonymousName     = "_"
)

var wrapperTypes = map[string]struct{}{
	"program": {}, "module": {}, "source_file": {}, "translation_unit": {}, "document": {}, "expression_statement": {},
}

var triviaPattern = regexp.MustCompile(`comment|hash_bang|shebang`)

// StructuralMatch 是一次匹配结果（行列从 1 开始，便于编辑器展示）。
type StructuralMatch struct {
	StartLine   int
	StartColumn int
	EndLine     int
	EndColumn   int
	Text        string
	Captures    map[string]string
}

// StructuralSearchOutcome 是搜索结果。
type StructuralSearchOutcome struct {
	Matches      []StructuralMatch
	ReachedLimit bool
}

// CompiledStructuralPattern 是纯数据表示的编译后模式。
type CompiledStructuralPattern struct {
	LanguageID string
	Source     string
	Root       *PatternNode
}

// PatternNode 是模式树节点。
type PatternNode struct {
	Type      string
	Text      string
	IsMeta    bool
	IsSplat   bool
	MetaName  string
	SplatName string
	Children  []*PatternNode
}

// StructuralPatternCompile 是模式编译结果。
type StructuralPatternCompile struct {
	OK      bool
	Pattern *CompiledStructuralPattern
	Reason  string
	Detail  string
}

type placeholderTable struct {
	text         string
	singleByName map[string]string
	splatByName  map[string]string
}

type metaRead struct {
	name  string
	splat bool
	end   int
}

func readIdentifierAt(source string, start int) string {
	if start >= len(source) {
		return ""
	}
	first := source[start]
	if !((first >= 'A' && first <= 'Z') || (first >= 'a' && first <= 'z') || first == '_') {
		return ""
	}
	end := start + 1
	for end < len(source) {
		c := source[end]
		if !((c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_') {
			break
		}
		end++
	}
	return source[start:end]
}

func readMetavariable(source string, start int) (metaRead, bool) {
	if strings.HasPrefix(source[start:], "$$$") {
		name := readIdentifierAt(source, start+3)
		if name == "" {
			return metaRead{}, false
		}
		return metaRead{name: name, splat: true, end: start + 3 + len(name)}, true
	}
	name := readIdentifierAt(source, start+1)
	if name == "" {
		return metaRead{}, false
	}
	return metaRead{name: name, splat: false, end: start + 1 + len(name)}, true
}

// preprocessMetavariables 把 $NAME / $$$NAME 改写为语法可解析的占位标识符；
// 字符串字面量原样复制，引号内的 $ 不会被当作通配符。
func preprocessMetavariables(source string) placeholderTable {
	singleByName := make(map[string]string)
	splatByName := make(map[string]string)
	var out strings.Builder
	index := 0
	for index < len(source) {
		char := source[index]
		if char == '"' || char == '\'' || char == '`' {
			quote := char
			out.WriteByte(char)
			index++
			for index < len(source) {
				inner := source[index]
				out.WriteByte(inner)
				index++
				if inner == '\\' {
					if index < len(source) {
						out.WriteByte(source[index])
						index++
					}
					continue
				}
				if inner == quote {
					break
				}
			}
			continue
		}
		if char == '$' {
			if meta, ok := readMetavariable(source, index); ok {
				prefix := singlePrefix
				if meta.splat {
					prefix = splatPrefix
				}
				placeholder := prefix + meta.name + placeholderSuffix
				if meta.splat {
					splatByName[placeholder] = meta.name
				} else {
					singleByName[placeholder] = meta.name
				}
				out.WriteString(placeholder)
				index = meta.end
				continue
			}
		}
		out.WriteByte(char)
		index++
	}
	return placeholderTable{text: out.String(), singleByName: singleByName, splatByName: splatByName}
}

func placeholderName(text, prefix string, names map[string]string) (string, bool) {
	if !strings.HasPrefix(text, prefix) || !strings.HasSuffix(text, placeholderSuffix) {
		return "", false
	}
	name, ok := names[text]
	return name, ok
}

func isTrivia(node *SyntaxNode) bool {
	return triviaPattern.MatchString(node.Type)
}

func compilePatternNode(node *SyntaxNode, singleByName, splatByName map[string]string) *PatternNode {
	text := node.Text
	if splatName, ok := placeholderName(text, splatPrefix, splatByName); ok {
		return &PatternNode{Type: node.Type, Text: text, IsSplat: true, SplatName: splatName}
	}
	if metaName, ok := placeholderName(text, singlePrefix, singleByName); ok {
		return &PatternNode{Type: node.Type, Text: text, IsMeta: true, MetaName: metaName}
	}
	children := make([]*PatternNode, 0, len(node.Children))
	for _, child := range node.Children {
		if isTrivia(child) {
			continue
		}
		// `function $A() { $$$B }` 里的 splat 会落在 expression_statement 包装里，
		// 折叠后才能代表整段语句序列。
		if child.Type == "expression_statement" && child.NamedChildCount() == 1 {
			first := child.NamedChild(0)
			if first != nil {
				if _, ok := placeholderName(first.Text, splatPrefix, splatByName); ok {
					children = append(children, compilePatternNode(first, singleByName, splatByName))
					continue
				}
			}
		}
		children = append(children, compilePatternNode(child, singleByName, splatByName))
	}
	return &PatternNode{Type: node.Type, Text: text, Children: children}
}

var (
	parserMu          sync.Mutex
	parsersByLanguage = make(map[string]*Parser)
)

func languageIDFor(filepath string) string {
	extension := GetURIFileExtension(filepath)
	if extension == "" {
		return ""
	}
	return string(SupportedLanguages[extension])
}

func parserForPath(filepath string) *Parser {
	languageID := languageIDFor(filepath)
	if languageID == "" {
		return nil
	}
	parserMu.Lock()
	cached := parsersByLanguage[languageID]
	parserMu.Unlock()
	if cached != nil {
		return cached
	}
	language, ok := GetLanguageForFile(filepath)
	if !ok || language == nil {
		return nil
	}
	parser := &Parser{}
	parser.SetLanguage(language)
	parserMu.Lock()
	parsersByLanguage[languageID] = parser
	parserMu.Unlock()
	return parser
}

func parserForLanguageID(languageID string) *Parser {
	parserMu.Lock()
	defer parserMu.Unlock()
	return parsersByLanguage[languageID]
}

func firstErrorNode(node *SyntaxNode) *SyntaxNode {
	if node.IsError() || node.IsMissing() {
		return node
	}
	for _, child := range node.Children {
		if found := firstErrorNode(child); found != nil {
			return found
		}
	}
	return nil
}

func truncateDetail(text string, limit int) string {
	flat := strings.TrimSpace(whitespaceRe.ReplaceAllString(text, " "))
	runes := []rune(flat)
	if len(runes) > limit {
		return string(runes[:limit]) + "…"
	}
	return flat
}

var whitespaceRe = regexp.MustCompile(`\s+`)

// CompileStructuralPattern 预编译一个结构模式；samplePath 决定使用哪种语法。
func CompileStructuralPattern(samplePath, source string) StructuralPatternCompile {
	parser := parserForPath(samplePath)
	languageID := languageIDFor(samplePath)
	if parser == nil || languageID == "" {
		return StructuralPatternCompile{OK: false, Reason: "unsupported-language"}
	}
	preprocessed := preprocessMetavariables(source)
	if strings.TrimSpace(preprocessed.text) == "" {
		return StructuralPatternCompile{OK: false, Reason: "empty-pattern"}
	}
	tree, err := parser.Parse(preprocessed.text)
	if err != nil || tree == nil || tree.RootNode == nil {
		return StructuralPatternCompile{OK: false, Reason: "unsupported-language"}
	}
	defer tree.Delete()
	if tree.RootNode.HasError() {
		errorNode := firstErrorNode(tree.RootNode)
		detail := ""
		if errorNode != nil {
			detail = `near "` + truncateDetail(errorNode.Text, 80) + `"`
		}
		return StructuralPatternCompile{OK: false, Reason: "parse-error", Detail: detail}
	}
	node := tree.RootNode
	for {
		if _, isWrapper := wrapperTypes[node.Type]; !isWrapper || node.NamedChildCount() != 1 {
			break
		}
		node = node.NamedChild(0)
	}
	if node.ChildCount() == 0 {
		return StructuralPatternCompile{OK: false, Reason: "empty-pattern"}
	}
	root := compilePatternNode(node, preprocessed.singleByName, preprocessed.splatByName)
	if root.IsMeta || root.IsSplat {
		return StructuralPatternCompile{OK: false, Reason: "bare-metavariable"}
	}
	return StructuralPatternCompile{OK: true, Pattern: &CompiledStructuralPattern{
		LanguageID: languageID,
		Source:     source,
		Root:       root,
	}}
}

type bindings map[string]string

func cloneBindings(source bindings) bindings {
	next := make(bindings, len(source)+1)
	for key, value := range source {
		next[key] = value
	}
	return next
}

func bindingKey(splat bool, name string) string {
	if splat {
		return "s:" + name
	}
	return "v:" + name
}

func namedText(nodes []*SyntaxNode) string {
	parts := make([]string, 0, len(nodes))
	for _, node := range nodes {
		if node.IsNamed() {
			parts = append(parts, node.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func matchPatternNode(pattern *PatternNode, node *SyntaxNode, current bindings) (bindings, bool) {
	if pattern.IsMeta {
		if !node.IsNamed() {
			return nil, false
		}
		key := bindingKey(false, pattern.MetaName)
		if bound, ok := current[key]; ok {
			if bound != node.Text {
				return nil, false
			}
			return current, true
		}
		next := cloneBindings(current)
		next[key] = node.Text
		return next, true
	}
	if pattern.IsSplat {
		key := bindingKey(true, pattern.SplatName)
		if bound, ok := current[key]; ok && bound != node.Text {
			return nil, false
		}
		next := cloneBindings(current)
		next[key] = node.Text
		return next, true
	}
	if pattern.Type != node.Type {
		return nil, false
	}
	if len(pattern.Children) == 0 {
		if node.ChildCount() != 0 {
			return nil, false
		}
		if pattern.Text != node.Text {
			return nil, false
		}
		return current, true
	}
	return matchSequence(pattern.Children, node.Children, 0, 0, current)
}

func matchSequence(patterns []*PatternNode, nodes []*SyntaxNode, patternIndex, nodeIndex int, current bindings) (bindings, bool) {
	if patternIndex == len(patterns) {
		if nodeIndex == len(nodes) {
			return current, true
		}
		return nil, false
	}
	item := patterns[patternIndex]
	if item.IsSplat {
		key := bindingKey(true, item.SplatName)
		bound, hasBound := current[key]
		for end := nodeIndex; end <= len(nodes); end++ {
			captured := namedText(nodes[nodeIndex:end])
			if hasBound && bound != captured {
				continue
			}
			next := current
			if !hasBound {
				next = cloneBindings(current)
				next[key] = captured
			}
			if result, ok := matchSequence(patterns, nodes, patternIndex+1, end, next); ok {
				return result, true
			}
		}
		return nil, false
	}
	if nodeIndex >= len(nodes) {
		return nil, false
	}
	if isTrivia(nodes[nodeIndex]) {
		// 目标里的 trivia 在模式里也被剥掉了，跳过而不是让整次匹配失败。
		return matchSequence(patterns, nodes, patternIndex, nodeIndex+1, current)
	}
	after, ok := matchPatternNode(item, nodes[nodeIndex], current)
	if !ok {
		return nil, false
	}
	return matchSequence(patterns, nodes, patternIndex+1, nodeIndex+1, after)
}

func toStructuralMatch(node *SyntaxNode, current bindings) StructuralMatch {
	captures := make(map[string]string)
	for key, text := range current {
		name := key[2:]
		if name == anonymousName {
			continue
		}
		captures[name] = text
	}
	return StructuralMatch{
		StartLine:   node.StartPosition.Row + 1,
		StartColumn: node.StartPosition.Column + 1,
		EndLine:     node.EndPosition.Row + 1,
		EndColumn:   node.EndPosition.Column + 1,
		Text:        node.Text,
		Captures:    captures,
	}
}

func walkMatches(root *SyntaxNode, limit int, matchesAt func(*SyntaxNode) (bindings, bool)) StructuralSearchOutcome {
	matches := make([]StructuralMatch, 0)
	reachedLimit := false
	var visit func(node *SyntaxNode)
	visit = func(node *SyntaxNode) {
		if reachedLimit {
			return
		}
		if current, ok := matchesAt(node); ok {
			matches = append(matches, toStructuralMatch(node, current))
			if len(matches) >= limit {
				reachedLimit = true
				return
			}
			// 最外层匹配即报告项，继续下钻会在每层嵌套重复列出同一结构。
			return
		}
		for _, child := range node.NamedChildren {
			if isTrivia(child) {
				continue
			}
			visit(child)
		}
	}
	visit(root)
	return StructuralSearchOutcome{Matches: matches, ReachedLimit: reachedLimit}
}

// FindStructuralMatches 在文件内容中查找匹配编译模式的结构；解析器不可用时返回 nil。
func FindStructuralMatches(filepath, contents string, compiled *CompiledStructuralPattern, limit int) *StructuralSearchOutcome {
	parser := parserForLanguageID(compiled.LanguageID)
	if parser == nil {
		return nil
	}
	tree, err := parser.Parse(contents)
	if err != nil || tree == nil || tree.RootNode == nil {
		return nil
	}
	defer tree.Delete()
	outcome := walkMatches(tree.RootNode, limit, func(node *SyntaxNode) (bindings, bool) {
		return matchPatternNode(compiled.Root, node, bindings{})
	})
	return &outcome
}

// FindNodesOfKinds 查找指定节点类型的节点；解析器不可用时返回 nil。
func FindNodesOfKinds(filepath, contents string, kinds []string, limit int) *StructuralSearchOutcome {
	parser := parserForPath(filepath)
	if parser == nil {
		return nil
	}
	kindSet := make(map[string]struct{}, len(kinds))
	for _, kind := range kinds {
		kindSet[kind] = struct{}{}
	}
	tree, err := parser.Parse(contents)
	if err != nil || tree == nil || tree.RootNode == nil {
		return nil
	}
	defer tree.Delete()
	outcome := walkMatches(tree.RootNode, limit, func(node *SyntaxNode) (bindings, bool) {
		if _, ok := kindSet[node.Type]; ok {
			return bindings{}, true
		}
		return nil, false
	})
	return &outcome
}
