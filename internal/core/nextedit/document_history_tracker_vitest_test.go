// 文件用途：DocumentHistoryTracker 的等价测试（翻译自 TS vitest）。
// 来源：core/nextEdit/DocumentHistoryTracker.vitest.ts
package nextedit

import (
	"io"
	"os"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

const (
	dhtTestDocPath  = "/test/document.ts"
	dhtTestContent1 = "const x = 1;"
	dhtTestContent2 = "const x = 2;"
)

// captureStderr 运行 fn 并捕获写入 stderr 的文本（对应 TS 对 console.error 的 spy）。
func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	original := os.Stderr
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stderr = writer
	fn()
	writer.Close()
	os.Stderr = original
	data, _ := io.ReadAll(reader)
	reader.Close()
	return strings.TrimSpace(string(data))
}

func TestDocumentHistoryTracker(t *testing.T) {
	var tracker *DocumentHistoryTracker
	var mockAst1, mockAst2 *util.Tree

	reset := func() {
		documentHistoryTrackerInstance = nil
		tracker = GetDocumentHistoryTrackerInstance()
		mockAst1 = &util.Tree{}
		mockAst2 = &util.Tree{}
	}
	reset()
	t.Cleanup(func() {
		tracker.ClearMap()
		documentHistoryTrackerInstance = nil
	})

	t.Run("getInstance should return a singleton instance", func(t *testing.T) {
		reset()
		instance1 := GetDocumentHistoryTrackerInstance()
		instance2 := GetDocumentHistoryTrackerInstance()
		if instance1 != instance2 {
			t.Fatal("expected singleton instance")
		}
	})

	t.Run("addDocument should add a document to the tracker", func(t *testing.T) {
		reset()
		tracker.AddDocument(dhtTestDocPath, dhtTestContent1, mockAst1)

		if ast := tracker.GetMostRecentAst(dhtTestDocPath); ast != mockAst1 {
			t.Fatal("expected mockAst1")
		}
		content := tracker.GetMostRecentDocumentHistory(dhtTestDocPath)
		if content == nil || *content != dhtTestContent1 {
			t.Fatalf("content = %v", content)
		}
	})

	t.Run("push should push a new AST to an existing document's history stack", func(t *testing.T) {
		reset()
		tracker.AddDocument(dhtTestDocPath, dhtTestContent1, mockAst1)
		tracker.Push(dhtTestDocPath, dhtTestContent2, mockAst2)

		if ast := tracker.GetMostRecentAst(dhtTestDocPath); ast != mockAst2 {
			t.Fatal("expected mockAst2")
		}
		content := tracker.GetMostRecentDocumentHistory(dhtTestDocPath)
		if content == nil || *content != dhtTestContent2 {
			t.Fatalf("content = %v", content)
		}
	})

	t.Run("push should add a document if it doesn't exist when pushing", func(t *testing.T) {
		reset()
		tracker.Push(dhtTestDocPath, dhtTestContent1, mockAst1)

		if ast := tracker.GetMostRecentAst(dhtTestDocPath); ast != mockAst1 {
			t.Fatal("expected mockAst1")
		}
	})

	t.Run("getMostRecentAst should return the most recent AST of a document", func(t *testing.T) {
		reset()
		tracker.AddDocument(dhtTestDocPath, dhtTestContent1, mockAst1)
		tracker.Push(dhtTestDocPath, dhtTestContent2, mockAst2)

		if ast := tracker.GetMostRecentAst(dhtTestDocPath); ast != mockAst2 {
			t.Fatal("expected mockAst2")
		}
	})

	t.Run("getMostRecentAst should return null if the document doesn't exist", func(t *testing.T) {
		reset()
		var ast *util.Tree
		output := captureStderr(t, func() {
			ast = tracker.GetMostRecentAst("nonexistent-path")
		})
		if ast != nil {
			t.Fatal("expected nil")
		}
		if output != "Document nonexistent-path not found in AST tracker" {
			t.Fatalf("stderr = %q", output)
		}
	})

	t.Run("getMostRecentAst should return null if the document has no ASTs", func(t *testing.T) {
		reset()
		tracker.AddDocument(dhtTestDocPath, dhtTestContent1, mockAst1)
		tracker.documentAstMap[dhtTestDocPath] = []*util.Tree{}

		var ast *util.Tree
		output := captureStderr(t, func() {
			ast = tracker.GetMostRecentAst(dhtTestDocPath)
		})
		if ast != nil {
			t.Fatal("expected nil")
		}
		if output != "Document "+dhtTestDocPath+" has no ASTs" {
			t.Fatalf("stderr = %q", output)
		}
	})

	t.Run("getMostRecentDocumentHistory should return the most recent document history", func(t *testing.T) {
		reset()
		tracker.AddDocument(dhtTestDocPath, dhtTestContent1, mockAst1)
		tracker.Push(dhtTestDocPath, dhtTestContent2, mockAst2)

		content := tracker.GetMostRecentDocumentHistory(dhtTestDocPath)
		if content == nil || *content != dhtTestContent2 {
			t.Fatalf("content = %v", content)
		}
	})

	t.Run("getMostRecentDocumentHistory should return null if the document doesn't exist", func(t *testing.T) {
		reset()
		var content *string
		output := captureStderr(t, func() {
			content = tracker.GetMostRecentDocumentHistory("nonexistent-path")
		})
		if content != nil {
			t.Fatal("expected nil")
		}
		if output != "Document nonexistent-path not found in AST tracker" {
			t.Fatalf("stderr = %q", output)
		}
	})

	t.Run("getMostRecentDocumentHistory should return null if the document has no history", func(t *testing.T) {
		reset()
		tracker.AddDocument(dhtTestDocPath, dhtTestContent1, mockAst1)
		tracker.documentContentHistoryMap[dhtTestDocPath] = []string{}

		var content *string
		output := captureStderr(t, func() {
			content = tracker.GetMostRecentDocumentHistory(dhtTestDocPath)
		})
		if content != nil {
			t.Fatal("expected nil")
		}
		if output != "Document "+dhtTestDocPath+" has no history" {
			t.Fatalf("stderr = %q", output)
		}
	})

	t.Run("deleteDocument should delete a document from the tracker", func(t *testing.T) {
		reset()
		tracker.AddDocument(dhtTestDocPath, dhtTestContent1, mockAst1)
		tracker.DeleteDocument(dhtTestDocPath)

		var ast *util.Tree
		var content *string
		astOutput := captureStderr(t, func() { ast = tracker.GetMostRecentAst(dhtTestDocPath) })
		contentOutput := captureStderr(t, func() { content = tracker.GetMostRecentDocumentHistory(dhtTestDocPath) })
		if ast != nil || content != nil {
			t.Fatalf("ast = %v, content = %v", ast, content)
		}
		want := "Document " + dhtTestDocPath + " not found in AST tracker"
		if astOutput != want || contentOutput != want {
			t.Fatalf("stderr = %q / %q", astOutput, contentOutput)
		}
	})

	t.Run("clearMap should clear all documents from the tracker", func(t *testing.T) {
		reset()
		anotherDocPath := "/test/another-document.ts"
		tracker.AddDocument(dhtTestDocPath, dhtTestContent1, mockAst1)
		tracker.AddDocument(anotherDocPath, dhtTestContent1, mockAst1)

		tracker.ClearMap()

		var ast1, ast2 *util.Tree
		var content1, content2 *string
		output := captureStderr(t, func() {
			ast1 = tracker.GetMostRecentAst(dhtTestDocPath)
			ast2 = tracker.GetMostRecentAst(anotherDocPath)
			content1 = tracker.GetMostRecentDocumentHistory(dhtTestDocPath)
			content2 = tracker.GetMostRecentDocumentHistory(anotherDocPath)
		})
		if ast1 != nil || ast2 != nil || content1 != nil || content2 != nil {
			t.Fatal("expected all nil after clearMap")
		}
		// TS 侧该用例只清空并断言看不见文档（console.error spy 已 mock 掉输出）。
		_ = output
	})
}
