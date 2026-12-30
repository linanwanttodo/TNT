// 文件用途：最小 PDF 文本抽取器测试：多页文本、无文本层页面、ToUnicode CMap、对象流、
// 加密拒绝、页范围解析。
//
// 来源：extensions/cli/src/tools/pdfText.test.ts
package tools_test

import (
	"bytes"
	"compress/zlib"
	"errors"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func t247PDFFromObjects(objects []string, trailer string) []byte {
	var body strings.Builder
	body.WriteString("%PDF-1.4\n")
	for index, object := range objects {
		body.WriteString(itoa247(index+1) + " 0 obj\n" + object + "\nendobj\n")
	}
	body.WriteString("trailer\n<< /Size " + itoa247(len(objects)+1) + " /Root 1 0 R " + trailer + ">>\n%%EOF\n")
	return []byte(body.String())
}

func itoa247(n int) string {
	if n == 0 {
		return "0"
	}
	digits := []byte{}
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}

func t247Deflate(t *testing.T, content string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zlib.NewWriter(&buffer)
	if _, err := writer.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func t247StreamObject(t *testing.T, content string, extra string) string {
	t.Helper()
	compressed := t247Deflate(t, content)
	return "<< /Length " + itoa247(len(compressed)) + " /Filter /FlateDecode " + extra + " >>\nstream\n" + string(compressed) + "\nendstream"
}

func t247TextPDF(t *testing.T, pageContents []string) []byte {
	t.Helper()
	kids := []string{}
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
	}
	for _, content := range pageContents {
		pageNum := len(objects) + 1
		kids = append(kids, itoa247(pageNum)+" 0 R")
		objects = append(objects,
			"<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 3 0 R >> >> /Contents "+itoa247(pageNum+1)+" 0 R >>",
		)
		objects = append(objects, t247StreamObject(t, content, ""))
	}
	objects[1] = "<< /Type /Pages /Kids [" + strings.Join(kids, " ") + "] /Count " + itoa247(len(kids)) + " >>"
	return t247PDFFromObjects(objects, "")
}

func TestT247ExtractPdfText(t *testing.T) {
	t.Run("reads text per page across a multi-page file", func(t *testing.T) {
		buffer := t247TextPDF(t, []string{
			"BT /F1 12 Tf 72 720 Td (Hello PDF) Tj ET",
			"BT /F1 12 Tf 72 720 Td [(Second) -250 (page)] TJ ET",
		})
		result, err := tools.ExtractPdfText(buffer)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.PageCount != 2 {
			t.Fatalf("pageCount = %d, want 2", result.PageCount)
		}
		if !strings.Contains(result.Pages[0], "Hello PDF") {
			t.Fatalf("page 0 = %q", result.Pages[0])
		}
		if !strings.Contains(result.Pages[1], "Second page") {
			t.Fatalf("page 1 = %q", result.Pages[1])
		}
	})

	t.Run("returns empty text for a page with no text layer", func(t *testing.T) {
		buffer := t247TextPDF(t, []string{
			"BT /F1 12 Tf (Readable) Tj ET",
			"q 100 0 0 100 72 600 cm /Im0 Do Q",
		})
		result, err := tools.ExtractPdfText(buffer)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.Pages[0] != "Readable" {
			t.Fatalf("page 0 = %q, want %q", result.Pages[0], "Readable")
		}
		if result.Pages[1] != "" {
			t.Fatalf("page 1 = %q, want empty", result.Pages[1])
		}
	})

	t.Run("decodes ToUnicode CMaps for CID fonts", func(t *testing.T) {
		cmap := `/CIDInit /ProcSet findresource begin
12 dict begin
begincmap
/CMapName /Test def
1 begincodespacerange
<0000> <FFFF>
endcodespacerange
2 beginbfchar
<0048> <0048>
<0069> <0069>
endbfchar
1 beginbfrange
<0020> <0022> <0020>
endbfrange
endcmap
end
end`
		content := t247Deflate(t, "BT /F1 12 Tf <0020004800690021> Tj ET")
		objects := []string{
			"<< /Type /Catalog /Pages 2 0 R >>",
			"<< /Type /Pages /Kids [6 0 R] /Count 1 >>",
			"<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 5 0 R >> >> /Contents 4 0 R >>",
			"<< /Length " + itoa247(len(content)) + " /Filter /FlateDecode >>\nstream\n" + string(content) + "\nendstream",
			"<< /Type /Font /Subtype /Type0 /BaseFont /Test /Encoding /Identity-H /ToUnicode 6 0 R >>",
			t247StreamObject(t, cmap, ""),
		}
		result, err := tools.ExtractPdfText(t247PDFFromObjects(objects, ""))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.Pages[0] != "Hi!" {
			t.Fatalf("page 0 = %q, want %q", result.Pages[0], "Hi!")
		}
	})

	t.Run("reads objects held inside an object stream", func(t *testing.T) {
		inner := "<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 5 0 R >> >> /Contents 4 0 R >>"
		header := "6 0 "
		contentOffset := len(header)
		objStm := t247Deflate(t, header+inner)
		content := t247Deflate(t, "BT /F1 12 Tf (Compressed object page) Tj ET")
		objects := []string{
			"<< /Type /Catalog /Pages 2 0 R >>",
			"<< /Type /Pages /Kids [6 0 R] /Count 1 >>",
			"<< /Type /ObjStm /N 1 /First " + itoa247(contentOffset) + " /Filter /FlateDecode /Length " + itoa247(len(objStm)) + " >>\nstream\n" + string(objStm) + "\nendstream",
			"<< /Length " + itoa247(len(content)) + " /Filter /FlateDecode >>\nstream\n" + string(content) + "\nendstream",
			"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		}
		result, err := tools.ExtractPdfText(t247PDFFromObjects(objects, ""))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.Pages[0] != "Compressed object page" {
			t.Fatalf("page 0 = %q", result.Pages[0])
		}
	})

	t.Run("refuses encrypted PDFs with a recovery step", func(t *testing.T) {
		buffer := t247PDFFromObjects([]string{
			"<< /Type /Catalog /Pages 2 0 R >>",
			"<< /Type /Pages /Kids [] /Count 0 >>",
		}, "/Encrypt 9 0 R ")
		_, err := tools.ExtractPdfText(buffer)
		var pdfErr *tools.PdfError
		if !errors.As(err, &pdfErr) {
			t.Fatalf("expected PdfError, got %v", err)
		}
		if !strings.Contains(pdfErr.Hint, "decrypt") {
			t.Fatalf("hint = %q, want it to mention decrypt", pdfErr.Hint)
		}
	})

	t.Run("rejects a file without a PDF header", func(t *testing.T) {
		_, err := tools.ExtractPdfText([]byte("not a pdf"))
		if err == nil || !strings.Contains(err.Error(), "not a PDF") {
			t.Fatalf("err = %v, want it to mention not a PDF", err)
		}
	})
}

func TestT247ParsePageSelection(t *testing.T) {
	equalInts := func(got, want []int) bool {
		if len(got) != len(want) {
			return false
		}
		for i := range got {
			if got[i] != want[i] {
				return false
			}
		}
		return true
	}

	t.Run("defaults to every page", func(t *testing.T) {
		got, err := tools.ParsePageSelection(nil, 3)
		if err != nil {
			t.Fatal(err)
		}
		if !equalInts(got, []int{1, 2, 3}) {
			t.Fatalf("got %v", got)
		}
	})

	t.Run("parses numbers, ranges and comma lists", func(t *testing.T) {
		cases := []struct {
			spec any
			want []int
		}{
			{float64(2), []int{2}},
			{"2-4", []int{2, 3, 4}},
			{"1,3-4", []int{1, 3, 4}},
			{"3,1,3", []int{1, 3}},
		}
		for _, tc := range cases {
			got, err := tools.ParsePageSelection(tc.spec, 5)
			if err != nil {
				t.Fatalf("%v: %v", tc.spec, err)
			}
			if !equalInts(got, tc.want) {
				t.Fatalf("%v: got %v, want %v", tc.spec, got, tc.want)
			}
		}
	})

	t.Run("refuses values outside the document", func(t *testing.T) {
		if _, err := tools.ParsePageSelection("0", 3); err == nil || !strings.Contains(err.Error(), "outside") {
			t.Fatalf("0: err = %v", err)
		}
		if _, err := tools.ParsePageSelection("2-9", 3); err == nil || !strings.Contains(err.Error(), "outside") {
			t.Fatalf("2-9: err = %v", err)
		}
		if _, err := tools.ParsePageSelection("abc", 3); err == nil || !strings.Contains(err.Error(), "invalid") {
			t.Fatalf("abc: err = %v", err)
		}
	})
}
