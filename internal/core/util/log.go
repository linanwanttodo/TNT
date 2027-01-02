// 会话日志（`~/.tnt/logs/tnt.log`）：带凭据脱敏的文件日志，
// headless 失败时额外在 stderr 打印彩色错误行。
//
// 这是 CLI 与 IDE 宿主共享的日志；core/util/Logger.ts 是更早的日志器，写 `core.log`，
// 两者刻意保持独立文件与格式，避免改变现有安装的日志内容。
//
// 来源：core/util/log.ts
package util

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"time"
)

var sessionLogID = randomSessionID()

func randomSessionID() string {
	buf := make([]byte, 4)
	if _, err := rand.Read(buf); err != nil {
		return "00000000"
	}
	return hex.EncodeToString(buf)
}

// getSessionLogDir 返回日志目录并确保存在。
func getSessionLogDir() string {
	logDir := filepath.Join(Env.ContinueHome(), "logs")
	_ = os.MkdirAll(logDir, 0o755)
	return logDir
}

// GetSessionLogFilePath 返回当前会话日志文件路径。
func GetSessionLogFilePath() string {
	return filepath.Join(getSessionLogDir(), "tnt.log")
}

var sensitiveLogKeyPattern = regexp.MustCompile(`(?i)(?:api[_-]?key|authorization|auth[_-]?token|access[_-]?token|refresh[_-]?token|session[_-]?token|[_-]?token(?:$|[_-])|secret|password|passwd|cookie|credential|private[_-]?key)`)

// IsSensitiveLogKey 报告元数据键是否表示不得写入日志的凭据。
func IsSensitiveLogKey(key string) bool {
	return sensitiveLogKeyPattern.MatchString(key)
}

