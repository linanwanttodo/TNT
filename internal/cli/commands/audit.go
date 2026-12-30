// `tnt audit` 读取权限决定审计日志。全程只读：文件由权限管理器追加写入，这里从不改写。
//
// 来源：extensions/cli/src/commands/audit.ts
package commands

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/startup"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/session"
)

// AuditOptions 是 `tnt audit` 的参数。
type AuditOptions struct {
	Limit     *string
	Since     *string
	Until     *string
	SessionID string
	// SessionRequested 对应 --session：true 表示当前/最新会话，SessionID 非空表示显式 id。
	SessionRequested bool
	JSON             bool
}

// currentOrLatestSessionID 是取当前/最新会话 id 的替换点：TS 测试 mock 了
// core/session 模块，Go 侧用这个包级变量提供同样的注入能力。
var currentOrLatestSessionID = session.CurrentOrLatestSessionID

func resolveAuditSessionID(requested bool, explicit string) *string {
	if !requested {
		return nil
	}
	if explicit != "" {
		return &explicit
	}
	id := currentOrLatestSessionID()
	if id == "" {
		return nil
	}
	return &id
}

// auditTimeLayouts 对齐 JS Date.parse 在 CLI 里会遇到的常见时间写法。
var auditTimeLayouts = []string{
	time.RFC3339Nano,
	time.RFC3339,
	"2006-01-02T15:04:05",
	"2006-01-02 15:04:05",
	"2006-01-02",
}

func parseAuditTimeBound(value *string, option string) (*int64, error) {
	if value == nil {
		return nil, nil
	}
	for _, layout := range auditTimeLayouts {
		if parsed, err := time.Parse(layout, *value); err == nil {
			millis := parsed.UnixMilli()
			return &millis, nil
		}
	}
	return nil, fmt.Errorf("%s", i18n.T("audit.invalidTime", map[string]any{"option": option, "value": *value}))
}

func auditPadEnd(value string, width int) string {
	if len(value) >= width {
		return value
	}
	return value + strings.Repeat(" ", width-len(value))
}

func formatAuditEntry(entry permissions.PermissionAuditEntry) string {
	argumentsText := entry.Arguments
	runes := []rune(argumentsText)
	preview := argumentsText
	if len(runes) > 120 {
		preview = string(runes[:117]) + "..."
	}
	source := string(entry.Source)
	if source == "" {
		source = "manual"
	}
	return strings.Join([]string{
		entry.Timestamp,
		auditPadEnd(string(entry.Decision), 9),
		auditPadEnd(entry.ToolName, 14),
		entry.SessionID,
		auditPadEnd(source, 6),
		preview,
	}, "  ")
}

// AuditCommand 打印权限决定审计日志；只读。
func AuditCommand(options AuditOptions) error {
	limit := 0
	if options.Limit != nil {
		limit = parseLeadingIntOrZero(*options.Limit)
	}
	since, err := parseAuditTimeBound(options.Since, "--since")
	if err != nil {
		return err
	}
	until, err := parseAuditTimeBound(options.Until, "--until")
	if err != nil {
		return err
	}
	sessionID := resolveAuditSessionID(options.SessionRequested, options.SessionID)
	// 请求了某个会话却无法命名时匹配不到任何条目：读整份日志会用别的会话的
	// 决定回答一个更窄的问题。
	sessionUnresolved := options.SessionRequested && sessionID == nil
	entries := []permissions.PermissionAuditEntry{}
	if !sessionUnresolved {
		query := permissions.PermissionAuditQuery{}
		if sessionID != nil {
			query.SessionID = *sessionID
		}
		if limit > 0 {
			query.Limit = &limit
		}
		query.Since = since
		query.Until = until
		entries = permissions.ReadPermissionAudit(query)
	}

	if options.JSON {
		encoded, err := json.MarshalIndent(entries, "", "  ")
		if err != nil {
			return err
		}
		startup.SafeStdout(string(encoded) + "\n")
		return nil
	}
	if len(entries) == 0 {
		startup.SafeStdout(i18n.T("audit.noEntries", nil) + "\n")
		return nil
	}
	lines := []string{i18n.T("audit.header", nil)}
	for _, entry := range entries {
		lines = append(lines, formatAuditEntry(entry))
	}
	startup.SafeStdout(strings.Join(lines, "\n") + "\n")
	return nil
}

func parseLeadingIntOrZero(raw string) int {
	value, err := parseLeadingInt(raw)
	if err != nil {
		return 0
	}
	return value
}
