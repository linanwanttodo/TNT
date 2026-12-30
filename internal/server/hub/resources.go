// 文件说明：实现工作区资源（文件）的读取、写入和删除，并确保路径不会越出工作区。
package hub

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/linanwanttodo/TNT/internal/server/protocol"
)

// errPathEscape 表示请求路径越出工作区范围。
var errPathEscape = errors.New("path escapes workspace")

// resolveResource 将相对路径解析到工作区内，拒绝绝对路径、上级目录穿越以及指向工作区外的符号链接。
func (h *Hub) resolveResource(raw string) (string, error) {
	// 空路径直接视为非法。
	if strings.TrimSpace(raw) == "" {
		return "", errPathEscape
	}
	if filepath.IsAbs(raw) || strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "\\") {
		return "", errPathEscape
	}
	// 拆分为路径片段，拒绝任何 ".." 上级目录片段。
	for _, seg := range strings.FieldsFunc(raw, func(r rune) bool { return r == '/' || r == '\\' }) {
		if seg == ".." {
			return "", errPathEscape
		}
	}
	full := filepath.Join(h.workspaceDir, filepath.FromSlash(raw))
	rel, err := filepath.Rel(h.workspaceDir, full)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		return "", errPathEscape
	}
	// 解析工作区真实路径，并校验已存在路径的真实位置仍位于工作区内。
	rootReal, err := filepath.EvalSymlinks(h.workspaceDir)
	if err != nil {
		rootReal = h.workspaceDir
	}
	if existing, err := filepath.EvalSymlinks(full); err == nil {
		if !withinDir(rootReal, existing) {
			return "", errPathEscape
		}
	}
	return filepath.Join(rootReal, rel), nil
}

// withinDir 判断路径 p 是否位于 root 目录之内。
func withinDir(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && !filepath.IsAbs(rel))
}

// resourcePathParam 从请求参数中提取路径，兼容 path、resource 与 uri 三种字段。
func resourcePathParam(params map[string]any) string {
	if p, ok := params["path"].(string); ok && p != "" {
		return p
	}
	if p, ok := params["resource"].(string); ok && p != "" {
		return p
	}
	if p, ok := params["uri"].(string); ok && p != "" {
		return p
	}
	return ""
}

// pathErrorCode 将路径相关错误映射为协议错误码。
func pathErrorCode(err error) int {
	if errors.Is(err, errPathEscape) {
		return protocol.ErrPermissionDenied
	}
	if errors.Is(err, os.ErrNotExist) {
		return protocol.ErrNotFound
	}
	return protocol.ErrInternalError
}

// resourceRead 处理资源读取请求，返回文件内容与大小。
func (h *Hub) resourceRead(c *Client, req protocol.Request) {
	raw := resourcePathParam(req.Params)
	full, err := h.resolveResource(raw)
	if err != nil {
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: pathErrorCode(err), Message: "path must stay inside workspace"}})
		return
	}
	b, err := os.ReadFile(full)
	if err != nil {
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: pathErrorCode(err), Message: "read failed"}})
		return
	}
	c.reply(protocol.Response{ID: req.ID, Result: map[string]any{
		"path":    raw,
		"content": string(b),
		"size":    len(b),
	}})
}

// resourceWrite 处理资源写入请求，支持纯文本或 base64 编码内容，并自动创建父目录。
func (h *Hub) resourceWrite(c *Client, req protocol.Request) {
	raw := resourcePathParam(req.Params)
	full, err := h.resolveResource(raw)
	if err != nil {
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: pathErrorCode(err), Message: "path must stay inside workspace"}})
		return
	}
	// 读取写入内容；当 encoding 为 base64 时先解码，解码失败则返回参数错误。
	content, _ := req.Params["content"].(string)
	if enc, _ := req.Params["encoding"].(string); enc == "base64" {
		if decoded, err := base64.StdEncoding.DecodeString(content); err == nil {
			content = string(decoded)
		} else {
			c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrInvalidRequest, Message: "invalid base64 content"}})
			return
		}
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrInternalError, Message: "mkdir failed"}})
		return
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrInternalError, Message: "write failed"}})
		return
	}
	h.broadcast(protocol.EventMessage("resourceWatch/changed", map[string]any{"uri": raw, "path": raw}))
	c.reply(protocol.Response{ID: req.ID, Result: map[string]any{
		"path":    raw,
		"size":    len(content),
		"written": true,
	}})
}

// resourceDelete 处理资源删除请求，先确认目标存在再删除。
func (h *Hub) resourceDelete(c *Client, req protocol.Request) {
	raw := resourcePathParam(req.Params)
	full, err := h.resolveResource(raw)
	if err != nil {
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: pathErrorCode(err), Message: "path must stay inside workspace"}})
		return
	}
	if _, err := os.Stat(full); err != nil {
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: pathErrorCode(err), Message: "not found"}})
		return
	}
	if err := os.Remove(full); err != nil {
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrInternalError, Message: "delete failed"}})
		return
	}
	h.broadcast(protocol.EventMessage("changeset/fileRemoved", map[string]any{"path": raw, "file": raw}))
	c.reply(protocol.Response{ID: req.ID, Result: map[string]any{"path": raw, "deleted": true}})
}
