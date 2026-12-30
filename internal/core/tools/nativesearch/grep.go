// 原生内容搜索：用仓库自己的忽略规则遍历，跳过二进制文件，按行匹配并
// 以 "文件:行号:行内容" 输出；大目录下用并发扫描替代 Node worker 线程。
// 来源：core/tools/nativeSearch/grep.ts
package nativesearch

import (
	"bytes"
	"context"
	"os"
	"regexp"
	"runtime"
	"strings"
	"unicode/utf16"
)

// NativeGrepOptions 是原生 grep 选项。
type NativeGrepOptions struct {
	Root          string
	WorkspaceRoot string
	Pattern       string
	FilePattern   string
	ExcludeGlobs  []string
	DeniedGlobs   []string
	Signal        context.Context
}

// poolSize 是扫描并发度：CPU 数减一，限制在 1..8。
func poolSize() int {
	size := runtime.NumCPU() - 1
	if size < 1 {
		size = 1
	}
	if size > 8 {
		size = 8
	}
	return size
}

// ResetGrepPoolForTests 保留给测试的重置入口；Go 版按批次起 goroutine，
// 没有常驻工作池需要释放。
func ResetGrepPoolForTests() {}

var regexSpecialPattern = regexp.MustCompile(`[.*+?^${}()|[\]\\]`)

func isLiteralPattern(pattern string) bool {
	return !regexSpecialPattern.MatchString(pattern)
}

// decodeText 解码文本：UTF-16LE/BE BOM 按小端/大端解，含 NUL 视为二进制，
// 其余按 UTF-8。与 TS 的 worker 内 decode 保持一致。
func decodeText(buffer []byte) (string, bool) {
	if len(buffer) >= 2 && buffer[0] == 0xff && buffer[1] == 0xfe {
		return decodeUTF16(buffer[2:], false), true
	}
	if len(buffer) >= 2 && buffer[0] == 0xfe && buffer[1] == 0xff {
		return decodeUTF16(buffer[2:], true), true
	}
	if bytes.IndexByte(buffer, 0) != -1 {
		return "", false
	}
	return string(buffer), true
}

func decodeUTF16(data []byte, bigEndian bool) string {
	units := make([]uint16, 0, len(data)/2)
	for i := 0; i+1 < len(data); i += 2 {
		if bigEndian {
			units = append(units, uint16(data[i])<<8|uint16(data[i+1]))
		} else {
			units = append(units, uint16(data[i])|uint16(data[i+1])<<8)
		}
	}
	return string(utf16.Decode(units))
}

func grepPathsInline(files []string, pattern string, literal *string, signal context.Context) []string {
	var regex *regexp.Regexp
	if literal == nil {
		regex = regexp.MustCompile(pattern)
	}
	matches := make([]string, 0)
	for _, file := range files {
		if signal != nil && signal.Err() != nil {
			break
		}
		buffer, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		text, ok := decodeText(buffer)
		if !ok {
			continue
		}
		if literal != nil && !strings.Contains(text, *literal) {
			continue
		}
		for index, line := range strings.Split(text, "\n") {
			hit := false
			if literal == nil {
				hit = regex.MatchString(line)
			} else {
				hit = strings.Contains(line, *literal)
			}
			if hit {
				matches = append(matches, file+":"+itoa(index+1)+":"+line)
			}
		}
	}
	return matches
}

const grepBatchFiles = 64

func grepPaths(files []string, pattern string, literal *string, signal context.Context) []string {
	if signal != nil && signal.Err() != nil {
		return []string{}
	}
	size := poolSize()
	if len(files) < grepBatchFiles || size == 1 {
		return grepPathsInline(files, pattern, literal, signal)
	}
	var regex *regexp.Regexp
	if literal == nil {
		// GrepFiles 已校验过模式，这里不会失败。
		regex, _ = regexp.Compile(pattern)
	}
	// 按批次切分文件，保持结果顺序与文件顺序一致。
	batches := make([][]string, 0)
	for i := 0; i < len(files); i += grepBatchFiles {
		end := i + grepBatchFiles
		if end > len(files) {
			end = len(files)
		}
		batches = append(batches, files[i:end])
	}
	results := make([][]string, len(batches))
	sem := make(chan struct{}, size)
	done := make(chan struct{}, len(batches))
	for index, batch := range batches {
		go func(index int, batch []string) {
			sem <- struct{}{}
			results[index] = grepBatch(batch, regex, literal, signal)
			<-sem
			done <- struct{}{}
		}(index, batch)
	}
	for range batches {
		<-done
	}
	if signal != nil && signal.Err() != nil {
		return []string{}
	}
	flat := make([]string, 0)
	for _, result := range results {
		flat = append(flat, result...)
	}
	return flat
}

func grepBatch(files []string, regex *regexp.Regexp, literal *string, signal context.Context) []string {
	matches := make([]string, 0)
	for _, file := range files {
		if signal != nil && signal.Err() != nil {
			break
		}
		buffer, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		text, ok := decodeText(buffer)
		if !ok {
			continue
		}
		if literal != nil && !strings.Contains(text, *literal) {
			continue
		}
		for index, line := range strings.Split(text, "\n") {
			hit := false
			if literal != nil {
				hit = strings.Contains(line, *literal)
			} else {
				hit = regex.MatchString(line)
			}
			if hit {
				matches = append(matches, file+":"+itoa(index+1)+":"+line)
			}
		}
	}
	return matches
}

// GrepFiles 在进程内搜索文件内容：用仓库自身忽略规则遍历，跳过二进制文件，
// 大目录下并发读取。
func GrepFiles(options NativeGrepOptions) ([]string, error) {
	if _, err := regexp.Compile(options.Pattern); err != nil {
		return nil, NewInvalidSearchPatternError(options.Pattern, err)
	}
	var literal *string
	if isLiteralPattern(options.Pattern) {
		pattern := options.Pattern
		literal = &pattern
	}
	var include []string
	if options.FilePattern != "" {
		include = []string{options.FilePattern}
	}
	respect := true
	walked := WalkFiles(WalkOptions{
		Root:               options.Root,
		WorkspaceRoot:      options.WorkspaceRoot,
		IncludeGlobs:       include,
		ExcludeGlobs:       options.ExcludeGlobs,
		DeniedGlobs:        options.DeniedGlobs,
		IncludeHiddenFiles: false,
		IncludeHiddenDirs:  false,
		RespectIgnoreFiles: &respect,
		Signal:             options.Signal,
	})
	paths := make([]string, 0, len(walked))
	for _, file := range walked {
		paths = append(paths, file.Path)
	}
	return grepPaths(paths, options.Pattern, literal, options.Signal), nil
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	negative := value < 0
	if negative {
		value = -value
	}
	var buf [20]byte
	i := len(buf)
	for value > 0 {
		i--
		buf[i] = byte('0' + value%10)
		value /= 10
	}
	if negative {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
