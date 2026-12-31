// 指令文件读取与 @include 展开：复制进每轮请求前缀，因此有总长度、递归深度、
// 单文件大小限制，并在文本里说明任何被跳过或截断的内容。
//
// 来源：core/prompt/instructionIncludes.ts
package prompt

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

const (
	MaxInstructionChars = 40000
	MaxIncludeDepth     = 5
	maxReadBytes        = 1024 * 1024
)

var nonTextExtensions = map[string]struct{}{
	".pdf": {}, ".png": {}, ".jpg": {}, ".jpeg": {}, ".gif": {}, ".ico": {},
	".webp": {}, ".avif": {}, ".mp3": {}, ".mp4": {}, ".mov": {}, ".wav": {},
	".zip": {}, ".gz": {}, ".tar": {}, ".7z": {}, ".exe": {}, ".dll": {},
	".so": {}, ".dylib": {}, ".class": {}, ".jar": {}, ".woff": {}, ".woff2": {},
	".ttf": {}, ".otf": {}, ".eot": {},
}

// token 只有指向路径时才视为 include：带斜杠、指令文件后缀，或磁盘上存在的带点名字。
var includedSuffixes = []string{".md", ".markdown", ".mdx", ".txt", ".rst", ".adoc"}

var includeRe = regexp.MustCompile(`(^|[\s,([{])@((?:[~/][\w.~/\\-]*)|(?:[A-Za-z]:[\\/])?[\w.~-][\w.~/\\-]*)`)

var (
	fencedLineRe = regexp.MustCompile("^\\s*(```|~~~)")
	trailingNLRe = regexp.MustCompile(`\n+$`)
)

// IncludeTargets 返回一行文本里按顺序出现的 include 目标。
func IncludeTargets(line string) []string {
	matches := includeRe.FindAllStringSubmatch(line, -1)
	targets := make([]string, 0, len(matches))
	for _, match := range matches {
		targets = append(targets, match[2])
	}
	return targets
}

func isIncludeIntent(target, resolved string) bool {
	if strings.Contains(target, "/") {
		return true
	}
	for _, suffix := range includedSuffixes {
		if strings.HasSuffix(target, suffix) {
			return true
		}
	}
	_, err := os.Stat(resolved)
	return err == nil
}

func labelFor(filePath, cwd string) string {
	relative, err := filepath.Rel(cwd, filePath)
	if err != nil || relative == "" || relative == "." || strings.HasPrefix(relative, "..") {
		return filePath
	}
	return relative
}

func looksBinary(content string) bool {
	head := content
	if len(head) > 8192 {
		head = head[:8192]
	}
	return strings.ContainsRune(head, '\x00')
}

func resolveInclude(target, fromFile string) string {
	if strings.HasPrefix(target, "~/") {
		return filepath.Join(os.Getenv("HOME"), target[2:])
	}
	if filepath.IsAbs(target) {
		return target
	}
	return filepath.Clean(filepath.Join(filepath.Dir(fromFile), target))
}

func expandFile(filePath string, depth int, stack map[string]bool, notes *[]string, cwd string) string {
	label := labelFor(filePath, cwd)

	if stack[filePath] {
		*notes = append(*notes, "@"+label+" is circular, so it was followed only once")
		return ""
	}
	if depth > MaxIncludeDepth {
		*notes = append(*notes, fmt.Sprintf("@%s was not followed: includes stop at %d levels", label, MaxIncludeDepth))
		return ""
	}

	stat, err := os.Stat(filePath)
	if err != nil {
		*notes = append(*notes, label+" could not be read")
		return ""
	}
	if !stat.Mode().IsRegular() {
		*notes = append(*notes, label+" is not a file")
		return ""
	}
	if _, nonText := nonTextExtensions[strings.ToLower(filepath.Ext(filePath))]; nonText {
		*notes = append(*notes, label+" is not a text file, so it was not included")
		return ""
	}
	if stat.Size() > maxReadBytes {
		*notes = append(*notes, fmt.Sprintf("%s is %s bytes, over the %s byte limit, so it was not read",
			label, formatCommas(stat.Size()), formatCommas(maxReadBytes)))
		return ""
	}

	data, err := os.ReadFile(filePath)
	if err != nil {
		*notes = append(*notes, fmt.Sprintf("%s could not be read (%s)", label, err.Error()))
		return ""
	}
	content := string(data)
	if looksBinary(content) {
		*notes = append(*notes, label+" is not a text file, so it was not included")
		return ""
	}

	stack[filePath] = true
	var out strings.Builder
	fenced := false

	for _, rawLine := range strings.Split(content, "\n") {
		if fencedLineRe.MatchString(rawLine) {
			fenced = !fenced
			out.WriteString(rawLine)
			out.WriteByte('\n')
			continue
		}
		line := rawLine
		if !fenced {
			line = expandLine(rawLine, filePath, depth, stack, notes, cwd, label)
		}
		out.WriteString(line)
		out.WriteByte('\n')
	}

	delete(stack, filePath)
	return trailingNLRe.ReplaceAllString(out.String(), "")
}

