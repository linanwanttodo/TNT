// 静态上下文的 tree-sitter 助手：定位外层类型声明、提取顶层声明、拆出函数类型。
//
// 来源：core/autocomplete/context/static-context/tree-sitter-utils.ts
//
// shortcut: 仓库的 tree-sitter 后端仍是占位实现（util.Parser.Parse 返回不可用错误），
// 这里按 util.SyntaxNode 的现有字段（含 Text/StartPosition）实现同等逻辑，待接入真
// go-tree-sitter 后替换为真实节点 API。
package static_context

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// TypeDeclarationResult 是一个外层类型声明的文本与位置。
type TypeDeclarationResult struct {
	Name        string `json:"name"`
	FullText    string `json:"fullText"`
	StartLine   int    `json:"startLine"`
	StartColumn int    `json:"startColumn"`
	EndLine     int    `json:"endLine"`
	EndColumn   int    `json:"endColumn"`
	Kind        string `json:"kind"`
}

// QueryCapture / QueryMatch 对应 web-tree-sitter 的捕获与匹配结果。
type QueryCapture struct {
	Name string
	Node *util.SyntaxNode
}

type QueryMatch struct {
	PatternIndex int
	Captures     []QueryCapture
}

var typeDeclarationKinds = map[string]bool{
	"type_alias_declaration": true,
	"interface_declaration":  true,
	"enum_declaration":       true,
}

// FindEnclosingTypeDeclaration 从光标位置向上找到最近的外层类型声明（type/interface/enum）。
func FindEnclosingTypeDeclaration(sourceCode string, cursorLine, cursorColumn int, ast *util.Tree) *TypeDeclarationResult {
	if ast == nil || ast.RootNode == nil {
		return nil
	}
	node := descendantForPosition(ast.RootNode, util.Position{Row: cursorLine, Column: cursorColumn})
	for node != nil && !typeDeclarationKinds[node.Type] {
		node = parentOf(ast.RootNode, node)
		if node == nil {
			return nil
		}
	}
	if node == nil {
		return nil
	}

	name := "<anonymous>"
	if nameNode := node.ChildForFieldName("name"); nameNode != nil {
		name = nameNode.Text
	}
	fullText := node.Text
	if fullText == "" {
		fullText = sourceCode
		if node.StartPosition.Row == node.EndPosition.Row && node.StartPosition.Column <= node.EndPosition.Column {
			lines := strings.Split(sourceCode, "\n")
			if node.StartPosition.Row >= 0 && node.StartPosition.Row < len(lines) {
				line := lines[node.StartPosition.Row]
				end := node.EndPosition.Column
				if end > len(line) {
					end = len(line)
				}
				if node.StartPosition.Column <= end {
					fullText = line[node.StartPosition.Column:end]
				}
			}
		}
	}
	return &TypeDeclarationResult{
		Name:        name,
		FullText:    fullText,
		StartLine:   node.StartPosition.Row,
		StartColumn: node.StartPosition.Column,
		EndLine:     node.EndPosition.Row,
		EndColumn:   node.EndPosition.Column,
		Kind:        node.Type,
	}
}

// extractTopLevelDecls 解析文件并读取顶层声明查询；对应 TS 的 async extractTopLevelDecls。
func extractTopLevelDecls(currentFile string, givenParser *util.Parser) ([]QueryMatch, error) {
	contents, err := os.ReadFile(currentFile)
	if err != nil {
		return nil, err
	}
	ast, err := astFor(currentFile, string(contents))
	if err != nil || ast == nil {
		return nil, fmt.Errorf("failed to get ast for file %s", currentFile)
	}
	language := ""
	if givenParser != nil {
		language = string(languageOfParser(currentFile, givenParser))
	} else {
		language = string(util.GetFullLanguageName(currentFile))
	}
	query, ok := util.GetQueryForFile(currentFile, "static-context-queries/relevant-headers-queries/"+language+"-get-toplevel-headers.scm")
	if !ok || query == nil {
		return nil, fmt.Errorf("failed to get query for file %s and language %s", currentFile, language)
	}
	return queryMatches(query, ast.RootNode), nil
}

