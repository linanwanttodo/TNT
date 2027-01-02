// 核心日志器：级别可由 TNT_LOG_LEVEL 调整（默认 info），同时写文件与 stderr。
// 文件日志尽力而为：目录只读或不可用不能让只负责打日志的进程崩溃。
// 文件按 10MB × 5 轮转，避免 core.log 随安装寿命无限增长。
//
// 来源：core/util/Logger.ts
package util

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type logLevel int

const (
	logLevelError logLevel = iota
	logLevelWarn
	logLevelInfo
	logLevelDebug
)

// resolveLogLevel 读取 TNT_LOG_LEVEL；未知值回退 info。
func resolveLogLevel() logLevel {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("TNT_LOG_LEVEL"))) {
	case "error":
		return logLevelError
	case "warn":
		return logLevelWarn
	case "debug":
		return logLevelDebug
	default:
		return logLevelInfo
	}
}

func levelName(level logLevel) string {
	switch level {
	case logLevelError:
		return "error"
	case logLevelWarn:
		return "warn"
	case logLevelDebug:
		return "debug"
	default:
		return "info"
	}
}

const (
	logFileMaxBytes = 10 * 1024 * 1024
	logFileMaxFiles = 5
)

// CoreLogger 是核心日志器；方法兼容 key/value 形式的扩展字段。
type CoreLogger struct {
	mu       sync.Mutex
	level    logLevel
	filePath string
	out      *os.File
	written  int64
}

var (
	loggerOnce sync.Once
	loggerInst *CoreLogger
)

// GetLogger 返回进程级日志器单例（TS 导出的 Logger）。
func GetLogger() *CoreLogger {
	loggerOnce.Do(func() {
		loggerInst = &CoreLogger{
			level:    resolveLogLevel(),
			filePath: inlineCoreLogsPath(),
			// 用 stderr，避免污染二进制里作为 IPC 的 stdout。
			out: os.Stderr,
		}
	})
	return loggerInst
}

// Logger 是 TS 导出的默认实例（Go 里类型叫 CoreLogger，避免与变量同名）。
var Logger = GetLogger()

// Log 等价于 info 级别。
func (l *CoreLogger) Log(message string, args ...any) { l.write(logLevelInfo, message, args) }

// Debug 写 debug 级别日志。
func (l *CoreLogger) Debug(message string, args ...any) { l.write(logLevelDebug, message, args) }

// Info 写 info 级别日志。
func (l *CoreLogger) Info(message string, args ...any) { l.write(logLevelInfo, message, args) }

// Warn 写 warn 级别日志。
func (l *CoreLogger) Warn(message string, args ...any) { l.write(logLevelWarn, message, args) }

// Error 写 error 级别日志；参数可为 error、string 或未知值。
func (l *CoreLogger) Error(err any, args ...any) {
	message := "An unknown error occurred"
	switch value := err.(type) {
	case error:
		message = value.Error()
	case string:
		message = value
	}
	l.write(logLevelError, message, args)
}

// metaFromArgs 把 key/value 扩展字段整理为 map；单个 map 参数直接采用。
func metaFromArgs(args []any) map[string]any {
	if len(args) == 0 {
		return nil
	}
	if len(args) == 1 {
		if meta, ok := args[0].(map[string]any); ok {
			return meta
		}
	}
	meta := make(map[string]any)
	for i := 0; i+1 < len(args); i += 2 {
		key := fmt.Sprint(args[i])
		meta[key] = args[i+1]
	}
	return meta
}

func (l *CoreLogger) write(level logLevel, message string, args []any) {
	if level > l.level {
		return
	}
	line := "[@tnt] " + levelName(level) + ": " + message
	if meta := metaFromArgs(args); len(meta) > 0 {
		if encoded, err := json.Marshal(meta); err == nil {
			line += " " + string(encoded)
		}
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	// 控制台只输出警告与错误；info/debug 留在日志文件，避免污染无头运行的 stderr。
	if l.out != nil && level <= logLevelWarn {
		fmt.Fprintln(l.out, line)
	}
	l.writeFileLocked(line + "\n")
}

// writeFileLocked 追加到 core.log；超过上限时轮转（.1..4 后移，丢弃最旧）。
func (l *CoreLogger) writeFileLocked(line string) {
	if l.filePath == "" {
		return
	}
	// 进程启动时文件可能已有内容：用实际大小作为起点，否则会先写满再轮转，超过上限近一倍。
	if l.written == 0 {
		if info, err := os.Stat(l.filePath); err == nil {
			l.written = info.Size()
		}
	}
	if l.written+int64(len(line)) > logFileMaxBytes {
		l.rotateLocked()
	}
	file, err := os.OpenFile(l.filePath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	defer file.Close()
	written, err := file.WriteString(line)
	if err == nil {
		l.written += int64(written)
	}
}

// shortcut: 轮转命名简化为 core.log.1..5，winston 用 core1.log..core5.log；
// 需要与旧日志文件名完全一致时再对齐。
func (l *CoreLogger) rotateLocked() {
	for i := logFileMaxFiles - 1; i >= 1; i-- {
		from := fmt.Sprintf("%s.%d", l.filePath, i)
		to := fmt.Sprintf("%s.%d", l.filePath, i+1)
		if i == logFileMaxFiles-1 {
			_ = os.Remove(from)
			continue
		}
		_ = os.Rename(from, to)
	}
	_ = os.Rename(l.filePath, l.filePath+".1")
	l.written = 0
}

// inlineCoreLogsPath 是 paths.getCoreLogsPath 的内联版本。
// shortcut: 待 batch 02.3 的 paths.go 落盘后改为调用 GetCoreLogsPath()。
func inlineCoreLogsPath() string {
	dir := filepath.Join(inlineGlobalDir(), "logs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return ""
	}
	return filepath.Join(dir, "core.log")
}
