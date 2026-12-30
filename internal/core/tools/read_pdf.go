// PDF 读取：识别 PDF 文件并把文本层按页标注返回，扫描页明确说明没有文本层。
// 来源：core/tools/readPdf.ts
package tools

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const maxPdfBytes = 64 * 1024 * 1024

// MAX_PDF_PAGES_PER_CALL 是一次 Read 调用最多读取的 PDF 页数。
const MAX_PDF_PAGES_PER_CALL = 20

// IsPdfFile 判断路径是否为 PDF：扩展名为 .pdf，或文件头为 %PDF-。
func IsPdfFile(filePath string) bool {
	stat, err := os.Stat(filePath)
	if err != nil || !stat.Mode().IsRegular() {
		return false
	}
	if strings.ToLower(filepath.Ext(filePath)) == ".pdf" {
		return true
	}
	file, err := os.Open(filePath)
	if err != nil {
		return false
	}
	defer file.Close()
	header := make([]byte, 5)
	n, err := file.ReadAt(header, 0)
	if err != nil && n < 5 {
		return false
	}
	return n == 5 && string(header) == "%PDF-"
}

func pageRangeLabel(pages []int) string {
	if len(pages) == 0 {
		return ""
	}
	parts := []string{}
	start := pages[0]
	previous := pages[0]
	for i := 1; i <= len(pages); i++ {
		page := 0
		if i < len(pages) {
			page = pages[i]
		}
		if i < len(pages) && page == previous+1 {
			previous = page
			continue
		}
		if start == previous {
			parts = append(parts, fmt.Sprintf("%d", start))
		} else {
			parts = append(parts, fmt.Sprintf("%d-%d", start, previous))
		}
		start = page
		previous = page
	}
	return strings.Join(parts, ",")
}

var pdfPageMarkerRe = regexp.MustCompile(`^\[Page (\d+)\]$`)