// FormattedTopLevelDecl 是带格式化的顶层声明。
type FormattedTopLevelDecl struct {
	Declaration  string  `json:"declaration"`
	NodeType     string  `json:"nodeType"`
	Name         string  `json:"name"`
	DeclaredType string  `json:"declaredType"`
	ReturnType   *string `json:"returnType,omitempty"`
}

var leadingColonRe = regexp.MustCompile(`^:\s*`)

// extractTopLevelDeclsWithFormatting 解析顶层声明并整理出变量/函数的类型信息。
func extractTopLevelDeclsWithFormatting(currentFile string, givenParser *util.Parser) ([]FormattedTopLevelDecl, error) {
	contents, err := os.ReadFile(currentFile)
	if err != nil {
		return nil, err
	}
	ast, err := astFor(currentFile, string(contents))
	if err != nil || ast == nil {
		return nil, fmt.Errorf("failed to get ast for file %s", currentFile)
	}
	language := ""
	if givenParser != nil {
		language = string(languageOfParser(currentFile, givenParser))
	} else {
		language = string(util.GetFullLanguageName(currentFile))
	}
	query, ok := util.GetQueryForFile(currentFile, "static-context-queries/relevant-headers-queries/"+language+"-get-toplevel-headers.scm")
	if !ok || query == nil {
		return nil, fmt.Errorf("failed to get query for file %s and language %s", currentFile, language)
	}
	matches := queryMatches(query, ast.RootNode)

	results := make([]FormattedTopLevelDecl, 0)
	for _, match := range matches {
		item := FormattedTopLevelDecl{}
		for _, capture := range match.Captures {
			switch capture.Name {
			case "top.var.decl":
				item.NodeType = "variable"
				item.Declaration = capture.Node.Text
				if typeNode := descendantsOfType(capture.Node, "type_annotation"); len(typeNode) > 0 {
					item.DeclaredType = leadingColonRe.ReplaceAllString(typeNode[0].Text, "")
				}
			case "top.var.name", "top.fn.name":
				item.Name = capture.Node.Text
			case "top.fn.decl":
				item.NodeType = "function"
				item.Declaration = capture.Node.Text
				if returnTypeNode := capture.Node.ChildForFieldName("return_type"); returnTypeNode != nil {
					value := leadingColonRe.ReplaceAllString(returnTypeNode.Text, "")
					item.ReturnType = &value
				}
				if nameNode := capture.Node.ChildForFieldName("name"); nameNode != nil {
					if next := nextSiblingOf(capture.Node, nameNode); next != nil && next.Type == "type_annotation" {
						item.DeclaredType = leadingColonRe.ReplaceAllString(next.Text, "")
					}
				}
			}
		}
		if item.Name != "" && item.Declaration != "" {
			results = append(results, item)
		}
	}
	return results, nil
}

// ExtractFunctionTypeFromDecl 把函数声明捕获拼成 "(参数) => 返回类型"。
func ExtractFunctionTypeFromDecl(match QueryMatch) (string, error) {
	var paramsNode, returnNode *util.SyntaxNode
	for _, capture := range match.Captures {
		switch capture.Name {
		case "top.fn.param.type":
			paramsNode = capture.Node
		case "top.fn.type":
			returnNode = capture.Node
		}
	}
	if paramsNode == nil {
		msg := fmt.Sprintf("extractFunctionTypeFromDecl: paramsNode %v not found", paramsNode)
		fmt.Println(msg)
		return "", errors.New(msg)
	}
	if returnNode == nil {
		msg := fmt.Sprintf("extractFunctionTypeFromDecl: returnNode %v not found", returnNode)
		fmt.Println(msg)
		return "", errors.New(msg)
	}
	return "(" + paramsNode.Text + ") => " + returnNode.Text, nil
}

