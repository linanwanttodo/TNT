// 最小 PDF 文本抽取器：对象扫描、对象流展开、页面树遍历、字体解码与文本抽取、页范围解析。
// 来源：core/tools/pdfText.ts
package tools

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// PdfError 是 PDF 解析/读取错误，可选 recovery hint。
type PdfError struct {
	Message string
	Hint    string
}

func (e *PdfError) Error() string { return e.Message }

// PdfErrorf 创建 PdfError。
func PdfErrorf(message string, hint ...string) *PdfError {
	e := &PdfError{Message: message}
	if len(hint) > 0 {
		e.Hint = hint[0]
	}
	return e
}

const maxPdfStreamBytes = 128 * 1024 * 1024

func skipPdfBytes(text string, start int) int {
	pos := start
	for pos < len(text) && PDFWhitespace[text[pos]] {
		pos++
	}
	return pos
}

func pdfStreamEnd(value any, buffer []byte, text string, dataStart int) int {
	dict, hasDict := DictOf(value)
	declared := -1
	hasDeclared := false
	if hasDict {
		switch v := dict["Length"].(type) {
		case float64:
			declared = int(v)
			hasDeclared = true
		case int:
			declared = v
			hasDeclared = true
		case int64:
			declared = int(v)
			hasDeclared = true
		}
	}
	endstream := strings.Index(text[dataStart:], "endstream")
	if endstream != -1 {
		endstream += dataStart
	}
	fallback := len(buffer)
	if endstream != -1 {
		fallback = endstream
	}
	if !hasDeclared || declared < 0 || dataStart+declared > len(buffer) {
		return fallback
	}
	declaredEnd := dataStart + declared
	if endstream == -1 {
		return declaredEnd
	}
	// 声明长度越过 endstream 标记（损坏文件）会吞掉后续对象；标记是更好的边界。
	if endstream < declaredEnd {
		return endstream
	}
	return declaredEnd
}

var pdfObjRe = regexp.MustCompile(`(\d+)\s+(\d+)\s+obj\b`)

func scanObjects(text string, buffer []byte) map[int]PdfObject {
	objects := map[int]PdfObject{}
	matches := pdfObjRe.FindAllStringSubmatchIndex(text, -1)
	for _, loc := range matches {
		numStr := text[loc[2]:loc[3]]
		num, _ := strconv.Atoi(numStr)
		parser := NewValueParser(text, loc[1])
		value := parser.ParseValue()
		pos := skipPdfBytes(text, parser.Pos)
		if !strings.HasPrefix(text[pos:], "stream") {
			objects[num] = PdfObject{Value: value}
			continue
		}
		dataStart := pos + len("stream")
		if dataStart < len(text) && text[dataStart] == '\r' {
			dataStart++
		}
		if dataStart < len(text) && text[dataStart] == '\n' {
			dataStart++
		}
		dataEnd := pdfStreamEnd(value, buffer, text, dataStart)
		if dataStart > len(buffer) {
			dataStart = len(buffer)
		}
		if dataEnd > len(buffer) {
			dataEnd = len(buffer)
		}
		if dataEnd < dataStart {
			dataEnd = dataStart
		}
		objects[num] = PdfObject{Value: value, Stream: buffer[dataStart:dataEnd]}
	}
	return objects
}

var pdfMultiSpace = regexp.MustCompile(`\s+`)

func parseObjStm(content string, first, count int, objects map[int]PdfObject) {
	end := min(first, len(content))
	headerText := content[:end]
	header := pdfMultiSpace.Split(strings.TrimSpace(headerText), -1)
	for i := 0; i < count; i++ {
		numIdx := i * 2
		offIdx := i*2 + 1
		if offIdx >= len(header) {
			break
		}
		num, errNum := strconv.Atoi(header[numIdx])
		offset, errOff := strconv.Atoi(header[offIdx])
		nextOffset := len(content) - first
		if i+1 < count && (i+1)*2+1 < len(header) {
			if v, err := strconv.Atoi(header[(i+1)*2+1]); err == nil {
				nextOffset = v
			}
		}
		if errNum != nil || errOff != nil {
			continue
		}
		if _, exists := objects[num]; exists {
			continue
		}
		start := first + offset
		if start < 0 || start >= len(content) {
			continue
		}
		sliceEnd := min(first+nextOffset, len(content))
		if sliceEnd < start {
			continue
		}
		slice := content[start:sliceEnd]
		parser := NewValueParser(slice, 0)
		objects[num] = PdfObject{Value: parser.ParseValue()}
	}
}

