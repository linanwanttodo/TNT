// 文件说明：提供基于 slog 的结构化 JSON 日志器，统一服务端日志输出格式。
package obs

import (
	"io"
	"log/slog"
	"os"
	"strings"
)

// NewLogger 创建输出 JSON 格式的结构化日志器。
// w 为 nil 时写入标准输出；level 支持 debug、info、warn、error（不区分大小写），未知值回退为 info。
func NewLogger(w io.Writer, level string) *slog.Logger {
	if w == nil {
		w = os.Stdout
	}
	// 使用 JSON Handler，保证每条日志为一行可被日志系统解析的 JSON。
	return slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{Level: parseLevel(level)}))
}

// parseLevel 将环境变量中的日志级别文本转换为 slog.Level。
func parseLevel(level string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
