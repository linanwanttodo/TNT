// 文件说明：实现 Air AHP 中本仓库新增的会话动作（已读、偏好、草稿计划、异步任务）
// 以及资源与终端相关方法（disposeTerminal、resourceRequest、resourceList、resourceCopy、resourceMove）。
package hub

import (
	"os"
	"path/filepath"
	"time"

	"github.com/linanwanttodo/TNT/internal/server/protocol"
)

// actionSetRead 处理 setRead / markRead / markUnread：更新会话已读状态并广播事件。
func (h *Hub) actionSetRead(c *Client, req protocol.Request, chatID string, action map[string]any, kind string) {
	read := kind != "markUnread"
	if v, ok := action["isRead"].(bool); ok {
		read = v
	} else if v, ok := action["read"].(bool); ok {
		read = v
	}
	if chatID == "" {
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrInvalidRequest, Message: "missing session"}})
		return
	}
	h.mu.Lock()
	s := h.sessions[chatID]
	if s == nil {
		h.mu.Unlock()
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrSessionNotFound, Message: "session not found"}})
		return
	}
	s.IsRead = read
	s.UpdatedAt = time.Now().UnixMilli()
	snap := h.snapshotLocked()
	h.mu.Unlock()
	h.persist(snap)
	h.broadcast(protocol.EventMessage("session/isReadChanged", map[string]any{"session": chatID, "chat": chatID, "isRead": read}))
	h.broadcast(protocol.EventMessage("chat/isReadChanged", map[string]any{"chat": chatID, "session": chatID, "isRead": read}))
	c.reply(protocol.Response{ID: req.ID, Result: map[string]any{"isRead": read}})
}

// actionSetPreference 处理 setPreference：保存会话级提示词偏好（模型、模式、强度等）。
func (h *Hub) actionSetPreference(c *Client, req protocol.Request, chatID string, action map[string]any) {
	pref, _ := action["preference"].(map[string]any)
	if pref == nil {
		pref, _ = action["update"].(map[string]any)
	}
	if pref == nil {
		// 兼容 Android 端 configure 动作使用的 config 字段。
		pref, _ = action["config"].(map[string]any)
	}
	if chatID == "" {
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrInvalidRequest, Message: "missing session"}})
		return
	}
	h.mu.Lock()
	s := h.sessions[chatID]
	if s == nil {
		h.mu.Unlock()
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrSessionNotFound, Message: "session not found"}})
		return
	}
	if s.Preference == nil {
		s.Preference = map[string]any{}
	}
	for k, v := range pref {
		s.Preference[k] = v
	}
	// 模型偏好同步写回会话的 Model 字段，保持与旧客户端一致。
	if model, ok := pref["modelId"].(string); ok && model != "" {
		s.Model = model
	}
	if agent, ok := pref["agentId"].(string); ok && agent != "" {
		s.Agent = agent
	}
	s.UpdatedAt = time.Now().UnixMilli()
	snap := h.snapshotLocked()
	h.mu.Unlock()
	h.persist(snap)
	h.broadcast(protocol.EventMessage("session/configChanged", map[string]any{"session": chatID, "config": s.Preference, "replace": false}))
	c.reply(protocol.Response{ID: req.ID, Result: map[string]any{"preference": s.Preference}})
}

// actionSetArchivedFlag 以固定归档值执行 markDone / reopen 动作。
func (h *Hub) actionSetArchivedFlag(c *Client, req protocol.Request, chatID string, archived bool) {
	h.actionSetArchived(c, req, chatID, map[string]any{"isArchived": archived})
}

// actionSetDraftPlan 处理 setDraftPlan：切换会话的草稿计划开关。
func (h *Hub) actionSetDraftPlan(c *Client, req protocol.Request, chatID string, action map[string]any) {
	enabled, _ := action["enabled"].(bool)
	if chatID == "" {
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrInvalidRequest, Message: "missing session"}})
		return
	}
	h.mu.Lock()
	s := h.sessions[chatID]
	if s == nil {
		h.mu.Unlock()
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrSessionNotFound, Message: "session not found"}})
		return
	}
	s.DraftPlan = enabled
	s.UpdatedAt = time.Now().UnixMilli()
	snap := h.snapshotLocked()
	h.mu.Unlock()
	h.persist(snap)
	h.broadcast(protocol.EventMessage("session/metaChanged", map[string]any{"session": chatID, "meta": map[string]any{"draftPlan": enabled}}))
	c.reply(protocol.Response{ID: req.ID, Result: map[string]any{"enabled": enabled}})
}

