// Read 工具：带行号读取文本文件、图片（返回图片内容）、PDF（提取文本层），
// 支持范围/偏移读取、缓存结果引用与文件状态记录。
// 来源：core/tools/readFile.ts
package tools

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

func missingFileError(filePath string, cache *ToolResultCache) error {
	if cache != nil {
		if cached := cache.Lookup(filePath); cached.Status == "evicted" {
			return util.NewTntError(util.TntErrorReasonUnspecified, FormatToolResultCacheMiss(FormatToolResultCacheMissOptions{
				Ref:      filePath,
				Evicted:  cached.Evicted,
				CacheDir: cache.Directory(),
			}))
		}
	}
	return util.NewTntError(util.TntErrorReasonUnspecified, FormatToolError(FormatToolErrorOptions{
		What:     fmt.Sprintf("file does not exist: %s", filePath),
		Why:      "there is nothing at that path to read",
		NextStep: "check the path, or find the file with Glob and read the path it returns",
	}))
}

// ReadRangeArgs 是范围读取参数（start_line/end_line 或 offset/limit）。
type ReadRangeArgs struct {
	StartLine *float64
	EndLine   *float64
	Offset    *float64
	Limit     *float64
}

// ReadRange 把请求的范围夹到文件行数内；单边范围或两种写法混用会被拒绝。
// 返回 (start, end, ok, error)；ok=false 表示未请求范围。
func ReadRange(args ReadRangeArgs, lineCount int) (int, int, bool, error) {
	start := args.StartLine
	end := args.EndLine
	offset := args.Offset
	limit := args.Limit
	hasRange := start != nil || end != nil
	hasOffsetLimit := offset != nil || limit != nil
	if hasRange && hasOffsetLimit {
		return 0, 0, false, util.NewTntError(util.TntErrorReasonUnspecified, FormatToolError(FormatToolErrorOptions{
			What:     "start_line/end_line and offset/limit were both given",
			Why:      "they name the same section two ways, so honouring one would silently ignore the other",
			NextStep: "send only one of the two spellings",
		}))
	}
	if hasOffsetLimit {
		first := 1
		if offset != nil {
			first = int(math.Floor(*offset))
		}
		if first < 1 {
			return 0, 0, false, util.NewTntError(util.TntErrorReasonUnspecified, FormatToolError(FormatToolErrorOptions{
				What:     fmt.Sprintf("offset %v is not a line in the file", readRangeValue(args.Offset)),
				Why:      "offset counts from 1, like start_line",
				NextStep: "pass offset 1 for the first line",
			}))
		}
		if limit != nil && *limit < 1 {
			return 0, 0, false, util.NewTntError(util.TntErrorReasonUnspecified, FormatToolError(FormatToolErrorOptions{
				What:     fmt.Sprintf("limit %v asks for no lines", readRangeValue(args.Limit)),
				Why:      "limit is a count of lines to return",
				NextStep: "pass a limit of at least 1, or omit it to read to the size cap",
			}))
		}
		if first > lineCount {
			return 0, 0, false, util.NewTntError(util.TntErrorReasonUnspecified, FormatToolError(FormatToolErrorOptions{
				What:     fmt.Sprintf("offset %d is past the end of a %d-line file", first, lineCount),
				NextStep: fmt.Sprintf("read a section within lines 1-%d, or search the file with Search", lineCount),
			}))
		}
		last := lineCount
		if limit != nil {
			last = min(first+int(math.Floor(*limit))-1, lineCount)
		}
		return first, last, true, nil
	}
	if !hasRange {
		return 0, 0, false, nil
	}
	if start == nil || end == nil || *end < *start {
		return 0, 0, false, util.NewTntError(util.TntErrorReasonUnspecified, FormatToolError(FormatToolErrorOptions{
			What:     "start_line and end_line must both be given, with end_line at or after start_line",
			Why:      "half a range would read to the end of the file, which is the oversized answer the range exists to avoid",
			NextStep: "give both ends, or use offset with an optional limit",
		}))
	}
	if *start < 1 {
		return 0, 0, false, util.NewTntError(util.TntErrorReasonUnspecified, FormatToolError(FormatToolErrorOptions{
			What:     fmt.Sprintf("start_line %v is not a line in the file", readRangeValue(args.StartLine)),
			Why:      "start_line counts from 1",
			NextStep: "pass start_line 1 for the first line",
		}))
	}
	if int(*start) > lineCount {
		return 0, 0, false, util.NewTntError(util.TntErrorReasonUnspecified, FormatToolError(FormatToolErrorOptions{
			What:     fmt.Sprintf("start_line %d is past the end of a %d-line file", int(*start), lineCount),
			NextStep: fmt.Sprintf("read a section within lines 1-%d, or search the file with Search", lineCount),
		}))
	}
	startInt := int(math.Floor(*start))
	endInt := min(int(math.Floor(*end)), lineCount)
	return startInt, endInt, true, nil
}

