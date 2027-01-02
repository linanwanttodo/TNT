// 超大工具结果落盘：内联预算以内的结果原样返回，超限时把完整结果存到会话的
// tool-results 目录，并给模型一个头部/关键行/尾部摘录加文件路径，保证仍可读取。
//
// 来源：core/stream/toolResultStorage.ts
package stream

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/compaction"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// DEFAULT_MAX_INLINE_CHARS 是工具结果内联进对话的默认字符上限。
const DEFAULT_MAX_INLINE_CHARS = 25_000

// PREVIEW_CHARS 是落盘后内联预览的字符上限。
const PREVIEW_CHARS = 2_000

// STORED_RESULT_PREFIX 是落盘结果文件的文件名前缀（清理逻辑据此识别自有文件）。
const STORED_RESULT_PREFIX = "result-"

// TOOL_RESULT_URI_SCHEME 是工具结果缓存的 URI 前缀。
const TOOL_RESULT_URI_SCHEME = "tnt-result://"

// MaxInlineToolResultChars 返回内联结果字符上限，随上下文窗口缩放并可由环境变量覆盖。
func MaxInlineToolResultChars(contextWindow *int) int {
	return util.EnvOrScaledOutputChars(os.Getenv("TNT_MAX_TOOL_RESULT_CHARS"), DEFAULT_MAX_INLINE_CHARS, contextWindow)
}

// InlineLimitForTool 返回某工具的内联字符上限：绝对上限、工具自身上限与按类别的窗口预算取较小值。
func InlineLimitForTool(toolName string, contextWindow *int) int {
	limit := min(MaxInlineToolResultChars(contextWindow), tools.MaxResultSizeCharsForTool(toolName))
	if contextWindow == nil || *contextWindow <= 0 {
		return limit
	}
	return min(limit, compaction.ResultBudgetForTool(toolName, float64(*contextWindow), nil))
}

var unsafeResultFileName = regexp.MustCompile(`[^A-Za-z0-9._-]`)

func safeResultFileName(callID string) string {
	cleaned := unsafeResultFileName.ReplaceAllString(callID, "_")
	if len(cleaned) > 64 {
		cleaned = cleaned[:64]
	}
	if cleaned == "" {
		return "result"
	}
	return cleaned
}

// 会话与工具结果缓存的接线点（batch 14 的 session / batch 11 的 toolResultCache 落盘后注入）。
var (
	// CurrentSessionIDHook 返回当前会话 id；空字符串表示不在会话中。
	CurrentSessionIDHook = func() string { return "" }
	// ToolResultsDirHook 返回某会话的 tool-results 目录（必要时创建）。
	ToolResultsDirHook = func(sessionID string) string {
		dir := filepath.Join(util.GetSessionsFolderPath(), sessionID, "tool-results")
		_ = os.MkdirAll(dir, 0o700)
		return dir
	}
	// StoreToolResultHook 尝试把结果存入会话工具结果缓存，返回存储 id 与路径。
	StoreToolResultHook func(sessionID, toolName, content, id, callID string) (storedID string, storedPath string, ok bool)
)

// ToolResultURI 返回工具结果 id 的 URI 引用。
func ToolResultURI(id string) string {
	return tools.ToolResultURI(id)
}

// storeValidationResult 把结果存入会话工具结果缓存；未注入 hook 时直接使用 tools 包缓存的默认实现。
func storeToolResult(sessionID, toolName, content, id, callID string) (string, string, bool) {
	if StoreToolResultHook != nil {
		return StoreToolResultHook(sessionID, toolName, content, id, callID)
	}
	cache, err := tools.SessionToolResultCache(sessionID)
	if err != nil {
		return "", "", false
	}
	stored := cache.Store(tools.StoreToolResultOptions{
		ToolName: toolName,
		Content:  content,
		ID:       id,
		CallID:   callID,
	})
	if stored == nil {
		return "", "", false
	}
	return stored.ID, stored.Path, true
}

// SpillOversizedToolResultOptions 是落盘处理的入参。
type SpillOversizedToolResultOptions struct {
	ToolName      string
	CallID        string
	Content       string
	ContextWindow *int
}

// spillOutcome 是一次落盘处理的结果与其可重建元数据。
type spillOutcome struct {
	Text       string
	StoredID   string
	StoredPath string
	Spilled    bool
}

