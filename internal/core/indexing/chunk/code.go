// 代码分块：按语法树折叠函数/类体，保证分块不超过 token 上限。
// 来源：core/indexing/chunk/code.ts
package chunk

import (
	"context"
	"errors"
	"iter"
	"strings"
	"unicode/utf8"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// FUNCTION_BLOCK_NODE_TYPES / FUNCTION_DECLARATION_NODE_TYPEs 是语法节点类型集合。
var FunctionBlockNodeTypes = []string{"block", "statement_block"}

var FunctionDeclarationNodeTypes = []string{
	"method_definition",
	"function_definition",
	"function_item",
	"function_declaration",
	"method_declaration",
}

func offsetAt(source string, pos util.Position) int {
	row := 0
	offset := 0
	for offset < len(source) && row < pos.Row {
		if source[offset] == '\n' {
			row++
		}
		offset++
	}
	column := 0
	for offset < len(source) && column < pos.Column {
		_, size := utf8.DecodeRuneInString(source[offset:])
		if size <= 0 {
			break
		}
		offset += size
		column++
	}
	return offset
}

func nodeStart(node *util.SyntaxNode, code string) int {
	return offsetAt(code, node.StartPosition)
}

func nodeEnd(node *util.SyntaxNode, code string) int {
	return offsetAt(code, node.EndPosition)
}

func sliceRange(code string, start, end int) string {
	if start < 0 {
		start = 0
	}
	if end > len(code) {
		end = len(code)
	}
	if start > end {
		return ""
	}
	return code[start:end]
}

func collapsedReplacement(node *util.SyntaxNode) string {
	if node != nil && node.Type == "statement_block" {
		return "{ ... }"
	}
	return "..."
}

func firstChild(node *util.SyntaxNode, grammarNames ...string) *util.SyntaxNode {
	if node == nil {
		return nil
	}
	for _, child := range node.Children {
		for _, name := range grammarNames {
			if child.Type == name {
				return child
			}
		}
	}
	return nil
}

func containsString(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}

func countTokens(ctx context.Context, text string) (int, error) {
	return llm.CountTokensAsync(ctx, text, "")
}

func collapseChildren(
	ctx context.Context,
	node *util.SyntaxNode,
	code string,
	blockTypes []string,
	collapseTypes []string,
	collapseBlockTypes []string,
	maxChunkSize int,
) (string, error) {
	code = sliceRange(code, 0, nodeEnd(node, code))
	block := firstChild(node, blockTypes...)
	collapsedChildren := []string{}

	if block != nil {
		childrenToCollapse := []*util.SyntaxNode{}
		for _, child := range block.Children {
			if containsString(collapseTypes, child.Type) {
				childrenToCollapse = append(childrenToCollapse, child)
			}
		}
		for i := len(childrenToCollapse) - 1; i >= 0; i-- {
			child := childrenToCollapse[i]
			grandChild := firstChild(child, collapseBlockTypes...)
			if grandChild != nil {
				start := nodeStart(grandChild, code)
				end := nodeEnd(grandChild, code)
				replacement := collapsedReplacement(grandChild)
				collapsedChild := sliceRange(code, nodeStart(child, code), start) + replacement
				code = sliceRange(code, 0, start) + replacement + sliceRange(code, end, len(code))
				collapsedChildren = append([]string{collapsedChild}, collapsedChildren...)
			}
		}
	}
	code = sliceRange(code, nodeStart(node, code), len(code))
	removedChild := false
	for len(collapsedChildren) > 0 {
		tokens, err := countTokens(ctx, strings.TrimSpace(code))
		if err != nil {
			return "", err
		}
		if tokens <= maxChunkSize {
			break
		}
		removedChild = true
		childCode := collapsedChildren[len(collapsedChildren)-1]
		collapsedChildren = collapsedChildren[:len(collapsedChildren)-1]
		index := strings.LastIndex(code, childCode)
		if index > 0 {
			code = code[:index] + code[index+len(childCode):]
		}
	}

	if removedChild {
		lines := strings.Split(code, "\n")
		firstWhiteSpaceInGroup := -1
		for i := len(lines) - 1; i >= 0; i-- {
			if strings.TrimSpace(lines[i]) == "" {
				if firstWhiteSpaceInGroup < 0 {
					firstWhiteSpaceInGroup = i
				}
			} else {
				if firstWhiteSpaceInGroup-i > 1 {
					lines = append(append([]string{}, lines[:i+1]...), lines[firstWhiteSpaceInGroup+1:]...)
				}
				firstWhiteSpaceInGroup = -1
			}
		}
		code = strings.Join(lines, "\n")
	}
	return code, nil
}

func constructClassDefinitionChunk(ctx context.Context, node *util.SyntaxNode, code string, maxChunkSize int) (string, error) {
	return collapseChildren(
		ctx,
		node,
		code,
		[]string{"block", "class_body", "declaration_list"},
		FunctionDeclarationNodeTypes,
		FunctionBlockNodeTypes,
		maxChunkSize,
	)
}

func constructFunctionDefinitionChunk(
	ctx context.Context,
	node *util.SyntaxNode,
	code string,
	maxChunkSize int,
	parent *util.SyntaxNode,
	grandparent *util.SyntaxNode,
) (string, error) {
	if len(node.Children) == 0 {
		return sliceRange(code, nodeStart(node, code), nodeEnd(node, code)), nil
	}
	bodyNode := node.Children[len(node.Children)-1]
	collapsedBody := collapsedReplacement(bodyNode)
	signature := sliceRange(code, nodeStart(node, code), nodeStart(bodyNode, code))
	funcText := signature + collapsedBody

	isInClass := parent != nil &&
		containsString([]string{"block", "declaration_list"}, parent.Type) &&
		grandparent != nil &&
		containsString([]string{"class_definition", "impl_item"}, grandparent.Type)

	if isInClass {
		classBlock := parent
		classHeader := sliceRange(code, nodeStart(grandparent, code), nodeStart(classBlock, code))
		indent := strings.Repeat(" ", node.StartPosition.Column)
		combined := classHeader + "...\n\n" + indent + funcText
		if tokens, err := countTokens(ctx, combined); err == nil && tokens <= maxChunkSize {
			return combined, nil
		}
		if tokens, err := countTokens(ctx, funcText); err == nil && tokens <= maxChunkSize {
			return funcText, nil
		}
		firstLine := strings.Split(signature, "\n")[0]
		minimal := firstLine + " " + collapsedBody
		if tokens, err := countTokens(ctx, minimal); err == nil && tokens <= maxChunkSize {
			return minimal, nil
		}
		return collapsedBody, nil
	}

	if tokens, err := countTokens(ctx, funcText); err == nil && tokens <= maxChunkSize {
		return funcText, nil
	}
	firstLine := strings.Split(signature, "\n")[0]
	minimal := firstLine + " " + collapsedBody
	if tokens, err := countTokens(ctx, minimal); err == nil && tokens <= maxChunkSize {
		return minimal, nil
	}
	return collapsedBody, nil
}

func isCollapsedNodeConstructor(nodeType string) bool {
	switch nodeType {
	case "class_definition", "class_declaration", "impl_item",
		"function_definition", "function_declaration", "function_item",
		"method_declaration":
		return true
	}
	return false
}

func constructCollapsedNode(ctx context.Context, node *util.SyntaxNode, code string, maxChunkSize int, parent, grandparent *util.SyntaxNode) (string, error) {
	switch node.Type {
	case "class_definition", "class_declaration", "impl_item":
		return constructClassDefinitionChunk(ctx, node, code, maxChunkSize)
	default:
		return constructFunctionDefinitionChunk(ctx, node, code, maxChunkSize, parent, grandparent)
	}
}

func maybeYieldChunk(ctx context.Context, node *util.SyntaxNode, code string, maxChunkSize int, root bool) *core.ChunkWithoutID {
	if root || isCollapsedNodeConstructor(node.Type) {
		text := node.Text
		if text == "" {
			text = sliceRange(code, nodeStart(node, code), nodeEnd(node, code))
		}
		tokens, err := countTokens(ctx, text)
		if err == nil && tokens < maxChunkSize {
			return &core.ChunkWithoutID{
				Content:   text,
				StartLine: node.StartPosition.Row,
				EndLine:   node.EndPosition.Row,
			}
		}
	}
	return nil
}

func collectSmartCollapsedChunks(
	ctx context.Context,
	node *util.SyntaxNode,
	code string,
	maxChunkSize int,
	root bool,
	ancestors []*util.SyntaxNode,
	out *[]core.ChunkWithoutID,
) error {
	if len(ancestors) > 0 && node == nil {
		return nil
	}
	if node == nil {
		return nil
	}
	if chunk := maybeYieldChunk(ctx, node, code, maxChunkSize, root); chunk != nil {
		*out = append(*out, *chunk)
		return nil
	}
	var parent, grandparent *util.SyntaxNode
	if len(ancestors) > 0 {
		parent = ancestors[len(ancestors)-1]
	}
	if len(ancestors) > 1 {
		grandparent = ancestors[len(ancestors)-2]
	}
	if isCollapsedNodeConstructor(node.Type) {
		content, err := constructCollapsedNode(ctx, node, code, maxChunkSize, parent, grandparent)
		if err != nil {
			return err
		}
		*out = append(*out, core.ChunkWithoutID{
			Content:   content,
			StartLine: node.StartPosition.Row,
			EndLine:   node.EndPosition.Row,
		})
	}
	nextAncestors := append(append([]*util.SyntaxNode{}, ancestors...), node)
	for _, child := range node.Children {
		if err := collectSmartCollapsedChunks(ctx, child, code, maxChunkSize, false, nextAncestors, out); err != nil {
			return err
		}
	}
	return nil
}

// CodeChunker 用语法树把源码切成不超过 maxChunkSize token 的分块。
func CodeChunker(ctx context.Context, filepath, contents string, maxChunkSize int) ([]core.ChunkWithoutID, error) {
	if strings.TrimSpace(contents) == "" {
		return []core.ChunkWithoutID{}, nil
	}
	parser, err := util.GetParserForFile(filepath)
	if err != nil {
		return nil, err
	}
	if parser == nil {
		return nil, errors.New("Failed to load parser for file " + filepath + ": ")
	}
	tree, err := parser.Parse(contents)
	if err != nil {
		return nil, err
	}
	if tree == nil || tree.RootNode == nil {
		return nil, errors.New("Failed to parse file " + filepath)
	}
	result := []core.ChunkWithoutID{}
	if err := collectSmartCollapsedChunks(ctx, tree.RootNode, contents, maxChunkSize, true, nil, &result); err != nil {
		return nil, err
	}
	return result, nil
}

func init() {
	// chunk.go 用钩子避免与 code.go 形成编译顺序依赖；这里注册真实代码分块器，
	// 解析失败时按 TS 行为回退到基础分块。
	SetCodeChunkerHook(func(ctx context.Context, fileURI, contents string, maxChunkSize int) iter.Seq[core.ChunkWithoutID] {
		return func(yield func(core.ChunkWithoutID) bool) {
			chunks, err := CodeChunker(ctx, fileURI, contents, maxChunkSize)
			if err != nil {
				for chunk := range BasicChunker(contents, maxChunkSize) {
					if !yield(chunk) {
						return
					}
				}
				return
			}
			for _, chunk := range chunks {
				if !yield(chunk) {
					return
				}
			}
		}
	})
}