func readRangeValue(v *float64) any {
	if v == nil {
		return "undefined"
	}
	if *v == math.Trunc(*v) {
		return int(*v)
	}
	return *v
}

var imageMIMEByExtension = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".webp": "image/webp",
	".gif":  "image/gif",
}

// Base64 增长三分之一；3 MB 的图片仍在请求内联上限内。
const maxInlineImageBytes = 3 * 1024 * 1024

// imageResult 返回图片字节，供宿主附加到对话；星号返回值表示不适用或读取失败。
func imageResult(ctx context.Context, filePath string) (any, error) {
	mimeType, ok := imageMIMEByExtension[strings.ToLower(filepath.Ext(filePath))]
	if !ok {
		return nil, nil
	}
	stat, err := os.Stat(filePath)
	if err != nil {
		return nil, nil
	}
	size := stat.Size()
	if size > maxInlineImageBytes {
		return FormatToolError(FormatToolErrorOptions{
			What:     fmt.Sprintf("image is too large to read inline: %s (%.1f MB)", filePath, float64(size)/(1024*1024)),
			Why:      "the inline limit is 3 MB, because base64 grows the bytes by a third against the request cap",
			NextStep: "crop or resize the image first, then read the smaller file",
		}), nil
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, nil
	}
	oriented := OrientedImage{Buffer: data, Corrected: false, Orientation: 1}
	if mimeType == "image/jpeg" {
		if result, err := AutoOrientImage(data); err == nil {
			oriented = result
		}
	}
	if len(oriented.Buffer) > maxInlineImageBytes {
		return FormatToolError(FormatToolErrorOptions{
			What:     fmt.Sprintf("image is too large to read inline after orientation: %s (%.1f MB)", filePath, float64(len(oriented.Buffer))/(1024*1024)),
			Why:      "the inline limit is 3 MB, because base64 grows the bytes by a third against the request cap",
			NextStep: "crop or resize the image first, then read the smaller file",
		}), nil
	}
	orientationNote := ""
	if oriented.Corrected {
		orientationNote = fmt.Sprintf(" Auto-oriented from EXIF orientation %d.", oriented.Orientation)
	} else if oriented.Note != "" {
		orientationNote = " " + oriented.Note
	}
	return ToolResult{
		Content: fmt.Sprintf("Read %s (%s, %d bytes).%s", filePath, mimeType, len(oriented.Buffer), orientationNote),
		Images: []ToolImage{{
			MimeType: mimeType,
			Data:     base64.StdEncoding.EncodeToString(oriented.Buffer),
		}},
	}, nil
}

// readFileTool 是 Read 工具。
var readFileTool = Tool{
	Name:        "Read",
	DisplayName: "Read",
	Description: fmt.Sprintf(`Read the contents of a file at the specified path, with each line numbered.
One call returns at most %d lines or about %d characters (the character cap scales with the model's context window); a larger file is refused rather than cut, so pass start_line and end_line (or offset and limit) to read the section you need instead of guessing at the whole file. When a section is cut by the size limit the result says how many lines were omitted and which line to continue from.
Image files (png, jpg, jpeg, webp, gif) are returned as image content so a vision model can look at them; start_line and end_line apply to text only.
PDF files return the text layer with each page labelled; pass pages for a range (at most %d pages per call), and a scanned PDF with no text layer says so instead of returning noise.
Do not read a file back just to confirm an edit landed: the edit would have failed if it did not apply, and the file's state is tracked for you.`, DEFAULT_READ_FILE_MAX_LINES, DEFAULT_READ_FILE_MAX_CHARS, MAX_PDF_PAGES_PER_CALL),
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"filepath"},
		Properties: map[string]ParameterSchema{
			"filepath": {
				Type:        "string",
				Description: "The path to the file to read",
			},
			"start_line": {
				Type:        "number",
				Description: "First line of the section to read, counting from 1 (requires end_line)",
			},
			"end_line": {
				Type:        "number",
				Description: "Last line of the section to read, inclusive",
			},
			"offset": {
				Type:        "number",
				Description: "First line of the section to read, counting from 1 (alternative spelling of start_line; do not combine with start_line/end_line)",
			},
			"limit": {
				Type:        "number",
				Description: "How many lines to read from offset (omit to read up to the size limit)",
			},
			"pages": {
				Type:        "string",
				Description: `For PDF files: a page number or range to read, such as "2" or "1-3,5" (1-based; defaults to the first 20 pages)`,
			},
		},
	},
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilitySignal,
	Preprocess: func(args map[string]any) (PreprocessToolCallResult, error) {
		filePath, _ := args["filepath"].(string)
		if strings.HasPrefix(filePath, "./") {
			filePath = filePath[2:]
		}
		if err := throwIfFileIsSecurityConcern(filePath); err != nil {
			return PreprocessToolCallResult{}, err
		}
		return PreprocessToolCallResult{
			Args:    args,
			Preview: []ToolCallPreview{{Type: "text", Content: fmt.Sprintf("Will read %s", FormatToolArgument(filePath))}},
		}, nil
	},
	Run: func(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		ctx := context.Background()
		if runCtx != nil && runCtx.Signal != nil {
			ctx = runCtx.Signal
		}
		if err := ThrowIfAborted(ctx); err != nil {
			return nil, err
		}
		filePath, _ := args["filepath"].(string)
		if strings.HasPrefix(filePath, "./") {
			filePath = filePath[2:]
		}
		result, err := readFileRun(ctx, args, filePath, runCtx)
		if err != nil {
			var tntErr *util.TntError
			if errors.As(err, &tntErr) {
				return nil, err
			}
			return nil, &util.TntError{
				Reason: util.TntErrorReasonUnspecified,
				Message: FormatToolError(FormatToolErrorOptions{
					What:     fmt.Sprintf("reading %s failed", filePath),
					Why:      err.Error(),
					NextStep: "check that the path is a readable file (List shows a directory's entries), then retry",
				}),
			}
		}
		return result, nil
	},
}

