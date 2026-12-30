// HTML 导出的文件侧：落到哪里、为什么失败。
// 用户给出的路径按工作目录解析并一次性写入；失败时给出读者能行动的原因
// （目录不存在、无权限、目标是目录、磁盘已满），而不是裸的 EACCES。
//
// 来源：extensions/cli/src/export/htmlExport.ts
package export

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"golang.org/x/text/unicode/norm"
)

// HTMLExportFileName 返回用户没给路径时的默认导出文件名。
func HTMLExportFileName(session core.Session) string {
	return "tnt-session-" + slugOf(session.Title) + "-" + firstN(session.SessionID, 8) + ".html"
}

func firstN(value string, count int) string {
	runes := []rune(value)
	if len(runes) <= count {
		return value
	}
	return string(runes[:count])
}

// slugOf 取小写 ASCII 词并用连字符连接；CJK 标题回退到 untitled。
func slugOf(title string) string {
	normalized := strings.ToLower(norm.NFKD.String(title))
	var b strings.Builder
	lastDash := false
	for _, r := range normalized {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash {
			b.WriteRune('-')
			lastDash = true
		}
	}
	slug := b.String()
	if len(slug) > 40 {
		slug = slug[:40]
	}
	slug = strings.Trim(slug, "-")
	if slug == "" {
		return "untitled"
	}
	return slug
}

// HTMLExportError 表示导出文件写不出去；Message 是给用户读的原因。
type HTMLExportError struct {
	Message string
}

func (e *HTMLExportError) Error() string { return e.Message }

func describeWriteError(err error, filePath string) string {
	dir := filepath.Dir(filePath)
	switch {
	case errors.Is(err, syscall.ENOENT), errors.Is(err, fs.ErrNotExist):
		return i18n.T("session.exportNoDirectory", map[string]any{"path": dir})
	case errors.Is(err, syscall.EACCES), errors.Is(err, syscall.EPERM), errors.Is(err, fs.ErrPermission):
		return i18n.T("session.exportPermission", map[string]any{"path": filePath})
	case errors.Is(err, syscall.EISDIR):
		return i18n.T("session.exportIsDirectory", map[string]any{"path": filePath})
	case errors.Is(err, syscall.ENOSPC):
		return i18n.T("session.exportNoSpace", map[string]any{"path": filePath})
	default:
		return i18n.T("session.exportWriteFailed", map[string]any{"path": filePath, "message": err.Error()})
	}
}

// HtmlExportOptions 是写文件的选项。
type HtmlExportOptions struct {
	ExportedAt       *time.Time
	BranchSummaryIDs map[string]bool
}

// WriteSessionHtml 渲染会话并写盘，返回绝对路径；写不出去时返回 *HTMLExportError。
func WriteSessionHtml(session core.Session, targetPath string, options *HtmlExportOptions) (string, error) {
	requested := strings.TrimSpace(targetPath)
	name := requested
	if name == "" {
		name = HTMLExportFileName(session)
	}
	filePath := name
	if !filepath.IsAbs(filePath) {
		cwd, err := os.Getwd()
		if err != nil {
			return "", &HTMLExportError{Message: describeWriteError(err, name)}
		}
		filePath = filepath.Join(cwd, name)
	}
	htmlOptions := &SessionHtmlOptions{}
	if options != nil {
		htmlOptions.ExportedAt = options.ExportedAt
		htmlOptions.BranchSummaryIDs = options.BranchSummaryIDs
	}
	html := RenderSessionHtml(session, htmlOptions)
	if err := os.WriteFile(filePath, []byte(html), 0o644); err != nil {
		return "", &HTMLExportError{Message: describeWriteError(err, filePath)}
	}
	return filePath, nil
}