// SpillOversizedToolResult 超限则落盘并返回摘录 + 路径提示，未超限返回脱敏后的原文。
func SpillOversizedToolResult(options SpillOversizedToolResultOptions) string {
	limit := InlineLimitForTool(options.ToolName, options.ContextWindow)
	return spillToolResult(options, limit, false).Text
}

// SpillToolResultForced 无视单工具上限强制落盘，并返回 2KB 预览与路径提示；
// 用于单条消息总预算替换最旧的结果。
func SpillToolResultForced(options SpillOversizedToolResultOptions) spillOutcome {
	return spillToolResult(options, PREVIEW_CHARS, true)
}

func spillToolResult(options SpillOversizedToolResultOptions, limit int, force bool) spillOutcome {
	toolName := options.ToolName
	callID := options.CallID
	// 存储副本与内联摘录都会被模型读取，因此直接调用方也走同样脱敏。
	content := util.RedactToolResultForModel(options.Content, toolName)
	if !compaction.ToolResultCompressionEnabled() {
		return spillOutcome{Text: content}
	}
	if limit <= 0 {
		limit = PREVIEW_CHARS
	}
	if !force && stringUTF16Length(content) <= limit {
		return spillOutcome{Text: content}
	}

	storedPath := ""
	storedID := ""
	sessionID := CurrentSessionIDHook()
	if sessionID != "" {
		func() {
			defer func() {
				if recovered := recover(); recovered != nil {
					util.SessionLog.Warn("Could not store oversized tool result", map[string]any{
						"toolName": toolName,
						"error":    fmt.Sprintf("%v", recovered),
					})
				}
			}()
			resultID := safeResultFileName(callID)
			if id, path, ok := storeToolResult(sessionID, toolName, content, resultID, callID); ok {
				storedID = id
				storedPath = path
			}
			if storedPath == "" {
				// 缓存拒绝（超过字节上限或目录不可写）：退回同目录普通文件，保证输出仍可取。
				dir := ToolResultsDirHook(sessionID)
				candidate := filepath.Join(dir, STORED_RESULT_PREFIX+resultID+".txt")
				if err := os.WriteFile(candidate, []byte(content), 0o600); err != nil {
					util.SessionLog.Warn("Could not store oversized tool result", map[string]any{
						"toolName": toolName,
						"error":    err.Error(),
					})
					return
				}
				storedPath = candidate
			}
		}()
	} else {
		util.SessionLog.Warn("Could not store oversized tool result", map[string]any{
			"toolName": toolName,
			"error":    "No current session",
		})
	}

	// 没有可指向的文件时，摘录必须留在触发落盘的预算以内，否则"缩短"的结果反而更长。
	previewBudget := limit
	if storedPath != "" {
		previewBudget = min(PREVIEW_CHARS, limit)
	}
	preview := util.ExcerptToolOutput(content, previewBudget).Text
	var tail string
	if storedPath != "" {
		tail = fmt.Sprintf("Full output of %s (%s characters) saved to %s", toolName, formatIntWithCommas(stringUTF16Length(content)), storedPath)
		if storedID != "" {
			tail += fmt.Sprintf(" (tool-result id %s, recallable with Read %s)", storedID, ToolResultURI(storedID))
		}
		tail += ". Read or search that file for the part you need."
	} else {
		tail = fmt.Sprintf("%s returned %s characters and the excess could not be saved; only the excerpt above is available.", toolName, formatIntWithCommas(stringUTF16Length(content)))
	}
	return spillOutcome{Text: preview + "\n\n[... " + tail + "]", StoredID: storedID, StoredPath: storedPath, Spilled: true}
}

// formatIntWithCommas 模拟 JS Number.prototype.toLocaleString 的千分位输出。
func formatIntWithCommas(value int) string {
	raw := strconv.Itoa(value)
	sign := ""
	if strings.HasPrefix(raw, "-") {
		sign = "-"
		raw = raw[1:]
	}
	if len(raw) <= 3 {
		return sign + raw
	}
	var b strings.Builder
	b.WriteString(sign)
	head := len(raw) % 3
	if head > 0 {
		b.WriteString(raw[:head])
		if len(raw) > head {
			b.WriteString(",")
		}
	}
	for i := head; i < len(raw); i += 3 {
		b.WriteString(raw[i : i+3])
		if i+3 < len(raw) {
			b.WriteString(",")
		}
	}
	return b.String()
}