// actionStopAsyncTask 处理 stopAsyncTask：取消该会话正在运行的回合。
func (h *Hub) actionStopAsyncTask(c *Client, req protocol.Request, chatID string, action map[string]any) {
	taskID, _ := action["asyncTaskId"].(string)
	h.mu.Lock()
	run := h.runs[chatID]
	h.mu.Unlock()
	if run != nil {
		run.cancel()
	}
	h.broadcast(protocol.EventMessage("chat/backgroundWorkRemoved", map[string]any{"chat": chatID, "id": taskID}))
	c.reply(protocol.Response{ID: req.ID, Result: map[string]any{"stopped": map[string]any{"id": taskID, "chat": chatID}}})
}

// disposeTerminal 处理 disposeTerminal：确认终端已释放并返回空结果。
func (h *Hub) disposeTerminal(c *Client, req protocol.Request) {
	ch, _ := req.Params["channel"].(string)
	if ch == "" {
		ch, _ = req.Params["terminal"].(string)
	}
	h.broadcast(protocol.EventMessage("terminal/cleared", map[string]any{"channel": ch}))
	c.reply(protocol.Response{ID: req.ID, Result: map[string]any{}})
}

// resourceRequest 处理 resourceRequest：登记资源读写授权并返回授权结果。
func (h *Hub) resourceRequest(c *Client, req protocol.Request) {
	raw := resourcePathParam(req.Params)
	if raw == "" {
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrInvalidRequest, Message: "missing path"}})
		return
	}
	if _, err := h.resolveResource(raw); err != nil {
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: pathErrorCode(err), Message: "path must stay inside workspace"}})
		return
	}
	c.reply(protocol.Response{ID: req.ID, Result: map[string]any{"uri": raw, "read": true, "write": true}})
}

// resourceList 处理 resourceList：列出工作区目录条目。
func (h *Hub) resourceList(c *Client, req protocol.Request) {
	raw := resourcePathParam(req.Params)
	full, err := h.resolveResource(raw)
	if err != nil {
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: pathErrorCode(err), Message: "path must stay inside workspace"}})
		return
	}
	entries, err := os.ReadDir(full)
	if err != nil {
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: pathErrorCode(err), Message: "list failed"}})
		return
	}
	list := make([]map[string]any, 0, len(entries))
	for _, e := range entries {
		item := map[string]any{"name": e.Name(), "path": filepath.ToSlash(filepath.Join(raw, e.Name())), "directory": e.IsDir()}
		if info, err := e.Info(); err == nil {
			item["size"] = info.Size()
			item["modifiedAt"] = info.ModTime().UnixMilli()
		}
		list = append(list, item)
	}
	c.reply(protocol.Response{ID: req.ID, Result: map[string]any{"entries": list}})
}

// resourceCopy 处理 resourceCopy：在工作区内复制文件。
func (h *Hub) resourceCopy(c *Client, req protocol.Request) {
	h.copyOrMove(c, req, false)
}

// resourceMove 处理 resourceMove：在工作区内移动或重命名文件。
func (h *Hub) resourceMove(c *Client, req protocol.Request) {
	h.copyOrMove(c, req, true)
}

// copyOrMove 实现 resourceCopy / resourceMove 的公共逻辑。
func (h *Hub) copyOrMove(c *Client, req protocol.Request, move bool) {
	from, _ := req.Params["from"].(string)
	to, _ := req.Params["to"].(string)
	if from == "" {
		from = resourcePathParam(req.Params)
	}
	src, err := h.resolveResource(from)
	if err != nil {
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: pathErrorCode(err), Message: "path must stay inside workspace"}})
		return
	}
	dst, err := h.resolveResource(to)
	if err != nil {
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: pathErrorCode(err), Message: "path must stay inside workspace"}})
		return
	}
	data, err := os.ReadFile(src)
	if err != nil {
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: pathErrorCode(err), Message: "read failed"}})
		return
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrInternalError, Message: "mkdir failed"}})
		return
	}
	if err := os.WriteFile(dst, data, 0o644); err != nil {
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrInternalError, Message: "write failed"}})
		return
	}
	if move {
		_ = os.Remove(src)
	}
	c.reply(protocol.Response{ID: req.ID, Result: map[string]any{"from": from, "to": to}})
}

