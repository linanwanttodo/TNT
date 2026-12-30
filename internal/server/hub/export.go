// 文件说明：实现会话导出与导入所需的打包结构及 Hub 侧的数据转换逻辑。
package hub

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/server/protocol"
)

// SessionBundleVersion 是当前会话导出包的结构版本号。
const SessionBundleVersion = 1

// maxImportedTurns 限制单次导入的轮次数量，避免异常数据占用过多内存。
const maxImportedTurns = 5000

// SessionSummary 是导出包中的会话基础信息（不包含轮次）。
type SessionSummary struct {
	ID           string `json:"id"`
	ParentChatID string `json:"parentChatId,omitempty"`
	Title        string `json:"title"`
	Repo         string `json:"repo"`
	Status       string `json:"status"`
	Agent        string `json:"agent"`
	Model        string `json:"model"`
	IsArchived   bool   `json:"isArchived,omitempty"`
	UpdatedAt    int64  `json:"updatedAt"`
}

// SessionExport 是会话导出与导入共用的 JSON 包结构，包含会话、轮次与附件元数据。
type SessionExport struct {
	Version     int              `json:"version"`
	ExportedAt  int64            `json:"exportedAt"`
	Session     SessionSummary   `json:"session"`
	Turns       []Turn           `json:"turns"`
	Attachments []TurnAttachment `json:"attachments"`
}

// ExportSession 根据会话 ID 生成导出包；会话不存在时返回 false。
func (h *Hub) ExportSession(id string) (SessionExport, bool) {
	h.mu.Lock()
	s := h.sessions[id]
	if s == nil {
		h.mu.Unlock()
		return SessionExport{}, false
	}
	// 复制会话基础信息与轮次，导出过程不持有锁返回可变引用。
	summary := SessionSummary{
		ID: s.ID, ParentChatID: s.ParentChatID, Title: s.Title, Repo: s.Repo, Status: s.Status,
		Agent: s.Agent, Model: s.Model, IsArchived: s.IsArchived, UpdatedAt: s.UpdatedAt,
	}
	turns := make([]Turn, 0, len(s.Turns))
	seen := map[string]bool{}
	attachments := make([]TurnAttachment, 0)
	for _, t := range s.Turns {
		// 复制轮次及其附件切片，避免与内部状态共享底层数组。
		copied := t
		if t.Attachments != nil {
			copied.Attachments = append([]TurnAttachment(nil), t.Attachments...)
		}
		if t.Changes != nil {
			copied.Changes = append([]Change(nil), t.Changes...)
		}
		turns = append(turns, copied)
		// 汇总轮次中的附件元数据并按 ID 去重。
		for _, a := range t.Attachments {
			if a.ID != "" && seen[a.ID] {
				continue
			}
			if a.ID != "" {
				seen[a.ID] = true
			}
			attachments = append(attachments, a)
		}
	}
	// 补充附件索引中属于该会话但未挂在轮次上的元数据记录。
	for _, rec := range h.attachments {
		if rec == nil || rec.SessionID != id || rec.ID == "" || seen[rec.ID] {
			continue
		}
		seen[rec.ID] = true
		attachments = append(attachments, TurnAttachment{
			ID: rec.ID, Name: rec.Name, Mime: rec.Mime, Size: rec.Size,
			Sha256: rec.Sha256, URL: "/api/attachments/" + rec.ID, CreatedAt: rec.CreatedAt,
		})
	}
	h.mu.Unlock()
	return SessionExport{
		Version:     SessionBundleVersion,
		ExportedAt:  time.Now().UnixMilli(),
		Session:     summary,
		Turns:       turns,
		Attachments: attachments,
	}, true
}

