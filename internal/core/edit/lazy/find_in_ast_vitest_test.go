// 语法树查找测试（翻译自 core/edit/lazy/findInAst.vitest.ts）。
//
// 来源：core/edit/lazy/findInAst.vitest.ts
package lazy

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

func createMockSyntaxNode(nodeType string, children []*util.SyntaxNode) *util.SyntaxNode {
	return &util.SyntaxNode{
		Type:     nodeType,
		Children: children,
	}
}

func TestFindInAst(t *testing.T) {
	isFunction := func(node *util.SyntaxNode) bool { return node.Type == "function" }

	t.Run("should find a node matching the criterion", func(t *testing.T) {
		mockAst := createMockSyntaxNode("root", []*util.SyntaxNode{
			createMockSyntaxNode("child1", nil),
			createMockSyntaxNode("function", []*util.SyntaxNode{createMockSyntaxNode("child2", nil)}),
		})
		result := FindInAst(mockAst, isFunction, nil)
		if result == nil || result.Type != "function" {
			t.Fatalf("result = %#v", result)
		}
	})

	t.Run("should return null if no node matches the criterion", func(t *testing.T) {
		mockAst := createMockSyntaxNode("root", []*util.SyntaxNode{
			createMockSyntaxNode("child1", nil),
			createMockSyntaxNode("child2", nil),
		})
		if result := FindInAst(mockAst, isFunction, nil); result != nil {
			t.Fatalf("result = %#v", result)
		}
	})

	t.Run("should find a nested node matching the criterion", func(t *testing.T) {
		mockAst := createMockSyntaxNode("root", []*util.SyntaxNode{
			createMockSyntaxNode("child1", []*util.SyntaxNode{
				createMockSyntaxNode("child2", []*util.SyntaxNode{createMockSyntaxNode("function", nil)}),
			}),
			createMockSyntaxNode("child3", nil),
		})
		result := FindInAst(mockAst, isFunction, nil)
		if result == nil || result.Type != "function" {
			t.Fatalf("result = %#v", result)
		}
	})

	t.Run("should return the first node matching the criterion in depth-first traversal", func(t *testing.T) {
		firstFunctionNode := createMockSyntaxNode("function", nil)
		secondFunctionNode := createMockSyntaxNode("function", nil)
		mockAst := createMockSyntaxNode("root", []*util.SyntaxNode{
			firstFunctionNode,
			createMockSyntaxNode("child1", []*util.SyntaxNode{secondFunctionNode}),
		})
		result := FindInAst(mockAst, isFunction, nil)
		if result == nil || result.Type != "function" {
			t.Fatalf("result = %#v", result)
		}
		// 对应 TS 的 JSON.stringify(result) === JSON.stringify(firstFunctionNode)：
		// mock 节点序列化后只有 type/children/childCount，故比较结构等价。
		if result.Type != firstFunctionNode.Type || !reflect.DeepEqual(result.Children, firstFunctionNode.Children) {
			t.Fatalf("result = %#v, want equivalent of %#v", result, firstFunctionNode)
		}
	})

	t.Run("should return the root node if it matches the criterion", func(t *testing.T) {
		mockAst := createMockSyntaxNode("function", []*util.SyntaxNode{
			createMockSyntaxNode("child1", nil),
			createMockSyntaxNode("child2", nil),
		})
		result := FindInAst(mockAst, isFunction, nil)
		if result != mockAst {
			t.Fatalf("result = %#v, want root %#v", result, mockAst)
		}
	})

	t.Run("should return null when searching an empty tree", func(t *testing.T) {
		mockAst := createMockSyntaxNode("root", nil)
		if result := FindInAst(mockAst, isFunction, nil); result != nil {
			t.Fatalf("result = %#v", result)
		}
	})
}