func expandObjectStreams(objects map[int]PdfObject) {
	// 先收集再修改，避免遍历顺序受新增对象影响。
	keys := make([]int, 0, len(objects))
	for num, obj := range objects {
		if len(obj.Stream) > 0 {
			if dict, ok := DictOf(obj.Value); ok && IsName(dict["Type"], "ObjStm") {
				keys = append(keys, num)
			}
		}
	}
	sort.Ints(keys)
	for _, num := range keys {
		objectStream := objects[num]
		dict, ok := DictOf(objectStream.Value)
		if !ok {
			continue
		}
		count := dictInt(dict, "N", 0)
		first := dictInt(dict, "First", 0)
		if count <= 0 || count > 100_000 {
			continue
		}
		decoded := DecodeStream(objectStream)
		if len(decoded) == 0 || len(decoded) > maxPdfStreamBytes {
			continue
		}
		content := latin1String(decoded)
		if first > len(content) {
			continue
		}
		parseObjStm(content, first, count, objects)
	}
}

type pageInfo struct {
	dict      PdfDict
	resources PdfDict
}

func collectPages(objects map[int]PdfObject) []pageInfo {
	pages := make([]pageInfo, 0)
	var catalogDict PdfDict
	// TS 用对象插入顺序找第一个 Catalog；Go map 无序，按对象号排序保证确定性。
	nums := make([]int, 0, len(objects))
	for num := range objects {
		nums = append(nums, num)
	}
	sort.Ints(nums)
	for _, num := range nums {
		if dict, ok := DictOf(objects[num].Value); ok && IsName(dict["Type"], "Catalog") {
			catalogDict = dict
			break
		}
	}
	visited := map[int]bool{}
	var walk func(value any, inherited PdfDict)
	walk = func(value any, inherited PdfDict) {
		if value == nil {
			return
		}
		if ref, ok := value.(PdfRef); ok {
			if visited[ref.Ref] {
				return
			}
			visited[ref.Ref] = true
		}
		dict, ok := DictOf(ResolveValue(objects, value))
		if !ok {
			return
		}
		resources := inherited
		if r, ok := DictOf(ResolveValue(objects, dict["Resources"])); ok {
			resources = r
		}
		if IsName(dict["Type"], "Page") {
			pages = append(pages, pageInfo{dict: dict, resources: resources})
			return
		}
		if kids, ok := dict["Kids"].([]any); ok {
			for _, kid := range kids {
				walk(kid, resources)
			}
		}
	}
	if catalogDict != nil {
		if pagesVal, ok := catalogDict["Pages"]; ok && pagesVal != nil {
			walk(pagesVal, nil)
		}
	}
	if len(pages) > 0 {
		return pages
	}
	// 损坏的页面树仍留下 /Type /Page 对象；对象号顺序就是文件顺序。
	for _, num := range nums {
		object := objects[num]
		if dict, ok := DictOf(object.Value); ok && IsName(dict["Type"], "Page") {
			var resources PdfDict
			if r, ok := DictOf(ResolveValue(objects, dict["Resources"])); ok {
				resources = r
			}
			pages = append(pages, pageInfo{dict: dict, resources: resources})
		}
	}
	return pages
}

func pageContent(page pageInfo, objects map[int]PdfObject) []byte {
	contents, _ := page.dict["Contents"]
	if contents == nil {
		return []byte{}
	}
	items, isArray := contents.([]any)
	if !isArray {
		items = []any{contents}
	}
	out := make([]byte, 0)
	for _, item := range items {
		obj := ResolveObject(objects, item)
		if obj != nil && len(obj.Stream) > 0 {
			out = append(out, DecodeStream(*obj)...)
			out = append(out, '\n')
		}
	}
	return out
}

func pageFonts(page pageInfo, objects map[int]PdfObject) map[string]FontDecoder {
	fonts := map[string]FontDecoder{}
	if page.resources == nil {
		return fonts
	}
	fontDict, ok := DictOf(ResolveValue(objects, page.resources["Font"]))
	if !ok {
		return fonts
	}
	for name, value := range fontDict {
		fonts[name] = BuildFontDecoder(objects, value)
	}
	return fonts
}