// NearbyInstructionsProvider 由提示词包注入：成功读文件后返回附近尚未加载的指令文件文本。
var NearbyInstructionsProvider func(filePath string) string

func readFileRun(ctx context.Context, args map[string]any, filePath string, runCtx *ToolRunContext) (ToolRunResult, error) {
	resultCache := CurrentSessionToolResultCache()
	referencedID := ParseToolResultURI(filePath)
	if referencedID != nil {
		cached := ToolResultLookup{Status: "missing"}
		if resultCache != nil {
			cached = resultCache.Touch(filePath)
		}
		if cached.Status == "found" {
			filePath = cached.FilePath
		} else {
			var cacheDir string
			if resultCache != nil {
				cacheDir = resultCache.Directory()
			}
			return nil, util.NewTntError(util.TntErrorReasonUnspecified, FormatToolResultCacheMiss(FormatToolResultCacheMissOptions{
				Ref:      filePath,
				Evicted:  cached.Evicted,
				CacheDir: cacheDir,
			}))
		}
	}

	if err := throwIfFileIsSecurityConcern(filePath); err != nil {
		return nil, err
	}

	image, err := imageResult(ctx, filePath)
	if err != nil {
		return nil, err
	}
	if image != nil {
		return image, nil
	}

	if !IsWorkspaceFileServiceActive() {
		if _, err := os.Stat(filePath); err != nil {
			return nil, missingFileError(filePath, resultCache)
		}
	}
	if !IsWorkspaceFileServiceActive() && IsPdfFile(filePath) {
		var pagesArg any
		if pages, ok := args["pages"]; ok {
			pagesArg = pages
		}
		return ReadPdfFile(filePath, pagesArg, runCtx), nil
	}
	read, err := ReadWorkspaceTextFile(ctx, filePath)
	if err != nil {
		if !IsWorkspaceFileServiceActive() {
			if _, statErr := os.Stat(filePath); statErr != nil {
				return nil, missingFileError(filePath, resultCache)
			}
		}
		return nil, err
	}
	if resultCache != nil {
		resultCache.Touch(filePath)
	}
	realPath := read.RealPath
	content := read.Content
	appendNearby := func(text string) string {
		if NearbyInstructionsProvider == nil {
			return text
		}
		return text + NearbyInstructionsProvider(realPath)
	}

	if strings.ContainsRune(content, '\u0000') {
		return nil, util.NewTntError(util.TntErrorReasonUnspecified, FormatToolError(FormatToolErrorOptions{
			What:     fmt.Sprintf("%s is a binary file, not text", filePath),
			Why:      "its contents contain NUL bytes, so a text read would return undecodable noise",
			NextStep: "inspect it with Bash (for example `file` or a hex dump of the part you need) instead of Read",
		}))
	}

	parallelCount := 1
	var contextWindow *int
	if runCtx != nil {
		if runCtx.ParallelToolCallCount > 0 {
			parallelCount = runCtx.ParallelToolCallCount
		}
		contextWindow = runCtx.ContextWindow
	}
	baseMaxLines := GetReadFileMaxLines()
	baseMaxChars := GetReadFileMaxChars(contextWindow)
	maxLines := baseMaxLines / parallelCount
	maxChars := baseMaxChars / parallelCount
	allLines := strings.Split(content, "\n")
	lineCount := len(allLines)
	charCount := readRuneLen(content)

	rangeInput := rangeArgsFromMap(args)
	start, end, hasRange, err := ReadRange(rangeInput, lineCount)
	if err != nil {
		return nil, err
	}
	if hasRange {
		sectionEnd := min(end, len(allLines))
		sectionStart := min(max(start-1, 0), sectionEnd)
		section := allLines[sectionStart:sectionEnd]
		headerFor := func(lastShown int) string {
			return fmt.Sprintf("Content of %s (lines %d-%d of %d):", filePath, start, lastShown, lineCount)
		}
		suffixFor := func(lastShown int) string {
			return TruncationNote(TruncationNoteOptions{
				LastShown:    lastShown,
				RequestedEnd: end,
				LineCount:    lineCount,
				MaxChars:     maxChars,
			})
		}
		rangeKey := fmt.Sprintf("%d-%d", start, end)
		if ReadUnchangedStubEnabled() && UnchangedSinceLastRead(realPath, rangeKey) {
			return FileUnchangedStub(filePath), nil
		}
		kept := FitNumberedLines(FitNumberedLinesOptions{
			Lines:     section,
			FirstLine: start,
			MaxChars:  maxChars,
			HeaderFor: headerFor,
			SuffixFor: suffixFor,
		})
		MarkFileRead(realPath, rangeKey)
		lastShown := start + len(kept) - 1
		return appendNearby(headerFor(lastShown) + "\n" + NumberLines(kept, start) + suffixFor(lastShown)), nil
	}

	if charCount > maxChars || lineCount > maxLines {
		parallelNote := ""
		if parallelCount > 1 {
			parallelNote = fmt.Sprintf(" (Note: limit reduced due to %d parallel tool calls. Single-tool limit: %s characters or %s lines.)",
				parallelCount, formatLocaleNumber(int64(baseMaxChars)), formatLocaleNumber(int64(baseMaxLines)))
		}
		return nil, util.NewTntError(util.TntErrorReasonFileTooLarge, FormatToolError(FormatToolErrorOptions{
			What: fmt.Sprintf("file is too large to read whole: %s (%s characters, %s lines)",
				filePath, formatLocaleNumber(int64(charCount)), formatLocaleNumber(int64(lineCount))),
			Why: fmt.Sprintf("one call returns at most %s characters or %s lines.%s",
				formatLocaleNumber(int64(maxChars)), formatLocaleNumber(int64(maxLines)), parallelNote),
			NextStep: fmt.Sprintf("read a section with start_line and end_line (for example start_line=1, end_line=%d), or search within it with Search, instead of shell commands", min(lineCount, 500)),
		}))
	}

	headerFor := func(lastShown int) string {
		if lastShown == lineCount {
			return fmt.Sprintf("Content of %s:", filePath)
		}
		return fmt.Sprintf("Content of %s (lines 1-%d of %d):", filePath, lastShown, lineCount)
	}
	suffixFor := func(lastShown int) string {
		return TruncationNote(TruncationNoteOptions{
			LastShown:    lastShown,
			RequestedEnd: lineCount,
			LineCount:    lineCount,
			MaxChars:     maxChars,
		})
	}
	kept := FitNumberedLines(FitNumberedLinesOptions{
		Lines:     allLines,
		FirstLine: 1,
		MaxChars:  maxChars,
		HeaderFor: headerFor,
		SuffixFor: suffixFor,
	})
	rangeKey := "all"
	if len(kept) < lineCount {
		rangeKey = fmt.Sprintf("1-%d", len(kept))
	}
	if ReadUnchangedStubEnabled() && UnchangedSinceLastRead(realPath, rangeKey) {
		return FileUnchangedStub(filePath), nil
	}
	MarkFileRead(realPath, rangeKey)
	return appendNearby(headerFor(len(kept)) + "\n" + NumberLines(kept, 1) + suffixFor(len(kept))), nil
}

func rangeArgsFromMap(args map[string]any) ReadRangeArgs {
	toPtr := func(key string) *float64 {
		raw, ok := args[key]
		if !ok || raw == nil {
			return nil
		}
		switch v := raw.(type) {
		case float64:
			return &v
		case int:
			f := float64(v)
			return &f
		case int64:
			f := float64(v)
			return &f
		}
		return nil
	}
	return ReadRangeArgs{
		StartLine: toPtr("start_line"),
		EndLine:   toPtr("end_line"),
		Offset:    toPtr("offset"),
		Limit:     toPtr("limit"),
	}
}

func readRuneLen(s string) int {
	return len([]rune(s))
}