// ImportSession 根据导出包创建一个新的会话，返回新会话对象。
func (h *Hub) ImportSession(bundle SessionExport) (*Session, error) {
	// 校验版本与轮次数量，拒绝无法识别或过大的导出包。
	if bundle.Version != 0 && bundle.Version > SessionBundleVersion {
		return nil, errors.New("unsupported bundle version")
	}
	if len(bundle.Turns) > maxImportedTurns {
		return nil, errors.New("too many turns")
	}
	title := strings.TrimSpace(bundle.Session.Title)
	if title == "" {
		title = "导入的会话"
	}
	repo := strings.TrimSpace(bundle.Session.Repo)
	if repo == "" {
		repo = "demo"
	}
	status := strings.TrimSpace(bundle.Session.Status)
	if status == "" {
		status = "idle"
	}
	agent := strings.TrimSpace(bundle.Session.Agent)
	model := strings.TrimSpace(bundle.Session.Model)
	if agent == "" && model == "" {
		agent, model = ResolveAgentModel("", "")
	}
	updatedAt := bundle.Session.UpdatedAt
	if updatedAt <= 0 {
		updatedAt = time.Now().UnixMilli()
	}
	// 根据导出包中的附件元数据建立索引，用于补齐轮次附件缺少的字段。
	metaByID := make(map[string]TurnAttachment, len(bundle.Attachments))
	for _, a := range bundle.Attachments {
		if a.ID != "" {
			metaByID[a.ID] = a
		}
	}
	// 先校验轮次角色并整理轮次内容，避免非法导出包占用会话编号。
	turns := make([]Turn, 0, len(bundle.Turns))
	for _, t := range bundle.Turns {
		role := strings.TrimSpace(t.Role)
		if role != "user" && role != "assistant" {
			return nil, errors.New("invalid turn role")
		}
		// 合并导出包顶层附件元数据，保证轮次附件信息完整。
		atts := make([]TurnAttachment, 0, len(t.Attachments))
		for _, a := range t.Attachments {
			merged := a
			if meta, ok := metaByID[a.ID]; ok {
				if merged.Name == "" {
					merged.Name = meta.Name
				}
				if merged.Mime == "" {
					merged.Mime = meta.Mime
				}
				if merged.Size == 0 {
					merged.Size = meta.Size
				}
				if merged.Sha256 == "" {
					merged.Sha256 = meta.Sha256
				}
				if merged.CreatedAt == 0 {
					merged.CreatedAt = meta.CreatedAt
				}
			}
			if merged.URL == "" && merged.ID != "" {
				merged.URL = "/api/attachments/" + merged.ID
			}
			atts = append(atts, merged)
		}
		turns = append(turns, Turn{
			ID:          strings.TrimSpace(t.ID),
			Role:        role,
			Text:        t.Text,
			CreatedAt:   t.CreatedAt,
			Attachments: atts,
			RunTurnID:   t.RunTurnID,
			Changes:     append([]Change(nil), t.Changes...),
		})
	}
	// 在同一把锁内分配新会话编号、补全缺失的轮次标识并写入会话集合。
	h.mu.Lock()
	h.nextID++
	id := fmt.Sprintf("s-%d", h.nextID)
	for h.sessions[id] != nil {
		h.nextID++
		id = fmt.Sprintf("s-%d", h.nextID)
	}
	for i := range turns {
		if turns[i].ID == "" {
			turns[i].ID = fmt.Sprintf("%s-t%d", id, i+1)
		}
	}
	s := &Session{
		ID: id, Title: title, Repo: repo, Status: status, Agent: agent, Model: model,
		IsArchived: bundle.Session.IsArchived, UpdatedAt: updatedAt, Turns: turns,
	}
	h.sessions[id] = s
	h.order = append([]string{id}, h.order...)
	h.saveLocked()
	h.mu.Unlock()
	// 通知已连接客户端有新会话加入。
	ws := toWireSession(s)
	h.broadcast(protocol.EventMessage("sessionAdded", map[string]any{"channel": protocol.ChannelRoot, "session": ws, "summary": ws}))
	h.broadcast(protocol.EventMessage("sessionSummaryChanged", map[string]any{"channel": protocol.ChannelRoot, "session": ws, "summary": ws}))
	return s, nil
}