// sessionFieldAction 用于对会话附加字段做轻量更新并广播对应事件。
// field 为写入 Session 的字段名；method 为广播的事件名；payload 为额外负载。
func (h *Hub) sessionFieldAction(c *Client, req protocol.Request, chatID, method string, update func(s *Session), payload map[string]any) {
	if chatID == "" {
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrInvalidRequest, Message: "missing session"}})
		return
	}
	h.mu.Lock()
	s := h.sessions[chatID]
	if s == nil {
		h.mu.Unlock()
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrSessionNotFound, Message: "session not found"}})
		return
	}
	if update != nil {
		update(s)
	}
	s.UpdatedAt = time.Now().UnixMilli()
	snap := h.snapshotLocked()
	h.mu.Unlock()
	h.persist(snap)
	if payload == nil {
		payload = map[string]any{}
	}
	payload["session"] = chatID
	payload["chat"] = chatID
	h.broadcast(protocol.EventMessage(method, payload))
	c.reply(protocol.Response{ID: req.ID, Result: map[string]any{}})
}

// actionQueueMessage 处理 pendingMessageSet：登记队列/引导消息并广播。
func (h *Hub) actionQueueMessage(c *Client, req protocol.Request, chatID string, action map[string]any) {
	kind, _ := action["kind"].(string)
	if kind == "" {
		kind = "queued"
	}
	id, _ := action["id"].(string)
	if id == "" {
		id = time.Now().Format("150405.000")
	}
	message, _ := action["message"].(map[string]any)
	if message == nil {
		text, _ := action["text"].(string)
		message = map[string]any{"text": text}
	}
	h.sessionFieldAction(c, req, chatID, "chat/pendingMessageSet", func(s *Session) {
		s.PendingMessages = append(s.PendingMessages, map[string]any{"kind": kind, "id": id, "message": message})
	}, map[string]any{"kind": kind, "id": id, "message": message})
}

// actionRemovePendingMessage 处理 pendingMessageRemoved。
func (h *Hub) actionRemovePendingMessage(c *Client, req protocol.Request, chatID string, action map[string]any) {
	kind, _ := action["kind"].(string)
	id, _ := action["id"].(string)
	if id == "" {
		id, _ = action["messageId"].(string)
	}
	h.sessionFieldAction(c, req, chatID, "chat/pendingMessageRemoved", func(s *Session) {
		kept := s.PendingMessages[:0]
		for _, m := range s.PendingMessages {
			if m["id"] == id && (kind == "" || m["kind"] == kind) {
				continue
			}
			kept = append(kept, m)
		}
		s.PendingMessages = kept
	}, map[string]any{"kind": kind, "id": id})
}

// actionReorderQueue 处理 queuedMessagesReordered。
func (h *Hub) actionReorderQueue(c *Client, req protocol.Request, chatID string, action map[string]any) {
	order, _ := action["order"].([]any)
	h.sessionFieldAction(c, req, chatID, "chat/queuedMessagesReordered", func(s *Session) {
		// 按给定顺序重排本地队列消息，未列出的保持原顺序追加在后。
		byID := map[string]map[string]any{}
		for _, m := range s.PendingMessages {
			if id, ok := m["id"].(string); ok {
				byID[id] = m
			}
		}
		out := make([]map[string]any, 0, len(s.PendingMessages))
		seen := map[string]bool{}
		for _, raw := range order {
			if id, ok := raw.(string); ok {
				if m, exists := byID[id]; exists && !seen[id] {
					out = append(out, m)
					seen[id] = true
				}
			}
		}
		for _, m := range s.PendingMessages {
			if id, _ := m["id"].(string); !seen[id] {
				out = append(out, m)
			}
		}
		s.PendingMessages = out
	}, map[string]any{"order": order})
}

// actionBackgroundWork 处理 backgroundWorkSet / backgroundWorkRemoved。
func (h *Hub) actionBackgroundWork(c *Client, req protocol.Request, chatID string, action map[string]any, remove bool) {
	work, _ := action["work"].(map[string]any)
	if work == nil {
		work = map[string]any{}
	}
	id, _ := work["id"].(string)
	if id == "" {
		id, _ = action["id"].(string)
	}
	if id == "" {
		id = time.Now().Format("150405.000")
	}
	method := "chat/backgroundWorkSet"
	payload := map[string]any{"work": work, "id": id}
	if remove {
		method = "chat/backgroundWorkRemoved"
		payload = map[string]any{"id": id}
	}
	h.sessionFieldAction(c, req, chatID, method, nil, payload)
}