// ReadPdfFile 读取 PDF 文本层并按页标注；无文本层的页给出提示而不是空页。
func ReadPdfFile(filePath string, pagesArg any, ctx *ToolRunContext) string {
	stat, err := os.Stat(filePath)
	if err != nil {
		return FormatToolError(FormatToolErrorOptions{
			What:     fmt.Sprintf("file does not exist: %s", filePath),
			Why:      "there is nothing at that path to read",
			NextStep: "check the path, or find the file with Glob and read the path it returns",
		})
	}
	size := stat.Size()
	if size > maxPdfBytes {
		return FormatToolError(FormatToolErrorOptions{
			What:     fmt.Sprintf("PDF is too large to read: %s (%.1f MB)", filePath, float64(size)/(1024*1024)),
			Why:      fmt.Sprintf("the Reader keeps whole PDFs under %d MB in memory while extracting pages", maxPdfBytes/(1024*1024)),
			NextStep: "split it with a PDF tool (for example `qpdf --split-pages`) and read the smaller files",
		})
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		return FormatToolError(FormatToolErrorOptions{
			What:     fmt.Sprintf("file does not exist: %s", filePath),
			Why:      "there is nothing at that path to read",
			NextStep: "check the path, or find the file with Glob and read the path it returns",
		})
	}
	doc, err := ExtractPdfText(data)
	if err != nil {
		var pdfErr *PdfError
		if errors.As(err, &pdfErr) {
			why := pdfErr.Hint
			if why == "" {
				why = "the PDF could not be parsed as a text document"
			}
			nextStep := pdfErr.Hint
			if nextStep == "" {
				nextStep = "open the file in a viewer to confirm it is valid, or convert it to text first"
			}
			return FormatToolError(FormatToolErrorOptions{
				What:     fmt.Sprintf("cannot read %s: %s", filePath, pdfErr.Message),
				Why:      why,
				NextStep: nextStep,
			})
		}
		return FormatToolError(FormatToolErrorOptions{
			What:     fmt.Sprintf("cannot read %s: %s", filePath, err.Error()),
			Why:      "the PDF could not be parsed as a text document",
			NextStep: "open the file in a viewer to confirm it is valid, or convert it to text first",
		})
	}
	if doc.PageCount == 0 {
		return FormatToolError(FormatToolErrorOptions{
			What:     fmt.Sprintf("%s has no pages", filePath),
			Why:      "the PDF page tree could not be read, so there is no page text to return",
			NextStep: "check the file opens in a PDF viewer, or convert it to text first",
		})
	}
	selected, err := ParsePageSelection(pagesArg, doc.PageCount)
	if err != nil {
		var pdfErr *PdfError
		if errors.As(err, &pdfErr) {
			why := pdfErr.Hint
			if why == "" {
				why = "the PDF could not be parsed as a text document"
			}
			nextStep := pdfErr.Hint
			if nextStep == "" {
				nextStep = "open the file in a viewer to confirm it is valid, or convert it to text first"
			}
			return FormatToolError(FormatToolErrorOptions{
				What:     fmt.Sprintf("cannot read %s: %s", filePath, pdfErr.Message),
				Why:      why,
				NextStep: nextStep,
			})
		}
		return FormatToolError(FormatToolErrorOptions{
			What:     fmt.Sprintf("cannot read %s: %s", filePath, err.Error()),
			Why:      "the PDF could not be parsed as a text document",
			NextStep: "open the file in a viewer to confirm it is valid, or convert it to text first",
		})
	}

	capped := selected
	var omittedPages []int
	if len(selected) > MAX_PDF_PAGES_PER_CALL {
		capped = selected[:MAX_PDF_PAGES_PER_CALL]
		omittedPages = selected[MAX_PDF_PAGES_PER_CALL:]
	}
	emptyPages := []int{}
	lines := []string{}
	for _, page := range capped {
		lines = append(lines, fmt.Sprintf("[Page %d]", page))
		text := ""
		if page-1 >= 0 && page-1 < len(doc.Pages) {
			text = doc.Pages[page-1]
		}
		if strings.TrimSpace(text) == "" {
			emptyPages = append(emptyPages, page)
			lines = append(lines, "(no text layer on this page)")
			continue
		}
		lines = append(lines, strings.Split(text, "\n")...)
	}

	if len(emptyPages) == len(capped) {
		return FormatToolError(FormatToolErrorOptions{
			What:     fmt.Sprintf("%s has no extractable text in page(s) %s", filePath, pageRangeLabel(capped)),
			Why:      "the selected pages have no text layer, which is typical for scanned or image-only PDFs",
			NextStep: "render the pages to images (for example `pdftoppm -png -r 150 input.pdf page`) and Read the images, or OCR them with `tesseract page-1.png stdout`, then read the OCR text",
		})
	}

	parallelCount := 1
	var contextWindow *int
	if ctx != nil {
		if ctx.ParallelToolCallCount > 0 {
			parallelCount = ctx.ParallelToolCallCount
		}
		contextWindow = ctx.ContextWindow
	}
	maxLines := GetReadFileMaxLines() / parallelCount
	maxChars := GetReadFileMaxChars(contextWindow) / parallelCount
	headerFor := func(lastShown int) string {
		return fmt.Sprintf("Content of %s (pages %s of %d, lines 1-%d of %d):",
			filePath, pageRangeLabel(capped), doc.PageCount, lastShown, len(lines))
	}
	resumePage := func(lineIndex int) int {
		if lineIndex >= 0 && lineIndex < len(lines) {
			if m := pdfPageMarkerRe.FindStringSubmatch(lines[lineIndex]); m != nil {
				n, _ := strconv.Atoi(m[1])
				return n
			}
		}
		for i := lineIndex; i >= 0; i-- {
			if i < len(lines) {
				if m := pdfPageMarkerRe.FindStringSubmatch(lines[i]); m != nil {
					n, _ := strconv.Atoi(m[1])
					return n
				}
			}
		}
		return capped[0]
	}
	suffixFor := func(lastShown int) string {
		notes := []string{}
		if lastShown < len(lines) {
			resume := resumePage(lastShown - 1)
			notes = append(notes, fmt.Sprintf(
				`[Truncated: %d line(s) omitted to stay within the %s-character and %s-line limits, showing lines up to %d of %d. Resume with pages="%d-%d".]`,
				len(lines)-lastShown, formatLocaleNumber(int64(maxChars)), formatLocaleNumber(int64(maxLines)),
				lastShown, len(lines), resume, capped[len(capped)-1]))
		}
		if len(omittedPages) > 0 {
			notes = append(notes, fmt.Sprintf(
				`[Truncated: pages %s omitted to stay within %d pages per call. Resume with pages="%s".]`,
				pageRangeLabel(omittedPages), MAX_PDF_PAGES_PER_CALL, pageRangeLabel(omittedPages)))
		}
		if len(emptyPages) > 0 {
			notes = append(notes, fmt.Sprintf(
				`[Note: page(s) %s have no text layer (likely scanned images); render them to images or run OCR to read them.]`,
				pageRangeLabel(emptyPages)))
		}
		if len(notes) == 0 {
			return ""
		}
		return "\n\n" + strings.Join(notes, "\n")
	}

	limitedLines := lines
	if maxLines < len(limitedLines) {
		limitedLines = limitedLines[:maxLines]
	}
	kept := FitNumberedLines(FitNumberedLinesOptions{
		Lines:     limitedLines,
		FirstLine: 1,
		MaxChars:  maxChars,
		HeaderFor: headerFor,
		SuffixFor: suffixFor,
	})
	lastShown := len(kept)
	body := ""
	if len(kept) > 0 {
		body = NumberLines(kept, 1)
	}
	return headerFor(lastShown) + "\n" + body + suffixFor(lastShown)
}
