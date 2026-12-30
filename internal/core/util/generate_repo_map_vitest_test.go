// 仓库地图生成的 parity 测试（原 TS 测试被 describe.skip，这里用注入依赖跑通）。
// 来源：core/util/generateRepoMap.vitest.ts
package util

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

type repoMapTestLLM struct {
	contextLength int
}

func (l *repoMapTestLLM) CountTokens(text string) int { return 10 }
func (l *repoMapTestLLM) ContextLength() int          { return l.contextLength }
func (l *repoMapTestLLM) Model() string               { return "test-model" }

func setupRepoMapTest(t *testing.T) (string, string, *repoMapTestLLM) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", filepath.Join(dir, "global"))
	repoMapPath := filepath.Join(dir, "repo_map.txt")

	oldWalk := walkDirsForRepoMap
	oldSnippets := getPathsAndSignaturesForRepoMap
	oldPrune := pruneLinesFromTopForRepoMap
	oldPath := repoMapFilePath
	t.Cleanup(func() {
		walkDirsForRepoMap = oldWalk
		getPathsAndSignaturesForRepoMap = oldSnippets
		pruneLinesFromTopForRepoMap = oldPrune
		repoMapFilePath = oldPath
	})
	repoMapFilePath = func() string { return repoMapPath }
	pruneLinesFromTopForRepoMap = func(prompt string, maxTokens int, modelName string) string { return prompt }
	return dir, repoMapPath, &repoMapTestLLM{contextLength: 2048}
}

func fileURI(path string) string {
	return "file://" + filepath.ToSlash(path)
}

func TestGenerateRepoMapWithSignatures(t *testing.T) {
	dir, repoMapPath, llm := setupRepoMapTest(t)
	file1 := filepath.Join(dir, "file1.js")
	file2 := filepath.Join(dir, "subdir", "file2.py")
	if err := os.WriteFile(file1, []byte("function foo() {}\nfunction bar() {}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(file2), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file2, []byte("def foo(): pass\ndef bar(): pass"), 0o644); err != nil {
		t.Fatal(err)
	}

	dirURI := fileURI(dir)
	walkDirsForRepoMap = func(ctx context.Context, ide core.IDE, dirs []string) ([]string, error) {
		return []string{fileURI(file1), fileURI(file2)}, nil
	}
	getPathsAndSignaturesForRepoMap = func(
		ctx context.Context, uris []string,
		uriOffset, uriBatchSize, snippetOffset, snippetBatchSize int,
	) (SnippetsBatch, error) {
		return SnippetsBatch{GroupedByURI: map[string][]string{
			fileURI(file1): {"function foo() {}", "function bar() {}"},
			fileURI(file2): {"def foo():", "def bar():"},
		}}, nil
	}

	ide := NewFileSystemIde(dirURI, "")
	content, err := GenerateRepoMap(context.Background(), llm, ide, RepoMapOptions{
		IncludeSignatures:      true,
		OutputRelativeURIPaths: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	expected := repoMapPreamble +
		"file1.js:\n\tfunction foo() {}\n\t...\n\tfunction bar() {}\n\n" +
		"subdir/file2.py:\n\tdef foo():\n\t...\n\tdef bar():\n\n"
	if content != expected {
		t.Fatalf("content = %q, want %q", content, expected)
	}
	written, err := os.ReadFile(repoMapPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(written) != expected {
		t.Fatalf("written = %q, want %q", string(written), expected)
	}
}

func TestGenerateRepoMapWithoutSignatures(t *testing.T) {
	dir, _, llm := setupRepoMapTest(t)
	file1 := filepath.Join(dir, "file1.js")
	file2 := filepath.Join(dir, "subdir", "file2.py")
	dirURI := fileURI(dir)

	walkDirsForRepoMap = func(ctx context.Context, ide core.IDE, dirs []string) ([]string, error) {
		return []string{fileURI(file1), fileURI(file2)}, nil
	}
	// includeSignatures=false 时不应调用签名批次接口。
	getPathsAndSignaturesForRepoMap = func(
		ctx context.Context, uris []string,
		uriOffset, uriBatchSize, snippetOffset, snippetBatchSize int,
	) (SnippetsBatch, error) {
		t.Fatal("getPathsAndSignatures should not be called")
		return SnippetsBatch{}, nil
	}

	ide := NewFileSystemIde(dirURI, "")
	content, err := GenerateRepoMap(context.Background(), llm, ide, RepoMapOptions{
		IncludeSignatures:      false,
		OutputRelativeURIPaths: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	expected := repoMapPreamble + "file1.js\nsubdir/file2.py"
	if content != expected {
		t.Fatalf("content = %q, want %q", content, expected)
	}
}

func TestGenerateRepoMapHandlesFileReadErrors(t *testing.T) {
	dir, _, llm := setupRepoMapTest(t)
	file1 := filepath.Join(dir, "file1.js") // 不创建，读取应失败
	file2 := filepath.Join(dir, "subdir", "file2.py")
	if err := os.MkdirAll(filepath.Dir(file2), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file2, []byte("def foo(): pass"), 0o644); err != nil {
		t.Fatal(err)
	}
	dirURI := fileURI(dir)

	walkDirsForRepoMap = func(ctx context.Context, ide core.IDE, dirs []string) ([]string, error) {
		return []string{fileURI(file1), fileURI(file2)}, nil
	}
	getPathsAndSignaturesForRepoMap = func(
		ctx context.Context, uris []string,
		uriOffset, uriBatchSize, snippetOffset, snippetBatchSize int,
	) (SnippetsBatch, error) {
		return SnippetsBatch{GroupedByURI: map[string][]string{
			fileURI(file1): {"function foo() {}"},
			fileURI(file2): {"def foo():"},
		}}, nil
	}

	ide := NewFileSystemIde(dirURI, "")
	content, err := GenerateRepoMap(context.Background(), llm, ide, RepoMapOptions{
		IncludeSignatures:      true,
		OutputRelativeURIPaths: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(content, "subdir/file2.py:\n\tdef foo():\n\n") {
		t.Fatalf("content missing file2 snippet: %q", content)
	}
	if !strings.HasSuffix(content, "file1.js") {
		t.Fatalf("content should end with file1.js (added as path without snippets): %q", content)
	}
}
