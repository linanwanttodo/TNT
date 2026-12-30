// /export 与 /import 处理器：/export 选会话并写 JSON，`/export html [path]` 把当前
// 会话写成自包含页面；/import 读回导出的会话文件，ID 已存在时换新 ID 导入。
//
// 来源：extensions/cli/src/ui/commands/handlers/sessionTransfer.ts
package handlers

import (
	"encoding/json"
	"errors"
	"os"
	"strings"

	"github.com/google/uuid"

	"github.com/linanwanttodo/TNT/internal/cli/export"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/session"
)

const exportedSessionVersion = 1

// writeSessionHTMLLegacy 是测试缝：TS 测试 mock 了 htmlExport.writeSessionHtml。
var writeSessionHTMLLegacy = export.WriteSessionHtml

// readSessionTreeLegacy 是测试缝：TS 测试 mock 了 sessionStore.readTree。
var readSessionTreeLegacy = func(sessionID string) *session.SessionTreeView {
	return session.SessionStoreSingleton.ReadTree(sessionID)
}

func isValidExportedSession(data any) bool {
	object, ok := data.(map[string]any)
	if !ok || object == nil {
		return false
	}
	version, ok := object["version"].(float64)
	if !ok || version != exportedSessionVersion {
		return false
	}
	if _, ok := object["exportedAt"].(string); !ok {
		return false
	}
	inner, ok := object["session"].(map[string]any)
	if !ok || inner == nil {
		return false
	}
	if _, ok := inner["sessionId"].(string); !ok {
		return false
	}
	if _, ok := inner["title"].(string); !ok {
		return false
	}
	if _, ok := inner["history"].([]any); !ok {
		return false
	}
	return true
}

// branchSummaryIdsOf 返回会话树标记为分支摘要的条目 id；树不可用时返回 nil，
// 渲染器还会按摘要前缀识别，因此导入文件或内存草稿仍能正确标注。
func branchSummaryIdsOf(sessionID string) map[string]bool {
	view := readSessionTreeLegacy(sessionID)
	if view == nil {
		return nil
	}
	ids := map[string]bool{}
	for _, node := range view.Nodes {
		if node.BranchSummary {
			ids[node.ID] = true
		}
	}
	return ids
}

func exportCurrentSessionAsHTML(targetPath string) SlashCommandResult {
	current := session.GetCurrentSession()
	filePath, err := writeSessionHTMLLegacy(current, targetPath, &export.HtmlExportOptions{
		BranchSummaryIDs: branchSummaryIdsOf(current.SessionID),
	})
	if err != nil {
		message := i18n.T("session.exportFailed", map[string]any{"message": err.Error()})
		var htmlErr *export.HTMLExportError
		if errors.As(err, &htmlErr) {
			message = htmlErr.Message
		}
		return SlashCommandResult{Exit: false, Output: cmdRed(message)}
	}
	return SlashCommandResult{
		Exit:   false,
		Output: cmdGreen(i18n.T("session.exported", map[string]any{"path": filePath})),
	}
}

// HandleExport 处理 /export [json|html [path]]。
func HandleExport(args []string) SlashCommandResult {
	format := ""
	rest := []string{}
	if len(args) > 0 {
		format = args[0]
		rest = args[1:]
	}
	normalized := strings.ToLower(format)
	if normalized == "" || normalized == "json" {
		return SlashCommandResult{Exit: false, OpenExportSelector: true}
	}
	if normalized != "html" {
		return SlashCommandResult{Exit: false, Output: cmdYellow(i18n.T("session.exportUsage", nil))}
	}
	return exportCurrentSessionAsHTML(strings.TrimSpace(strings.Join(rest, " ")))
}

// HandleImport 处理 /import <file-path>。
func HandleImport(args []string) SlashCommandResult {
	filePath := strings.TrimSpace(strings.Join(args, " "))
	if filePath == "" {
		return SlashCommandResult{Exit: false, Output: cmdYellow(i18n.T("session.importUsage", nil))}
	}

	if _, err := os.Stat(filePath); err != nil {
		return SlashCommandResult{Exit: false, Output: cmdRed(i18n.T("session.fileNotFound", map[string]any{"path": filePath}))}
	}

	raw, err := os.ReadFile(filePath)
	if err != nil {
		return SlashCommandResult{Exit: false, Output: cmdRed(i18n.T("session.importFailed", map[string]any{"message": err.Error()}))}
	}
	var exportedData any
	if err := json.Unmarshal(raw, &exportedData); err != nil {
		return SlashCommandResult{Exit: false, Output: cmdRed(i18n.T("session.importFailed", map[string]any{"message": err.Error()}))}
	}
	if !isValidExportedSession(exportedData) {
		return SlashCommandResult{Exit: false, Output: cmdRed(i18n.T("session.invalidFile", nil))}
	}

	object := exportedData.(map[string]any)
	sessionMap := object["session"].(map[string]any)
	encoded, err := json.Marshal(sessionMap)
	if err != nil {
		return SlashCommandResult{Exit: false, Output: cmdRed(i18n.T("session.importFailed", map[string]any{"message": err.Error()}))}
	}
	var imported core.Session
	if err := json.Unmarshal(encoded, &imported); err != nil {
		return SlashCommandResult{Exit: false, Output: cmdRed(i18n.T("session.importFailed", map[string]any{"message": err.Error()}))}
	}

	existing, loadErr := session.HistoryAdapterInstance.Load(imported.SessionID)
	sessionExists := loadErr == nil && len(existing.History) > 0

	if sessionExists {
		originalID := imported.SessionID
		imported.SessionID = uuid.NewString()
		if err := session.HistoryAdapterInstance.Save(imported); err != nil {
			return SlashCommandResult{Exit: false, Output: cmdRed(i18n.T("session.importFailed", map[string]any{"message": err.Error()}))}
		}
		return SlashCommandResult{
			Exit: false,
			Output: cmdGreen(
				i18n.T("session.importedWithId", map[string]any{"id": imported.SessionID}) + "\n" +
					cmdGray(i18n.T("session.originalId", map[string]any{"id": originalID})),
			),
		}
	}

	if err := session.HistoryAdapterInstance.Save(imported); err != nil {
		return SlashCommandResult{Exit: false, Output: cmdRed(i18n.T("session.importFailed", map[string]any{"message": err.Error()}))}
	}
	return SlashCommandResult{
		Exit: false,
		Output: cmdGreen(i18n.T("session.imported", map[string]any{
			"id":    imported.SessionID,
			"title": imported.Title,
		})),
	}
}
