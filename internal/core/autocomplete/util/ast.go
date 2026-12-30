// AST 辅助：解析文件并在语法树上定位光标路径与包围范围。
// 来源：core/autocomplete/util/ast.ts
//
// shortcut: 仓库当前未接入 tree-sitter 真实解析后端（Parser.Parse 恒返回错误），
// 且 util.SyntaxNode 没有 startIndex/endIndex 字段；这里的节点范围按子节点 Text 长度累加估算，
// 接入真实解析后端后应改为使用节点索引。
package util

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

// AstPath 是从根到光标所在节点的语法树路径。
type AstPath = []*coreutil.SyntaxNode

// GetAst 解析文件内容；解析器不可用或解析失败时返回 nil（对应 TS 返回 undefined）。
func GetAst(filepath string, fileContents string) *coreutil.Tree {
	parser, err := coreutil.GetParserForFile(filepath)
	if err != nil || parser == nil {
		return nil
	}
	ast, err := parser.Parse(fileContents)
	if err != nil {
		return nil
	}
	return ast
}

// findChildAt 在 node 的 children 中找覆盖 [startIndex, endIndex] 的节点。
// inclusive 为 true 时使用 <= 比较（路径查找），否则使用 <（范围包围判断）。
func findChildAt(node *coreutil.SyntaxNode, startIndex, endIndex int, inclusive bool) *coreutil.SyntaxNode {
	offset := 0
	for _, child := range node.Children {
		childStart := offset
		childEnd := offset + len(child.Text)
		offset = childEnd
		if inclusive {
			if childStart <= startIndex && childEnd >= endIndex {
				return child
			}
		} else if childStart < startIndex && childEnd > endIndex {
			return child
		}
	}
	return nil
}

// GetTreePathAtCursor 返回从根到包含 cursorIndex 的最深子节点的路径。
func GetTreePathAtCursor(ast *coreutil.Tree, cursorIndex int) AstPath {
	if ast == nil || ast.RootNode == nil {
		return nil
	}
	path := AstPath{ast.RootNode}
	for {
		node := path[len(path)-1]
		if node.ChildCount() == 0 {
			break
		}
		child := findChildAt(node, cursorIndex, cursorIndex, true)
		if child == nil {
			break
		}
		path = append(path, child)
	}
	return path
}

func linePrefixByteLen(lines []string, line int) int {
	if line <= 0 {
		return 0
	}
	if line > len(lines) {
		line = len(lines)
	}
	return len(strings.Join(lines[:line], "\n"))
}

// suffixByteLen 返回从第 character 个字符开始到行尾的字节长度（对应 JS slice(character).length）。
func suffixByteLen(line string, character int) int {
	runes := []rune(line)
	if character >= len(runes) {
		return 0
	}
	if character < 0 {
		return len(line)
	}
	return len(string(runes[character:]))
}

// prefixByteLen 返回行首到第 character 个字符的字节长度（对应 JS slice(0, character).length）。
func prefixByteLen(line string, character int) int {
	runes := []rune(line)
	if character >= len(runes) {
		return len(line)
	}
	if character <= 0 {
		return 0
	}
	return len(string(runes[:character]))
}

// GetScopeAroundRange 返回完全包围给定范围的语法节点内容与位置；无 AST 时返回 false。
func GetScopeAroundRange(rng core.RangeInFileWithContents) (core.RangeInFileWithContents, bool) {
	ast := GetAst(rng.Filepath, rng.Contents)
	if ast == nil || ast.RootNode == nil {
		return core.RangeInFileWithContents{}, false
	}

	s := rng.Range.Start
	e := rng.Range.End
	lines := strings.Split(rng.Contents, "\n")
	startIndex := linePrefixByteLen(lines, s.Line)
	if s.Line >= 0 && s.Line < len(lines) {
		startIndex += suffixByteLen(lines[s.Line], s.Character)
	}
	endIndex := linePrefixByteLen(lines, e.Line)
	if e.Line >= 0 && e.Line < len(lines) {
		endIndex += prefixByteLen(lines[e.Line], e.Character)
	}

	node := ast.RootNode
	for node.ChildCount() > 0 {
		child := findChildAt(node, startIndex, endIndex, false)
		if child == nil {
			break
		}
		node = child
	}

	return core.RangeInFileWithContents{
		Contents: node.Text,
		Filepath: rng.Filepath,
		Range: core.Range{
			Start: core.Position{Line: node.StartPosition.Row, Character: node.StartPosition.Column},
			End:   core.Position{Line: node.EndPosition.Row, Character: node.EndPosition.Column},
		},
	}, true
}
