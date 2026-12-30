// 文件用途：按文档路径维护 AST 与文本历史（LIFO，最新在前）的单例跟踪器，避免重复解析并保留编辑前的原始状态。
// 来源：core/nextEdit/DocumentHistoryTracker.ts
package nextedit

import (
	"fmt"
	"os"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// DocumentHistoryTracker 保存每个文档的历史 AST 与内容。
type DocumentHistoryTracker struct {
	// documentAstMap 从文档路径映射到历史 AST 栈（下标 0 最新）。
	documentAstMap map[string][]*util.Tree
	// documentContentHistoryMap 从文档路径映射到历史内容栈（下标 0 最新）。
	documentContentHistoryMap map[string][]string
}

var documentHistoryTrackerInstance *DocumentHistoryTracker

// GetDocumentHistoryTrackerInstance 返回单例。
func GetDocumentHistoryTrackerInstance() *DocumentHistoryTracker {
	if documentHistoryTrackerInstance == nil {
		documentHistoryTrackerInstance = &DocumentHistoryTracker{
			documentAstMap:            make(map[string][]*util.Tree),
			documentContentHistoryMap: make(map[string][]string),
		}
	}
	return documentHistoryTrackerInstance
}

// AddDocument 记录文档及其首个状态。
func (t *DocumentHistoryTracker) AddDocument(documentPath, documentContent string, ast *util.Tree) {
	t.documentAstMap[documentPath] = []*util.Tree{ast}
	t.documentContentHistoryMap[documentPath] = []string{documentContent}
}

// Push 把新的内容与 AST 压到栈顶；文档不存在时按初始状态登记。
func (t *DocumentHistoryTracker) Push(documentPath, documentContent string, ast *util.Tree) {
	astHistory, hasAst := t.documentAstMap[documentPath]
	documentHistory, hasHistory := t.documentContentHistoryMap[documentPath]

	if !hasAst || !hasHistory {
		fmt.Fprintf(os.Stderr, "Document %s not found in AST tracker\n", documentPath)
		t.AddDocument(documentPath, documentContent, ast)
		return
	}

	t.documentAstMap[documentPath] = append([]*util.Tree{ast}, astHistory...)
	t.documentContentHistoryMap[documentPath] = append([]string{documentContent}, documentHistory...)
}

// GetMostRecentAst 返回最近一次 AST；文档不存在或没有历史时返回 nil。
func (t *DocumentHistoryTracker) GetMostRecentAst(documentPath string) *util.Tree {
	astHistory, ok := t.documentAstMap[documentPath]
	if !ok {
		fmt.Fprintf(os.Stderr, "Document %s not found in AST tracker\n", documentPath)
		return nil
	}
	if len(astHistory) == 0 {
		fmt.Fprintf(os.Stderr, "Document %s has no ASTs\n", documentPath)
		return nil
	}
	return astHistory[0]
}

// GetMostRecentDocumentHistory 返回最近一次文档内容；文档不存在或没有历史时返回 nil。
func (t *DocumentHistoryTracker) GetMostRecentDocumentHistory(documentPath string) *string {
	documentHistory, ok := t.documentContentHistoryMap[documentPath]
	if !ok {
		fmt.Fprintf(os.Stderr, "Document %s not found in AST tracker\n", documentPath)
		return nil
	}
	if len(documentHistory) == 0 {
		fmt.Fprintf(os.Stderr, "Document %s has no history\n", documentPath)
		return nil
	}
	content := documentHistory[0]
	return &content
}

// DeleteDocument 删除一个文档的全部历史。
func (t *DocumentHistoryTracker) DeleteDocument(documentPath string) {
	delete(t.documentAstMap, documentPath)
	delete(t.documentContentHistoryMap, documentPath)
}

// ClearMap 清空所有文档历史。
func (t *DocumentHistoryTracker) ClearMap() {
	t.documentAstMap = make(map[string][]*util.Tree)
	t.documentContentHistoryMap = make(map[string][]string)
}
