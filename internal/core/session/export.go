// 会话导出与导入：单个会话序列化为带版本号的 JSON 文档，可选脱敏；
// 导入总是生成新会话 id，不覆盖本地已有会话。
package session

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

const sessionExportFormatVersion = 1

// SessionExport 是会话导出/导入的 JSON 文档。
type SessionExport struct {
	FormatVersion      int                    `json:"formatVersion"`
	ExportedAt         string                 `json:"exportedAt"`
	SessionID          string                 `json:"sessionId"`
	Title              string                 `json:"title"`
	WorkspaceDirectory string                 `json:"workspaceDirectory,omitempty"`
	DateCreated        string                 `json:"dateCreated,omitempty"`
	UpdatedAt          string                 `json:"updatedAt,omitempty"`
	Sanitized          bool                   `json:"sanitized,omitempty"`
	History            []core.ChatHistoryItem `json:"history"`
}

// ExportSessionOptions 是导出选项。
type ExportSessionOptions struct {
	Sanitize bool
}

// ImportSessionOptions 是导入选项。
type ImportSessionOptions struct {
	SessionID          string
	WorkspaceDirectory *string
}

const redactedPlaceholder = "[REDACTED]"

var (
	pemPrivateKeyPattern  = regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?-----END [A-Z ]*PRIVATE KEY-----`)
	bearerTokenPattern    = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]{8,}`)
	knownSecretPrefixes   = regexp.MustCompile(`\b(?:sk|pk|rk)-[A-Za-z0-9_-]{16,}\b|\b(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{20,}\b|\bgithub_pat_[A-Za-z0-9_]{20,}\b|\bxox[baprs]-[A-Za-z0-9-]{10,}\b|\bAKIA[0-9A-Z]{16}\b|\bAIza[0-9A-Za-z_-]{20,}\b`)
	keyValueSecretPattern = regexp.MustCompile(`(?i)(api[_-]?key|access[_-]?token|auth[_-]?token|refresh[_-]?token|secret|password|passwd|authorization)(["']?\s*[:=]\s*)("[^"]*"|'[^']*'|[^\s,;}\]]+)`)
)

// sanitizeText 把常见凭据替换为占位符，用于避免导出文件泄露密钥。
func sanitizeText(text string) string {
	if text == "" {
		return text
	}
	text = pemPrivateKeyPattern.ReplaceAllString(text, redactedPlaceholder)
	text = bearerTokenPattern.ReplaceAllString(text, "Bearer "+redactedPlaceholder)
	text = knownSecretPrefixes.ReplaceAllString(text, redactedPlaceholder)
	return keyValueSecretPattern.ReplaceAllStringFunc(text, func(match string) string {
		parts := keyValueSecretPattern.FindStringSubmatch(match)
		if parts == nil || strings.EqualFold(strings.Trim(parts[3], `"'`), "Bearer") || strings.HasPrefix(parts[3], "[REDACTED") {
			return match
		}
		return parts[1] + parts[2] + redactedPlaceholder
	})
}

// sanitizeJSONValue 递归脱敏 JSON 值里的所有字符串。
func sanitizeJSONValue(value any) any {
	switch typed := value.(type) {
	case string:
		return sanitizeText(typed)
	case []any:
		for i := range typed {
			typed[i] = sanitizeJSONValue(typed[i])
		}
		return typed
	case map[string]any:
		for key, item := range typed {
			typed[key] = sanitizeJSONValue(item)
		}
		return typed
	}
	return value
}

// sanitize 脱敏整份导出文档，并清空工作区路径。
func (e *SessionExport) sanitize() error {
	encoded, err := json.Marshal(e)
	if err != nil {
		return err
	}
	var raw any
	if err := json.Unmarshal(encoded, &raw); err != nil {
		return err
	}
	cleaned, err := json.Marshal(sanitizeJSONValue(raw))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(cleaned, e); err != nil {
		return err
	}
	e.Sanitized = true
	e.WorkspaceDirectory = ""
	return nil
}

// ExportSession 导出单个会话为 JSON 文档。
func ExportSession(sessionID string, options ExportSessionOptions) (*SessionExport, error) {
	if err := AssertSessionID(sessionID); err != nil {
		return nil, err
	}
	loaded := SessionStoreSingleton.Load(sessionID)
	if loaded == nil {
		return nil, &SessionStoreError{Code: StoreErrNotFound, Message: i18n.T("sessionCore.exportNotFound", map[string]any{"session": sessionID})}
	}
	history := loaded.Session.History
	if history == nil {
		history = []core.ChatHistoryItem{}
	}
	doc := &SessionExport{
		FormatVersion:      sessionExportFormatVersion,
		ExportedAt:         time.Now().UTC().Format(time.RFC3339Nano),
		SessionID:          sessionID,
		Title:              loaded.Session.Title,
		WorkspaceDirectory: loaded.Session.WorkspaceDirectory,
		DateCreated:        loaded.Meta.DateCreated,
		UpdatedAt:          loaded.Meta.UpdatedAt,
		History:            history,
	}
	if options.Sanitize {
		if err := doc.sanitize(); err != nil {
			return nil, err
		}
	}
	return doc, nil
}

// EncodeSessionExport 把导出文档编码成缩进 JSON。
func EncodeSessionExport(doc *SessionExport) ([]byte, error) {
	encoded, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(encoded, '\n'), nil
}

// ImportSessionJSON 从导出 JSON 恢复一个本地会话，返回新会话的元数据。
func ImportSessionJSON(data []byte, options ImportSessionOptions) (*SessionMeta, error) {
	var doc SessionExport
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, &SessionStoreError{Code: StoreErrCorrupt, Message: i18n.T("sessionCore.exportInvalid", map[string]any{"message": err.Error()})}
	}
	if doc.FormatVersion != sessionExportFormatVersion {
		return nil, &SessionStoreError{Code: StoreErrCorrupt, Message: i18n.T("sessionCore.exportUnsupportedVersion", map[string]any{"version": doc.FormatVersion})}
	}
	sessionID := options.SessionID
	if sessionID == "" && doc.SessionID != "" && AssertSessionID(doc.SessionID) == nil && SessionStoreSingleton.Load(doc.SessionID) == nil {
		sessionID = doc.SessionID
	}
	if sessionID == "" {
		sessionID = uuid.NewString()
	}
	if err := AssertSessionID(sessionID); err != nil {
		return nil, err
	}
	if SessionStoreSingleton.Load(sessionID) != nil {
		return nil, &SessionStoreError{Code: StoreErrConflict, Message: i18n.T("sessionCore.exportExists", map[string]any{"session": sessionID})}
	}
	workspace := doc.WorkspaceDirectory
	if options.WorkspaceDirectory != nil {
		workspace = *options.WorkspaceDirectory
	}
	if workspace == "" {
		workspace, _ = os.Getwd()
	}
	title := doc.Title
	if title == "" {
		title = config.DefaultSessionTitle
	}
	session := core.Session{
		SessionID:          sessionID,
		Title:              title,
		WorkspaceDirectory: workspace,
		History:            doc.History,
	}
	if err := SessionStoreSingleton.EnsureSession(session, EnsureSessionOptions{Source: SourceImport, PersistEmpty: true}); err != nil {
		return nil, err
	}
	meta := SessionStoreSingleton.GetMeta(sessionID)
	if meta == nil {
		return nil, &SessionStoreError{Code: StoreErrCorrupt, Message: i18n.T("sessionCore.exportReadBack", map[string]any{"session": sessionID})}
	}
	return meta, nil
}