// PdfExtractResult 是抽取结果：页数及各页文本。
type PdfExtractResult struct {
	PageCount int
	Pages     []string
}

var (
	pdfEncryptRefRe     = regexp.MustCompile(`/Encrypt\s*\d+\s+\d+\s+R`)
	pdfTrailerEncryptRe = regexp.MustCompile(`(?s)trailer.{0,200}/Encrypt\b`)
)

// ExtractPdfText 抽取每页文本层；加密 PDF 以恢复提示拒绝。
func ExtractPdfText(buffer []byte) (PdfExtractResult, error) {
	if len(buffer) < 5 || string(buffer[:5]) != "%PDF-" {
		return PdfExtractResult{}, PdfErrorf("file is not a PDF (missing %PDF- header)")
	}
	text := latin1String(buffer)
	if pdfEncryptRefRe.MatchString(text) || pdfTrailerEncryptRe.MatchString(text) {
		return PdfExtractResult{}, PdfErrorf(
			"PDF is encrypted",
			"decrypt it first (for example `qpdf --decrypt input.pdf output.pdf`), then read the copy",
		)
	}
	objects := scanObjects(text, buffer)
	expandObjectStreams(objects)
	pages := collectPages(objects)
	extracted := make([]string, 0, len(pages))
	for _, page := range pages {
		content := pageContent(page, objects)
		if len(content) > 0 {
			extracted = append(extracted, ExtractStreamText(content, pageFonts(page, objects)))
		} else {
			extracted = append(extracted, "")
		}
	}
	return PdfExtractResult{PageCount: len(extracted), Pages: extracted}, nil
}

var pdfPagePieceRe = regexp.MustCompile(`^(\d+)(?:\s*-\s*(\d+))?$`)

func parsePagePiece(piece string, pageCount int) ([]int, error) {
	m := pdfPagePieceRe.FindStringSubmatch(piece)
	if m == nil {
		return nil, PdfErrorf(
			fmt.Sprintf(`invalid pages value "%s"`, piece),
			`use page numbers and ranges, such as "1", "2-4", or "1-2,5"`,
		)
	}
	start, _ := strconv.Atoi(m[1])
	end := start
	if m[2] != "" {
		end, _ = strconv.Atoi(m[2])
	}
	if end < start {
		return nil, PdfErrorf(
			fmt.Sprintf(`invalid pages range "%s"`, piece),
			"the end page must be at or after the start page",
		)
	}
	if start < 1 || end > pageCount {
		return nil, PdfErrorf(
			fmt.Sprintf("pages %s are outside this %d-page PDF", piece, pageCount),
			fmt.Sprintf("read a range within pages 1-%d", pageCount),
		)
	}
	selected := make([]int, 0, end-start+1)
	for page := start; page <= end; page++ {
		selected = append(selected, page)
	}
	return selected, nil
}

// ParsePageSelection 解析 pages 参数：单页、范围或逗号分隔组合；空值表示全部页。
// 返回去重并升序的 1-based 页号。
func ParsePageSelection(spec any, pageCount int) ([]int, error) {
	all := func() []int {
		out := make([]int, pageCount)
		for i := range out {
			out[i] = i + 1
		}
		return out
	}
	if spec == nil {
		return all(), nil
	}
	var raw string
	switch v := spec.(type) {
	case string:
		raw = v
	case int:
		raw = strconv.Itoa(v)
	case int64:
		raw = strconv.FormatInt(v, 10)
	case float64:
		raw = strconv.FormatFloat(v, 'f', -1, 64)
	default:
		raw = fmt.Sprint(v)
	}
	text := strings.TrimSpace(raw)
	if text == "" {
		return all(), nil
	}
	selected := map[int]struct{}{}
	for _, part := range strings.Split(text, ",") {
		piece := strings.TrimSpace(part)
		if piece == "" {
			continue
		}
		pages, err := parsePagePiece(piece, pageCount)
		if err != nil {
			return nil, err
		}
		for _, page := range pages {
			selected[page] = struct{}{}
		}
	}
	if len(selected) == 0 {
		return all(), nil
	}
	out := make([]int, 0, len(selected))
	for page := range selected {
		out = append(out, page)
	}
	sort.Ints(out)
	return out, nil
}
