// 文件说明：提供附件下载接口，校验附件 ID 与文件名并支持范围请求与 HEAD 请求。
package main

import (
	"net/http"
	"net/url"
	"strings"
)

// registerAttachmentRoutes 注册附件下载路由。
func registerAttachmentRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/attachments/", handleAttachment)
}

// isHexAttachmentID 校验附件 ID 是否为 64 位十六进制 SHA-256。
func isHexAttachmentID(id string) bool {
	if len(id) != 64 {
		return false
	}
	for _, r := range id {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'f':
		default:
			return false
		}
	}
	return true
}

// sanitizeAttachmentName 清理文件名中的危险字符，用于 Content-Disposition。
func sanitizeAttachmentName(name string) string {
	cleaned := strings.Map(func(r rune) rune {
		switch r {
		case '"', '\\', '\r', '\n':
			return -1
		}
		if r < 0x20 {
			return -1
		}
		return r
	}, strings.TrimSpace(name))
	if cleaned == "" {
		return "attachment"
	}
	return cleaned
}

// handleAttachment 提供 GET /api/attachments/<id> 下载附件内容，当前鉴权为可选。
func handleAttachment(w http.ResponseWriter, r *http.Request) {
	// 仅允许只读访问。
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	// 解析并校验附件 ID。
	id := strings.TrimPrefix(r.URL.Path, "/api/attachments/")
	id = strings.TrimSuffix(id, "/")
	if !isHexAttachmentID(id) {
		writeErr(w, http.StatusNotFound, "attachment not found")
		return
	}
	// 当前鉴权可选：如携带 Bearer token 仅记录，不强制校验。
	_ = r.Header.Get("Authorization")
	// 从当前 Hub 查询附件元数据并从存储适配器（本地或 S3）读取内容。
	h := activeHub()
	if h == nil {
		writeErr(w, http.StatusServiceUnavailable, "server not ready")
		return
	}
	rec, body, modTime, ok := h.OpenAttachment(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "attachment not found")
		return
	}
	defer body.Close()
	// 设置响应头，浏览器/客户端可直接内联查看或下载。
	w.Header().Set("Content-Type", rec.Mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", "inline; filename*=UTF-8''"+url.PathEscape(sanitizeAttachmentName(rec.Name)))
	// 使用 ServeContent 支持 Range 和 HEAD 请求。
	http.ServeContent(w, r, rec.Name, modTime, body)
}