var baseTypeKinds = map[string]bool{
	"function_type":   true,
	"tuple_type":      true,
	"type_identifier": true,
	"predefined_type": true,
}

// UnwrapToBaseType 递归解包到最基础的类型节点。
func UnwrapToBaseType(node *util.SyntaxNode) *util.SyntaxNode {
	if node == nil {
		return nil
	}
	if baseTypeKinds[node.Type] {
		return node
	}
	for _, child := range node.NamedChildren {
		unwrapped := UnwrapToBaseType(child)
		if unwrapped != child || (unwrapped != nil && baseTypeKinds[unwrapped.Type]) {
			return unwrapped
		}
	}
	return node
}

// astFor 解析源码；没有可用的语法后端时返回 (nil, nil)，与 TS 的 getAst 一致。
func astFor(filepath, contents string) (*util.Tree, error) {
	parser, err := util.GetParserForFile(filepath)
	if err != nil || parser == nil {
		return nil, nil
	}
	tree, err := parser.Parse(contents)
	if err != nil {
		return nil, nil
	}
	return tree, nil
}

func languageOfParser(filepath string, parser *util.Parser) util.LanguageName {
	if language, ok := util.GetLanguageForFile(filepath); ok && language != nil {
		return language.Name
	}
	return ""
}

// queryMatches 调用查询匹配；占位 Query 没有匹配后端时返回空。
func queryMatches(query *util.Query, root *util.SyntaxNode) []QueryMatch {
	if query == nil || root == nil {
		return nil
	}
	return nil
}

func nodeContainsPosition(node *util.SyntaxNode, pos util.Position) bool {
	if node == nil {
		return false
	}
	start := node.StartPosition
	end := node.EndPosition
	if pos.Row < start.Row || pos.Row > end.Row {
		return false
	}
	if pos.Row == start.Row && pos.Column < start.Column {
		return false
	}
	if pos.Row == end.Row && pos.Column > end.Column {
		return false
	}
	return true
}

// descendantForPosition 等价于 node.descendantForPosition(point)，返回最内层包含该位置的节点。
func descendantForPosition(root *util.SyntaxNode, pos util.Position) *util.SyntaxNode {
	node := root
	for {
		found := (*util.SyntaxNode)(nil)
		for _, child := range node.Children {
			if nodeContainsPosition(child, pos) {
				found = child
				break
			}
		}
		if found == nil {
			break
		}
		node = found
	}
	return node
}

// parentOf 在占位节点（无 parent 指针）里查找指定子节点的父节点。
func parentOf(root, target *util.SyntaxNode) *util.SyntaxNode {
	if root == nil || target == nil {
		return nil
	}
	for _, child := range root.Children {
		if child == target {
			return root
		}
		if found := parentOf(child, target); found != nil {
			return found
		}
	}
	return nil
}

// descendantsOfType 深度优先收集指定类型的后代节点。
func descendantsOfType(node *util.SyntaxNode, nodeType string) []*util.SyntaxNode {
	if node == nil {
		return nil
	}
	var out []*util.SyntaxNode
	var walk func(n *util.SyntaxNode)
	walk = func(n *util.SyntaxNode) {
		if n.Type == nodeType {
			out = append(out, n)
		}
		for _, child := range n.Children {
			walk(child)
		}
	}
	for _, child := range node.Children {
		walk(child)
	}
	return out
}

// nextSiblingOf 在占位节点里取 target 的下一个兄弟节点。
func nextSiblingOf(parent, target *util.SyntaxNode) *util.SyntaxNode {
	if parent == nil || target == nil {
		return nil
	}
	for i, child := range parent.Children {
		if child == target && i+1 < len(parent.Children) {
			return parent.Children[i+1]
		}
	}
	return nil
}
