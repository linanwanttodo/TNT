// Package output 是 CLI 子命令的统一输出层：同一份数据按 human / json / quiet 三档渲染。
// 数据写 stdout；Hint（下一步命令）、警告与错误一律写 stderr，保证 stdout 可被管道与
// 脚本直接解析。
//
// 三种格式：
//   - human：人类可读的文本或对齐表格（默认）；
//   - json：机器可读 JSON；
//   - quiet：每行一个 id，便于 `| xargs` 之类串联。
//
// 格式来源优先级：命令上的 --json / -q > 全局 --format > human。
package output

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
)

// Format 是渲染格式。
type Format string

const (
	// Human 是人类可读文本，默认档。
	Human Format = "human"
	// JSON 是机器可读 JSON。
	JSON Format = "json"
	// Quiet 是每行一个 id 的紧凑输出。
	Quiet Format = "quiet"
)

// ParseFormat 解析 --format 的取值；text / agent 归入 Human 档。
func ParseFormat(value string) (Format, bool) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "human", "text", "agent":
		return Human, true
	case "json":
		return JSON, true
	case "quiet", "q":
		return Quiet, true
	}
	return Human, false
}

var (
	globalMu     sync.RWMutex
	globalFormat = Human
)

// SetGlobal 设置全局 --format；由 cli.Run 在分发子命令前调用。
func SetGlobal(format Format) {
	globalMu.Lock()
	globalFormat = format
	globalMu.Unlock()
}

// Global 返回全局 --format，未设置时为 Human。
func Global() Format {
	globalMu.RLock()
	defer globalMu.RUnlock()
	return globalFormat
}

// Flags 是一次调用里显式给出的输出选项。
type Flags struct {
	JSON  bool
	Quiet bool
}

// Effective 决定最终渲染格式：显式 --json / -q 优先，其次全局 --format。
func (f Flags) Effective() Format {
	if f.Quiet {
		return Quiet
	}
	if f.JSON {
		return JSON
	}
	return Global()
}

// Split 从子命令 argv 里取出输出选项（--json、-q/--quiet、--format <v>），返回剩余参数与选项。
// 取值无法识别的 --format 原样留在 rest 里，交给各命令的用法检查报错。
func Split(args []string) ([]string, Flags) {
	rest := make([]string, 0, len(args))
	flags := Flags{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--json":
			flags.JSON = true
		case arg == "-q" || arg == "--quiet":
			flags.Quiet = true
		case arg == "--format" && i+1 < len(args):
			if !applyFormat(&flags, args[i+1]) {
				rest = append(rest, arg)
				continue
			}
			i++
		case strings.HasPrefix(arg, "--format="):
			if !applyFormat(&flags, strings.TrimPrefix(arg, "--format=")) {
				rest = append(rest, arg)
			}
		default:
			rest = append(rest, arg)
		}
	}
	return rest, flags
}

func applyFormat(flags *Flags, value string) bool {
	format, ok := ParseFormat(value)
	if !ok {
		return false
	}
	switch format {
	case JSON:
		flags.JSON = true
	case Quiet:
		flags.Quiet = true
	}
	return true
}

// WriteJSON 把 value 以两空格缩进写到 w 并在末尾换行。
func WriteJSON(w io.Writer, value any) error {
	encoded, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, string(encoded))
	return err
}

// WriteLines 每行输出一个值（quiet 与逐行文本共用）。
func WriteLines(w io.Writer, values []string) {
	for _, value := range values {
		_, _ = fmt.Fprintln(w, value)
	}
}

// WriteTable 按列宽对齐输出表头与数据行；没有数据行时只输出表头。
func WriteTable(w io.Writer, headers []string, rows [][]string) {
	widths := make([]int, len(headers))
	for i, header := range headers {
		widths[i] = len(header)
	}
	for _, row := range rows {
		for i, cell := range row {
			if i < len(widths) && len(cell) > widths[i] {
				widths[i] = len(cell)
			}
		}
	}
	writeRow := func(cells []string) {
		parts := make([]string, len(headers))
		for i := range headers {
			cell := ""
			if i < len(cells) {
				cell = cells[i]
			}
			if i == len(headers)-1 {
				parts[i] = cell
			} else {
				parts[i] = cell + strings.Repeat(" ", widths[i]-len(cell))
			}
		}
		_, _ = fmt.Fprintln(w, strings.TrimRight(strings.Join(parts, "  "), " "))
	}
	writeRow(headers)
	for _, row := range rows {
		writeRow(row)
	}
}

// Hintf 向 stderr 写一条可复制的下一步提示。
func Hintf(w io.Writer, format string, args ...any) {
	_, _ = fmt.Fprintf(w, "Hint: "+format+"\n", args...)
}

// ErrorHint 向 stderr 写一条带修复命令的错误：Error: <问题>. Run `<命令>`.
func ErrorHint(w io.Writer, problem, fix string) {
	if strings.TrimSpace(fix) == "" {
		_, _ = fmt.Fprintf(w, "Error: %s.\n", strings.TrimSuffix(strings.TrimSpace(problem), "."))
		return
	}
	_, _ = fmt.Fprintf(w, "Error: %s. Run `%s`.\n", strings.TrimSuffix(strings.TrimSpace(problem), "."), fix)
}