func expandLine(line, filePath string, depth int, stack map[string]bool, notes *[]string, cwd, label string) string {
	matches := includeRe.FindAllStringSubmatchIndex(line, -1)
	if len(matches) == 0 {
		return line
	}
	var out strings.Builder
	last := 0
	for _, match := range matches {
		out.WriteString(line[last:match[0]])
		before := line[match[2]:match[3]]
		target := line[match[4]:match[5]]
		resolved := resolveInclude(target, filePath)
		if !isIncludeIntent(target, resolved) {
			out.WriteString(line[match[0]:match[1]])
		} else if _, err := os.Stat(resolved); err != nil {
			*notes = append(*notes, "@"+target+" in "+label+" does not exist")
			out.WriteString(line[match[0]:match[1]])
		} else {
			included := expandFile(resolved, depth+1, stack, notes, cwd)
			out.WriteString(before)
			out.WriteString(strings.TrimRightFunc(included, unicode.IsSpace))
		}
		last = match[1]
	}
	out.WriteString(line[last:])
	return out.String()
}

func defaultInstructionCwd() string {
	return util.WorkspaceRoot(context.Background())
}

// LoadInstructionFile 读取一个指令文件并展开 @include，同时把跳过/截断情况写进文本。
func LoadInstructionFile(filePath string, cwdArgs ...string) string {
	cwd := ""
	if len(cwdArgs) > 0 {
		cwd = cwdArgs[0]
	}
	if cwd == "" {
		cwd = defaultInstructionCwd()
	}
	notes := make([]string, 0)
	absPath, err := filepath.Abs(filePath)
	if err != nil {
		absPath = filepath.Clean(filePath)
	}
	// 规则文件是系统注入的片段视图：模型改它之前必须先显式 Read。
	tools.MarkFilePartialView(absPath)
	text := expandFile(absPath, 1, make(map[string]bool), &notes, cwd)
	result := text

	if utf8.RuneCountInString(result) > MaxInstructionChars {
		runes := []rune(result)
		head := string(runes[:MaxInstructionChars])
		dropped := len(runes) - MaxInstructionChars
		result = fmt.Sprintf("%s\n\n[Truncated: %s more characters of this file are not shown. The limit is %s characters.]",
			head, formatCommas(int64(dropped)), formatCommas(MaxInstructionChars))
	}

	if len(notes) > 0 {
		seen := make(map[string]struct{}, len(notes))
		deduped := make([]string, 0, len(notes))
		for _, note := range notes {
			if _, dup := seen[note]; dup {
				continue
			}
			seen[note] = struct{}{}
			deduped = append(deduped, note)
		}
		result = result + "\n\n[Includes: " + strings.Join(deduped, "; ") + "]"
	}
	return result
}

// formatCommas 等价于 JS 的 toLocaleString（千分位）。
func formatCommas(value int64) string {
	digits := fmt.Sprintf("%d", value)
	negative := strings.HasPrefix(digits, "-")
	if negative {
		digits = digits[1:]
	}
	var b strings.Builder
	if negative {
		b.WriteByte('-')
	}
	runes := []rune(digits)
	for i, ch := range runes {
		if i > 0 && (len(runes)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(ch)
	}
	return b.String()
}