// actionWorkingDirectory 处理会话工作目录的增删换。
func (h *Hub) actionWorkingDirectory(c *Client, req protocol.Request, chatID string, action map[string]any, kind string) {
	dir, _ := action["directory"].(string)
	if dir == "" {
		dir, _ = action["path"].(string)
	}
	method := "session/workingDirectorySet"
	payload := map[string]any{"directory": dir}
	switch kind {
	case "remove":
		method = "session/workingDirectoryRemoved"
		payload = map[string]any{"directory": dir}
	case "replace":
		method = "session/workingDirectoryReplaced"
		previous, _ := action["previous"].(string)
		payload = map[string]any{"directory": dir, "previous": previous}
	}
	h.sessionFieldAction(c, req, chatID, method, func(s *Session) {
		if kind != "remove" && dir != "" {
			s.Repo = dir
		}
	}, payload)
	// 同时广播聊天级的工作目录事件，供聊天面板显示上下文目录。
	chatMethod := "chat/workingDirectorySet"
	if kind == "remove" {
		chatMethod = "chat/workingDirectoryRemoved"
	}
	h.broadcast(protocol.EventMessage(chatMethod, map[string]any{"chat": chatID, "directory": dir}))
}

// actionCustomization 处理会话自定义项的增删改与开关。
func (h *Hub) actionCustomization(c *Client, req protocol.Request, chatID string, action map[string]any, kind string) {
	id, _ := action["id"].(string)
	custom, _ := action["customization"].(map[string]any)
	if custom == nil {
		custom = map[string]any{"id": id}
	}
	method := "session/customizationUpdated"
	payload := map[string]any{"customization": custom, "id": id}
	switch kind {
	case "remove":
		method = "session/customizationRemoved"
		payload = map[string]any{"id": id}
	case "toggle":
		method = "session/customizationToggled"
		payload = map[string]any{"id": id, "enablement": action["enablement"]}
	case "set":
		method = "session/customizationsChanged"
		payload = map[string]any{"customizations": action["customizations"]}
	}
	h.sessionFieldAction(c, req, chatID, method, nil, payload)
}

// actionMcpServer 处理会话 MCP 服务器的启动/停止/状态变化。
func (h *Hub) actionMcpServer(c *Client, req protocol.Request, chatID string, action map[string]any, kind string) {
	serverID, _ := action["serverId"].(string)
	if serverID == "" {
		serverID, _ = action["id"].(string)
	}
	method := "session/mcpServerStateChanged"
	switch kind {
	case "start":
		method = "session/mcpServerStartRequested"
	case "stop":
		method = "session/mcpServerStopRequested"
	case "background":
		method = "session/mcpServerBackgroundRequested"
	}
	h.sessionFieldAction(c, req, chatID, method, nil, map[string]any{"serverId": serverID, "state": action["state"]})
}

// actionSetDefaultChat 处理 session/defaultChatChanged。
func (h *Hub) actionSetDefaultChat(c *Client, req protocol.Request, chatID string, action map[string]any) {
	chat, _ := action["defaultChat"].(string)
	if chat == "" {
		chat, _ = action["chat"].(string)
	}
	h.sessionFieldAction(c, req, chatID, "session/defaultChatChanged", func(s *Session) {
		s.DefaultChat = chat
	}, map[string]any{"defaultChat": chat})
}

// actionActiveClient 处理 session/activeClientSet 与 activeClientRemoved。
func (h *Hub) actionActiveClient(c *Client, req protocol.Request, chatID string, action map[string]any, remove bool) {
	clientID, _ := action["clientId"].(string)
	method := "session/activeClientSet"
	payload := map[string]any{"clientId": clientID}
	if remove {
		method = "session/activeClientRemoved"
	}
	h.sessionFieldAction(c, req, chatID, method, nil, payload)
}

// actionAnnotations 处理批注类动作：按动作类型广播对应的 annotations/* 事件。
func (h *Hub) actionAnnotations(c *Client, req protocol.Request, chatID string, action map[string]any, kind string) {
	method := map[string]string{
		"set":       "annotations/set",
		"update":    "annotations/updated",
		"remove":    "annotations/removed",
		"entrySet":  "annotations/entrySet",
		"entryDrop": "annotations/entryRemoved",
	}[kind]
	payload := map[string]any{}
	for k, v := range action {
		if k != "type" {
			payload[k] = v
		}
	}
	if chatID != "" {
		payload["session"] = chatID
	}
	h.broadcast(protocol.EventMessage(method, payload))
	c.reply(protocol.Response{ID: req.ID, Result: map[string]any{}})
}

// actionCanvasState 处理 canvas/stateChanged：广播画布状态变更。
func (h *Hub) actionCanvasState(c *Client, req protocol.Request, chatID string, action map[string]any) {
	payload := map[string]any{"state": action["state"]}
	if chatID != "" {
		payload["session"] = chatID
	}
	h.broadcast(protocol.EventMessage("canvas/stateChanged", payload))
	c.reply(protocol.Response{ID: req.ID, Result: map[string]any{}})
}
