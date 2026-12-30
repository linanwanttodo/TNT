// 文件说明：处理 ACP 协议中的权限确认以及文本文件读写请求。
package acp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// permissionOption 表示权限请求中的一个可选操作项。
type permissionOption struct {
	OptionID string `json:"optionId"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
}

// permissionRequest 描述智能体发起的工具权限确认请求。
type permissionRequest struct {
	SessionID string             `json:"sessionId"`
	ToolCall  map[string]any     `json:"toolCall"`
	Options   []permissionOption `json:"options"`
}

// handlePermission 处理工具权限请求：解析选项、根据自动批准设置做出选择并推送更新事件。
func (c *Client) handlePermission(params json.RawMessage) (any, *RPCError) {
	var req permissionRequest
	if err := json.Unmarshal(params, &req); err != nil {
		return nil, &RPCError{Code: -32602, Message: "invalid permission request"}
	}
	// 根据自动批准开关挑选允许或拒绝的选项，并构造权限事件。
	optionID, ok := chooseOption(req.Options, c.opts.AutoApprove)
	u := Update{
		Kind:         "toolPermission",
		SessionID:    req.SessionID,
		AutoApproved: ok && c.opts.AutoApprove,
		OptionID:     optionID,
		Permission:   req.ToolCall,
		Options:      confirmationOptions(req.Options),
	}
	// 从工具调用信息中提取 ID、标题、类型与状态，标题在类型缺失时兜底。
	if tc := req.ToolCall; tc != nil {
		u.ToolCallID, _ = tc["toolCallId"].(string)
		u.Title, _ = tc["title"].(string)
		u.ToolName, _ = tc["kind"].(string)
		u.Status, _ = tc["status"].(string)
		if u.ToolName == "" {
			u.ToolName = u.Title
		}
	}
	c.emit(u)
	// 未找到合适选项时返回取消结果，否则返回已选中的选项 ID。
	if !ok {
		return map[string]any{
			"outcome": map[string]any{"outcome": "cancelled"},
		}, nil
	}
	return map[string]any{
		"outcome": map[string]any{"outcome": "selected", "optionId": optionID},
	}, nil
}

// confirmationOptions 把 ACP 权限选项映射为 Air 的 ConfirmationOption 结构。
// kind 归并为 approve / deny；原始 ACP kind 保留在 acpKind 字段便于回查。
func confirmationOptions(options []permissionOption) []map[string]any {
	out := make([]map[string]any, 0, len(options))
	for _, opt := range options {
		if opt.OptionID == "" {
			continue
		}
		kind := "approve"
		if strings.HasPrefix(opt.Kind, "reject") {
			kind = "deny"
		}
		label := opt.Name
		if label == "" {
			label = opt.OptionID
		}
		out = append(out, map[string]any{
			"id": opt.OptionID, "label": label, "kind": kind, "acpKind": opt.Kind,
		})
	}
	return out
}

// chooseOption 按允许/拒绝方向从候选项中挑选一项，优先精确匹配 once/always 类型，其次按前缀匹配。
func chooseOption(options []permissionOption, allow bool) (string, bool) {
	kinds := []string{"reject_once", "reject_always"}
	prefix := "reject"
	if allow {
		kinds = []string{"allow_once", "allow_always"}
		prefix = "allow"
	}
	for _, kind := range kinds {
		for _, opt := range options {
			if opt.Kind == kind && opt.OptionID != "" {
				return opt.OptionID, true
			}
		}
	}
	for _, opt := range options {
		if strings.HasPrefix(opt.Kind, prefix) && opt.OptionID != "" {
			return opt.OptionID, true
		}
	}
	return "", false
}

// readFileRequest 描述读取文本文件的请求参数，可选指定起始行与行数限制。
type readFileRequest struct {
	SessionID string `json:"sessionId"`
	Path      string `json:"path"`
	Line      *int   `json:"line"`
	Limit     *int   `json:"limit"`
}

// handleReadTextFile 读取指定文本文件，并按请求的行号与数量截取片段。
func (c *Client) handleReadTextFile(params json.RawMessage) (any, *RPCError) {
	var req readFileRequest
	if err := json.Unmarshal(params, &req); err != nil || req.Path == "" {
		return nil, &RPCError{Code: -32602, Message: "invalid read_text_file request"}
	}
	data, err := os.ReadFile(req.Path)
	if err != nil {
		return nil, &RPCError{Code: -32001, Message: "read failed: " + err.Error()}
	}
	// 当指定了起始行（从 1 开始）时，将文件内容按行切分并截取对应范围。
	content := string(data)
	if req.Line != nil && *req.Line > 0 {
		lines := strings.Split(content, "\n")
		start := *req.Line - 1
		if start > len(lines) {
			start = len(lines)
		}
		end := len(lines)
		if req.Limit != nil && *req.Limit > 0 && start+*req.Limit < end {
			end = start + *req.Limit
		}
		content = strings.Join(lines[start:end], "\n")
	}
	return map[string]any{"content": content}, nil
}

// writeFileRequest 描述写入文本文件的请求参数。
type writeFileRequest struct {
	SessionID string `json:"sessionId"`
	Path      string `json:"path"`
	Content   string `json:"content"`
}

// handleWriteTextFile 将内容写入指定文件，必要时自动创建父目录。
func (c *Client) handleWriteTextFile(params json.RawMessage) (any, *RPCError) {
	var req writeFileRequest
	if err := json.Unmarshal(params, &req); err != nil || req.Path == "" {
		return nil, &RPCError{Code: -32602, Message: "invalid write_text_file request"}
	}
	// 确保目标文件的父目录存在。
	if dir := filepath.Dir(req.Path); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, &RPCError{Code: -32001, Message: "write failed: " + err.Error()}
		}
	}
	if err := os.WriteFile(req.Path, []byte(req.Content), 0o644); err != nil {
		return nil, &RPCError{Code: -32001, Message: "write failed: " + err.Error()}
	}
	return map[string]any{}, nil
}
