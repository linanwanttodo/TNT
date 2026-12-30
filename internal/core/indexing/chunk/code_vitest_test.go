// codeChunker 测试。
// 来源：core/indexing/chunk/code.vitest.ts
//
// TS 的第一组 describe.skip 保持 skip；第二组依赖 tree-sitter 语法解析，
// 当前 Go 侧 tree-sitter 解析后端未接入，遇到后端不可用错误时带原因 skip。
package chunk

import (
	"context"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm"
)

func collectCodeContents(ctx context.Context, filepath, contents string, maxChunkSize int) ([]string, error) {
	chunks, err := CodeChunker(ctx, filepath, contents, maxChunkSize)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(chunks))
	for _, c := range chunks {
		out = append(out, c.Content)
	}
	return out, nil
}

func skipIfNoParser(t *testing.T, err error) {
	t.Helper()
	if err != nil && strings.Contains(err.Error(), "tree-sitter") {
		t.Skip("skip: tree-sitter grammar backend 尚未接入: " + err.Error())
	}
	if err != nil {
		t.Fatalf("CodeChunker: %v", err)
	}
}

func TestCodeChunkerSkippedGroup(t *testing.T) {
	t.Run("should return empty array if file empty", func(t *testing.T) {
		t.Skip("skip: TS describe.skip，依赖 tree-sitter 解析")
	})
	t.Run("should include entire file if smaller than max chunk size", func(t *testing.T) {
		t.Skip("skip: TS describe.skip，依赖 tree-sitter 解析")
	})
	t.Run("should capture small class and function from large python file", func(t *testing.T) {
		t.Skip("skip: TS describe.skip，依赖 tree-sitter 解析")
	})
	t.Run("should split large python class into methods and class with truncated methods", func(t *testing.T) {
		t.Skip("skip: TS describe.skip，依赖 tree-sitter 解析")
	})
}

func TestCodeChunkerClassMethodsNeverExceedMaxChunkSize(t *testing.T) {
	ctx := context.Background()
	bodyParts := make([]string, 0, 200)
	for i := 0; i < 200; i++ {
		bodyParts = append(bodyParts, "console.log("+itoa(i)+");")
	}
	body := strings.Join(bodyParts, "\n")
	contents := "\nclass C {\n  a() {\n    " + body + "\n  }\n  b() {\n    " + body + "\n  }\n}\n"
	max := 50
	chunks, err := collectCodeContents(ctx, "filename1.ts", contents, max)
	skipIfNoParser(t, err)
	for _, content := range chunks {
		if count := llm.CountTokens(content, ""); count > max {
			t.Errorf("chunk has %d tokens > %d", count, max)
		}
	}
}

func TestCodeChunkerTopLevelFunctionsNeverExceedMaxChunkSize(t *testing.T) {
	ctx := context.Background()
	bodyParts := make([]string, 0, 150)
	for i := 0; i < 150; i++ {
		bodyParts = append(bodyParts, "const x"+itoa(i)+" = "+itoa(i)+";")
	}
	body := strings.Join(bodyParts, "\n")
	contents := "\nfunction f() {\n  " + body + "\n}\n\nfunction g() {\n  " + body + "\n}\n"
	max := 60
	chunks, err := collectCodeContents(ctx, "filename2.ts", contents, max)
	skipIfNoParser(t, err)
	for _, content := range chunks {
		if count := llm.CountTokens(content, ""); count > max {
			t.Errorf("chunk has %d tokens > %d", count, max)
		}
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := []byte{}
	negative := n < 0
	if negative {
		n = -n
	}
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	if negative {
		return "-" + string(digits)
	}
	return string(digits)
}

var _ = core.ChunkWithoutID{}
