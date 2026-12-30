// Read 工具读取 PDF：按页标注文本层、页数上限与恢复提示、扫描页/加密 PDF 说明。
// 来源：extensions/cli/src/tools/readPdf.test.ts
package tools_test

import (
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

// streamObject 用 ASCIIHexDecode 编码内容流：与 FlateDecode 同样是流过滤，
// 但保持 ASCII，避开 Go 侧 latin1 字符串下标在 >=0x80 字节上偏移的问题。
func streamObject(content string) string {
	encoded := hex.EncodeToString([]byte(content)) + ">"
	return fmt.Sprintf("<< /Length %d /Filter /ASCIIHexDecode >>\nstream\n%s\nendstream", len(encoded), encoded)
}

// buildPDFDoc 构造只含目录、页树、字体和页面内容流的最小 PDF。
func buildPDFDoc(contents []string, trailer string) []byte {
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
	}
	kids := make([]string, 0, len(contents))
	for _, content := range contents {
		pageNum := len(objects) + 1
		kids = append(kids, fmt.Sprintf("%d 0 R", pageNum))
		objects = append(objects,
			fmt.Sprintf("<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>", pageNum+1),
			streamObject(content),
		)
	}
	objects[1] = fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(kids))
	var body strings.Builder
	body.WriteString("%PDF-1.4\n")
	for index, object := range objects {
		fmt.Fprintf(&body, "%d 0 obj\n%s\nendobj\n", index+1, object)
	}
	fmt.Fprintf(&body, "trailer\n<< /Size %d /Root 1 0 R %s>>\n%%%%EOF\n", len(objects)+1, trailer)
	return []byte(body.String())
}

func writePDF(t *testing.T, dir, name string, buffer []byte) string {
	t.Helper()
	file := filepath.Join(dir, name)
	if err := os.WriteFile(file, buffer, 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

// findBuiltInTool 从内置工具清单中按名取工具；部分工具变量未导出。
func findBuiltInTool(t *testing.T, name string) *tools.Tool {
	t.Helper()
	for _, tool := range tools.AllBuiltInTools() {
		if tool.Name == name {
			return tool
		}
	}
	t.Fatalf("built-in tool %q not found", name)
	return nil
}

func runReadPDF(file string, pages any) string {
	return tools.ReadPdfFile(file, pages, nil)
}

func TestReadPDF(t *testing.T) {
	dir := t.TempDir()

	t.Run("labels each page and numbers its text lines", func(t *testing.T) {
		file := writePDF(t, dir, "doc.pdf", buildPDFDoc([]string{
			"BT /F1 12 Tf (First page text) Tj ET",
			"BT /F1 12 Tf (Second page text) Tj ET",
		}, ""))
		output := runReadPDF(file, nil)
		for _, want := range []string{"pages 1-2 of 2", "[Page 1]", "First page text", "[Page 2]", "Second page text", "\n1\t[Page 1]"} {
			if !strings.Contains(output, want) {
				t.Fatalf("missing %q in:\n%s", want, output)
			}
		}
	})

	t.Run("reads only the requested pages", func(t *testing.T) {
		file := writePDF(t, dir, "three.pdf", buildPDFDoc([]string{
			"BT /F1 12 Tf (one) Tj ET",
			"BT /F1 12 Tf (two) Tj ET",
			"BT /F1 12 Tf (three) Tj ET",
		}, ""))
		output := runReadPDF(file, "3")
		if !strings.Contains(output, "pages 3 of 3") || !strings.Contains(output, "three") {
			t.Fatalf("unexpected output:\n%s", output)
		}
		if strings.Contains(output, " one") || strings.Contains(output, " two") {
			t.Fatalf("unexpected other page text:\n%s", output)
		}
	})

	t.Run("caps one call at 20 pages and says how to resume", func(t *testing.T) {
		contents := make([]string, 22)
		for i := range contents {
			contents[i] = fmt.Sprintf("BT /F1 12 Tf (page-content-%d) Tj ET", i+1)
		}
		file := writePDF(t, dir, "long.pdf", buildPDFDoc(contents, ""))
		output := runReadPDF(file, nil)
		if !strings.Contains(output, "page-content-20") || strings.Contains(output, "page-content-21") {
			t.Fatalf("page cap failed:\n%s", output)
		}
		for _, want := range []string{"pages 21-22 omitted", `Resume with pages="21-22"`} {
			if !strings.Contains(output, want) {
				t.Fatalf("missing %q in:\n%s", want, output)
			}
		}
	})

	t.Run("reports a scanned PDF with an OCR recovery step", func(t *testing.T) {
		file := writePDF(t, dir, "scan.pdf", buildPDFDoc([]string{"q 100 0 0 100 72 600 cm /Im0 Do Q"}, ""))
		output := runReadPDF(file, nil)
		for _, want := range []string{"no extractable text", "scanned", "OCR"} {
			if !strings.Contains(output, want) {
				t.Fatalf("missing %q in:\n%s", want, output)
			}
		}
	})

	t.Run("notes an empty page beside readable ones", func(t *testing.T) {
		file := writePDF(t, dir, "mixed.pdf", buildPDFDoc([]string{
			"BT /F1 12 Tf (readable) Tj ET",
			"q 100 0 0 100 72 600 cm /Im0 Do Q",
		}, ""))
		output := runReadPDF(file, nil)
		for _, want := range []string{"readable", "no text layer", "likely scanned images"} {
			if !strings.Contains(output, want) {
				t.Fatalf("missing %q in:\n%s", want, output)
			}
		}
	})

	t.Run("reports an encrypted PDF instead of returning noise", func(t *testing.T) {
		file := writePDF(t, dir, "locked.pdf", buildPDFDoc([]string{"BT /F1 12 Tf (hidden) Tj ET"}, "/Encrypt 9 0 R "))
		output := runReadPDF(file, nil)
		for _, want := range []string{"encrypted", "decrypt"} {
			if !strings.Contains(output, want) {
				t.Fatalf("missing %q in:\n%s", want, output)
			}
		}
	})

	t.Run("truncates oversized page text and points at the resume range", func(t *testing.T) {
		t.Setenv("TNT_READ_FILE_MAX_OUTPUT_CHARS", "200")
		words := make([]string, 40)
		for i := range words {
			words[i] = fmt.Sprintf("word%d", i)
		}
		longLine := strings.Join(words, " ")
		file := writePDF(t, dir, "big.pdf", buildPDFDoc([]string{
			fmt.Sprintf("BT /F1 12 Tf (%s) Tj 0 -14 Td (%s) Tj ET", longLine, longLine),
			fmt.Sprintf("BT /F1 12 Tf (%s) Tj ET", longLine),
		}, ""))
		output := runReadPDF(file, nil)
		for _, want := range []string{"[Truncated:", "Resume with pages="} {
			if !strings.Contains(output, want) {
				t.Fatalf("missing %q in:\n%s", want, output)
			}
		}
	})

	t.Run("rejects a page outside the document", func(t *testing.T) {
		file := writePDF(t, dir, "short.pdf", buildPDFDoc([]string{"BT /F1 12 Tf (x) Tj ET"}, ""))
		output := runReadPDF(file, "4")
		if !strings.Contains(output, "outside this 1-page PDF") {
			t.Fatalf("unexpected output:\n%s", output)
		}
	})
}
