// 语法树查找：在子树里寻找第一个满足条件的节点。
//
// 来源：core/edit/lazy/findInAst.ts
package lazy

import "github.com/linanwanttodo/TNT/internal/core/util"

// FindInAst 从 node 开始查找第一个满足 criterion 的节点；shouldRecurse 为 nil 时始终向下递归。
func FindInAst(
	node *util.SyntaxNode,
	criterion func(*util.SyntaxNode) bool,
	shouldRecurse func(*util.SyntaxNode) bool,
) *util.SyntaxNode {
	if shouldRecurse == nil {
		shouldRecurse = func(*util.SyntaxNode) bool { return true }
	}
	stack := []*util.SyntaxNode{node}
	for len(stack) > 0 {
		current := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if criterion(current) {
			return current
		}
		if shouldRecurse(current) {
			stack = append(stack, current.Children...)
		}
	}
	return nil
}