var bearerPattern = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]{8,}`)
var basicTokenPrefixPattern = regexp.MustCompile(`\b(Basic|Token)[ \t]+`)
var basicTokenTokenPattern = regexp.MustCompile(`^[A-Za-z0-9._~+/=-]{12,}`)
var skKeyPattern = regexp.MustCompile(`\b(?:sk|rk|pk)-[A-Za-z0-9_-]{8,}\b`)
var githubTokenPattern = regexp.MustCompile(`\b(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{20,}\b`)
var awsKeyPattern = regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`)
var jwtPattern = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\b`)
var querySecretPattern = regexp.MustCompile(`(?i)([?&](?:api[_-]?key|key|token|access_token|secret)=)[^&\s"'#]+`)

// RedactSensitiveText 遮盖凭据形态的文本，保留普通日志内容可读。
func RedactSensitiveText(value string) string {
	redacted := value
	redacted = bearerPattern.ReplaceAllString(redacted, "Bearer [REDACTED]")
	redacted = redactBasicOrToken(redacted)
	redacted = skKeyPattern.ReplaceAllString(redacted, "[REDACTED]")
	redacted = githubTokenPattern.ReplaceAllString(redacted, "[REDACTED]")
	redacted = awsKeyPattern.ReplaceAllString(redacted, "[REDACTED]")
	redacted = jwtPattern.ReplaceAllString(redacted, "[REDACTED]")
	redacted = querySecretPattern.ReplaceAllString(redacted, "$1[REDACTED]")
	return redacted
}

// redactBasicOrToken 手动实现带前瞻条件的 Basic/Token 密钥遮盖
// （RE2 不支持 lookahead）：token 至少要有一个数字或 +/= 字符才视为密钥。
func redactBasicOrToken(value string) string {
	matches := basicTokenPrefixPattern.FindAllStringIndex(value, -1)
	if len(matches) == 0 {
		return value
	}
	var b strings.Builder
	cursor := 0
	for _, match := range matches {
		prefixEnd := match[1]
		rest := value[prefixEnd:]
		tokenMatch := basicTokenTokenPattern.FindString(rest)
		if tokenMatch == "" {
			continue
		}
		hasMarker := strings.ContainsAny(tokenMatch, "+/=") || strings.ContainsAny(tokenMatch, "0123456789")
		if !hasMarker {
			continue
		}
		b.WriteString(value[cursor:match[0]])
		b.WriteString(value[match[0]:prefixEnd])
		b.WriteString("[REDACTED]")
		cursor = prefixEnd + len(tokenMatch)
	}
	b.WriteString(value[cursor:])
	return b.String()
}

// RedactSensitiveValue 深拷贝任意日志值，并遮盖敏感键和凭据文本。
func RedactSensitiveValue(value any) any {
	return redactSensitiveValueSeen(value, map[uintptr]bool{})
}

func redactSensitiveValueSeen(value any, seen map[uintptr]bool) any {
	if text, ok := value.(string); ok {
		return RedactSensitiveText(text)
	}
	if value == nil {
		return nil
	}
	if err, ok := value.(error); ok {
		result := map[string]any{
			"name":    "Error",
			"message": RedactSensitiveText(err.Error()),
		}
		if unwrapped := unwrapError(err); unwrapped != nil {
			result["cause"] = redactSensitiveValueSeen(unwrapped, seen)
		}
		return result
	}

	rv := reflect.ValueOf(value)
	switch rv.Kind() {
	case reflect.Map:
		if rv.IsNil() {
			return nil
		}
		ptr := rv.Pointer()
		if seen[ptr] {
			return "[Circular]"
		}
		seen[ptr] = true
		result := make(map[string]any, rv.Len())
		iter := rv.MapRange()
		for iter.Next() {
			key := fmt.Sprint(iter.Key().Interface())
			entry := iter.Value().Interface()
			if IsSensitiveLogKey(key) {
				result[key] = "[REDACTED]"
			} else {
				result[key] = redactSensitiveValueSeen(entry, seen)
			}
		}
		return result
	case reflect.Slice, reflect.Array:
		if rv.Kind() == reflect.Slice && rv.IsNil() {
			return nil
		}
		if rv.Kind() == reflect.Slice {
			ptr := rv.Pointer()
			if ptr != 0 && seen[ptr] {
				return "[Circular]"
			}
			if ptr != 0 {
				seen[ptr] = true
			}
		}
		result := make([]any, rv.Len())
		for i := 0; i < rv.Len(); i++ {
			result[i] = redactSensitiveValueSeen(rv.Index(i).Interface(), seen)
		}
		return result
	case reflect.Func:
		return "[Function]"
	default:
		return value
	}
}

func unwrapError(err error) error {
	type causer interface{ Unwrap() error }
	if wrapped, ok := err.(causer); ok {
		return wrapped.Unwrap()
	}
	return nil
}

// sanitizeMetadataValue 用于 JSON 元数据序列化：敏感键、错误、循环引用与函数都转成可读形式。
func sanitizeMetadataValue(value any, seen map[uintptr]bool) any {
	if value == nil {
		return nil
	}
	if err, ok := value.(error); ok {
		result := map[string]any{
			"name":    "Error",
			"message": RedactSensitiveText(err.Error()),
		}
		if unwrapped := unwrapError(err); unwrapped != nil {
			result["cause"] = sanitizeMetadataValue(unwrapped, seen)
		}
		return result
	}
	if text, ok := value.(string); ok {
		return RedactSensitiveText(text)
	}
	rv := reflect.ValueOf(value)
	switch rv.Kind() {
	case reflect.Map:
		if rv.IsNil() {
			return map[string]any{}
		}
		ptr := rv.Pointer()
		if seen[ptr] {
			return "[Circular]"
		}
		seen[ptr] = true
		result := make(map[string]any, rv.Len())
		iter := rv.MapRange()
		for iter.Next() {
			key := fmt.Sprint(iter.Key().Interface())
			if IsSensitiveLogKey(key) {
				result[key] = "[REDACTED]"
				continue
			}
			result[key] = sanitizeMetadataValue(iter.Value().Interface(), seen)
		}
		return result
	case reflect.Slice, reflect.Array:
		if rv.Kind() == reflect.Slice && rv.IsNil() {
			return nil
		}
		if rv.Kind() == reflect.Slice {
			ptr := rv.Pointer()
			if ptr != 0 && seen[ptr] {
				return "[Circular]"
			}
			if ptr != 0 {
				seen[ptr] = true
			}
		}
		result := make([]any, rv.Len())
		for i := 0; i < rv.Len(); i++ {
			result[i] = sanitizeMetadataValue(rv.Index(i).Interface(), seen)
		}
		return result
	case reflect.Func:
		return "[Function]"
	default:
		return value
	}
}

func formatSessionLogLine(level, message string, meta map[string]any, stack string) string {
	timestamp := time.Now().Format("2006-01-02 15:04:05.000")
	line := fmt.Sprintf("%s [%s] [%s]: %s", timestamp, sessionLogID, level, RedactSensitiveText(message))
	if len(meta) > 0 {
		sanitized := make(map[string]any, len(meta))
		seen := map[uintptr]bool{}
		for key, value := range meta {
			if IsSensitiveLogKey(key) {
				sanitized[key] = "[REDACTED]"
				continue
			}
			sanitized[key] = sanitizeMetadataValue(value, seen)
		}
		if len(sanitized) > 0 {
			if encoded, err := json.Marshal(sanitized); err == nil {
				line += " " + string(encoded)
			} else {
				line += fmt.Sprintf(" [Failed to stringify metadata: %s]", RedactSensitiveText(err.Error()))
			}
		}
	}
	if stack != "" {
		line += "\n" + RedactSensitiveText(stack)
	}
	return line
}

// SessionLogLevels 是日志器接受的级别名（从高到低）。
var SessionLogLevels = []string{"error", "warn", "info", "debug", "silly"}

// ResolveLogLevel 把配置的级别名映射为日志器接受的级别；
// 未知值返回 ("", false)，拼写错误不会抬高日志量。
func ResolveLogLevel(value string) (string, bool) {
	requested := strings.ToLower(strings.TrimSpace(value))
	for _, level := range SessionLogLevels {
		if level == requested {
			return level, true
		}
	}
	return "", false
}

func sessionLogLevelRank(level string) int {
	switch level {
	case "error":
		return 0
	case "warn":
		return 1
	case "info":
		return 2
	case "debug":
		return 3
	case "silly":
		return 4
	default:
		return 2
	}
}

// ClosableTransport 对应 TS 的 ClosableTransport：Close 完成后调用 done。
type ClosableTransport struct {
	Close func(done func())
}

// SessionLogger 是会话日志器。
type SessionLogger struct {
	mu         sync.Mutex
	level      string
	transports []ClosableTransport
	closed     bool
}

// NewSessionLogger 创建日志器并应用 TNT_LOG_LEVEL。
func NewSessionLogger() *SessionLogger {
	logger := &SessionLogger{level: "info"}
	logger.transports = []ClosableTransport{{
		Close: func(done func()) { done() },
	}}
	logger.ApplyConfiguredLogLevel()
	return logger
}

// ApplyConfiguredLogLevel 应用 TNT_LOG_LEVEL 指定的级别。
func (l *SessionLogger) ApplyConfiguredLogLevel() {
	requested, _ := os.LookupEnv("TNT_LOG_LEVEL")
	if level, ok := ResolveLogLevel(requested); ok {
		l.SetLevel(level)
	}
}

// SetLevel 设置日志级别。
func (l *SessionLogger) SetLevel(level string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.level = level
}

// GetLogPath 返回日志文件路径（确保目录存在）。
func (l *SessionLogger) GetLogPath() string {
	return GetSessionLogFilePath()
}

// GetSessionID 返回本进程的会话日志 id。
func (l *SessionLogger) GetSessionID() string {
	return sessionLogID
}

func (l *SessionLogger) logAt(level, message string, meta map[string]any, stack string) {
	l.mu.Lock()
	if sessionLogLevelRank(level) > sessionLogLevelRank(l.level) {
		l.mu.Unlock()
		return
	}
	closed := l.closed
	l.mu.Unlock()
	if closed {
		return
	}

	line := formatSessionLogLine(level, message, meta, stack)
	l.appendLine(line)
}

var sessionLogWriteMu sync.Mutex

func (l *SessionLogger) appendLine(line string) {
	path := GetSessionLogFilePath()
	// 多个 goroutine 同时打日志时串行化检查与轮转，避免边写边改名丢行。
	sessionLogWriteMu.Lock()
	defer sessionLogWriteMu.Unlock()
	info, err := os.Stat(path)
	if err == nil && info.Size()+int64(len(line)+1) > 10*1024*1024 {
		rotateSessionLog(path)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	defer file.Close()
	_, _ = file.WriteString(line + "\n")
}

func rotateSessionLog(path string) {
	// 保留 5 个文件：tnt.log.1 .. tnt.log.4。
	for i := 3; i >= 1; i-- {
		_ = os.Rename(fmt.Sprintf("%s.%d", path, i), fmt.Sprintf("%s.%d", path, i+1))
	}
	_ = os.Rename(path, path+".1")
}

// Debug 写 debug 级别日志。
func (l *SessionLogger) Debug(message string, meta ...map[string]any) {
	l.logAt("debug", message, firstMeta(meta), "")
}

// Info 写 info 级别日志。
func (l *SessionLogger) Info(message string, meta ...map[string]any) {
	l.logAt("info", message, firstMeta(meta), "")
}

// Warn 写 warn 级别日志。
func (l *SessionLogger) Warn(message string, meta ...map[string]any) {
	l.logAt("warn", message, firstMeta(meta), "")
}

// Error 写 error 级别日志；headless 模式下还会在 stderr 输出红色错误行。
func (l *SessionLogger) Error(message string, err any, meta ...map[string]any) {
	merged := map[string]any{}
	for key, value := range firstMeta(meta) {
		merged[key] = value
	}
	stack := ""
	if err != nil {
		if typed, ok := err.(error); ok {
			merged["error"] = typed.Error()
		} else {
			merged["error"] = err
		}
	}
	l.logAt("error", message, merged, stack)

	if isHeadlessModeEnabled() {
		if err != nil {
			if typed, ok := err.(error); ok {
				fmt.Fprintln(os.Stderr, "\x1b[31m"+message+": "+typed.Error()+"\x1b[0m")
			} else {
				fmt.Fprintln(os.Stderr, "\x1b[31m"+message+": "+fmt.Sprint(err)+"\x1b[0m")
			}
		} else {
			fmt.Fprintln(os.Stderr, "\x1b[31m"+message+"\x1b[0m")
		}
	}
}

func firstMeta(meta []map[string]any) map[string]any {
	if len(meta) == 0 {
		return nil
	}
	return meta[0]
}

// Flush 等待已写入的行落到日志文件。
func (l *SessionLogger) Flush(timeoutMs ...int) {
	l.mu.Lock()
	transports := append([]ClosableTransport(nil), l.transports...)
	l.mu.Unlock()
	FlushTransports(transports, timeoutMs...)
}

// Close 排空日志文件并把传输器从日志器上摘掉；之后的新日志不会重新打开文件。
func (l *SessionLogger) Close(timeoutMs ...int) {
	l.mu.Lock()
	transports := append([]ClosableTransport(nil), l.transports...)
	l.transports = nil
	l.closed = true
	l.mu.Unlock()
	FlushTransports(transports, timeoutMs...)
}

// ConfigureHeadlessMode 设置 headless 模式并检测无 TTY 环境。
func (l *SessionLogger) ConfigureHeadlessMode(headless bool) {
	setHeadlessMode(headless)
}

// FlushTransports 逐个关闭传输器；传输器不报告完成或关闭抛错时也会在超时后返回。
func FlushTransports(transports []ClosableTransport, timeoutMs ...int) {
	timeout := 1000
	if len(timeoutMs) > 0 {
		timeout = timeoutMs[0]
	}
	var wg sync.WaitGroup
	for _, transport := range transports {
		if transport.Close == nil {
			continue
		}
		wg.Add(1)
		go func(t ClosableTransport) {
			defer wg.Done()
			flushOneTransport(t, time.Duration(timeout)*time.Millisecond)
		}(transport)
	}
	wg.Wait()
}

func flushOneTransport(transport ClosableTransport, timeout time.Duration) {
	done := make(chan struct{}, 1)
	var once sync.Once
	callback := func() {
		once.Do(func() { done <- struct{}{} })
	}
	go func() {
		defer func() {
			if recover() != nil {
				callback()
			}
		}()
		transport.Close(callback)
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
	}
}

var (
	headlessMu           sync.Mutex
	isHeadlessMode       bool
	isTTYlessEnvironment bool
)

func setHeadlessMode(headless bool) {
	headlessMu.Lock()
	defer headlessMu.Unlock()
	isHeadlessMode = headless
	isTTYlessEnvironment = !isTerminal(os.Stdin) && !isTerminal(os.Stdout) && !isTerminal(os.Stderr)
}

func isHeadlessModeEnabled() bool {
	headlessMu.Lock()
	defer headlessMu.Unlock()
	return isHeadlessMode
}

// isTerminal 用字符设备判定是否 TTY，避免引入额外依赖。
func isTerminal(file *os.File) bool {
	info, err := file.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

// SessionLog 是进程级会话日志器（TS 导出的 `logger`；避免与 Logger.go 的 Logger 重名）。
var SessionLog = NewSessionLogger()

// SetSessionLogLevel 设置进程级日志器级别。
func SetSessionLogLevel(level string) { SessionLog.SetLevel(level) }

// FlushLogs 等待进程级日志器落盘。
func FlushLogs(timeoutMs ...int) { SessionLog.Flush(timeoutMs...) }

// CloseLogs 排空并摘掉进程级日志器传输器（删除日志目录前调用）。
func CloseLogs(timeoutMs ...int) { SessionLog.Close(timeoutMs...) }
