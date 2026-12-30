// 文件说明：定义 Hub 对外的传输数据结构，将会话与回合转换为 AHP 协议格式并兼容旧版客户端字段。
package hub

import (
	"time"

	"github.com/linanwanttodo/TNT/internal/server/protocol"
)

// 与真实 AHP 协议一致的状态位掩码取值。
const (
	StatusIdle        = 1
	StatusError       = 2
	StatusInProgress  = 8
	StatusInputNeeded = 24
)

// wireChangesSummary 汇总变更的增删行数与文件数。
type wireChangesSummary struct {
	Additions int64 `json:"additions"`
	Deletions int64 `json:"deletions"`
	Files     int64 `json:"files"`
}

// wireUsage 描述一次响应消耗的 token 用量与模型名称。
type wireUsage struct {
	InputTokens     int64  `json:"inputTokens"`
	OutputTokens    int64  `json:"outputTokens"`
	CacheReadTokens int64  `json:"cacheReadTokens"`
	Model           string `json:"model"`
}

// wireMessage 描述回合消息的文本、来源与附件。
type wireMessage struct {
	Text        string           `json:"text"`
	Origin      map[string]any   `json:"origin"`
	Attachments []wireAttachment `json:"attachments,omitempty"`
}

// wireAttachment 是返回给客户端的附件描述信息。
type wireAttachment struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Mime   string `json:"mime"`
	Size   int64  `json:"size"`
	Sha256 string `json:"sha256,omitempty"`
	URL    string `json:"url"`
}

// wireToolCall 描述响应中一次工具调用的展示信息。
type wireToolCall struct {
	ToolCallID        string `json:"toolCallId"`
	ToolName          string `json:"toolName"`
	DisplayName       string `json:"displayName"`
	Status            string `json:"status"`
	InvocationMessage string `json:"invocationMessage"`
}

// wireResponsePart 描述响应内容的一个片段，可为文本或工具调用。
type wireResponsePart struct {
	Kind     string        `json:"kind"`
	ID       string        `json:"id,omitempty"`
	Content  string        `json:"content,omitempty"`
	ToolCall *wireToolCall `json:"toolCall,omitempty"`
}

// wireTurn 同时承载旧版扁平回合字段与真实 AHP 回合字段。
type wireTurn struct {
	// 旧版扁平回合结构，供较旧的移动客户端读取。
	ID        string `json:"id"`
	Role      string `json:"role"`
	Text      string `json:"text"`
	CreatedAt int64  `json:"createdAt"`
	// Attachments 为旧版扁平结构下的附件描述。
	Attachments []wireAttachment `json:"attachments,omitempty"`

	// 真实 AHP 回合字段，包括开始时间、耗时、消息、响应片段与用量。
	StartedAt     string             `json:"startedAt"`
	Duration      *int64             `json:"duration,omitempty"`
	Message       wireMessage        `json:"message"`
	ResponseParts []wireResponsePart `json:"responseParts"`
	Usage         *wireUsage         `json:"usage,omitempty"`
	State         string             `json:"state"`

	// 回合改动与运行标识，桌面端据此渲染差异卡片并调用回退接口。
	RunTurnID string   `json:"runTurnId,omitempty"`
	Changes   []Change `json:"changes,omitempty"`
}

// wireChatSummary 描述会话中的聊天摘要及其回合列表。
type wireChatSummary struct {
	ID          string             `json:"id"`
	ChatUUID    string             `json:"chatUuid"`
	Resource    string             `json:"resource"`
	Title       string             `json:"title"`
	Status      string             `json:"status"`
	StatusValue int                `json:"statusValue"`
	ModifiedAt  string             `json:"modifiedAt"`
	UpdatedAt   int64              `json:"updatedAt"`
	Changes     wireChangesSummary `json:"changes"`
	Turns       []wireTurn         `json:"turns"`
}

// wireSession 是返回给客户端的会话结构，兼容新旧两套字段。
type wireSession struct {
	// 真实 AHP 会话摘要字段。
	Provider    string             `json:"provider"`
	Title       string             `json:"title"`
	Status      string             `json:"status"`
	StatusValue int                `json:"statusValue"`
	Activity    string             `json:"activity"`
	Resource    string             `json:"resource"`
	SessionUUID string             `json:"sessionUuid"`
	CreatedAt   string             `json:"createdAt"`
	ModifiedAt  string             `json:"modifiedAt"`
	Changes     wireChangesSummary `json:"changes"`
	Meta        map[string]any     `json:"meta"`
	Chats       []wireChatSummary  `json:"chats"`
	DefaultChat string             `json:"defaultChat"`

	// 为旧版移动客户端保留的兼容字段。
	ID           string     `json:"id"`
	ParentChatID string     `json:"parentChatId,omitempty"`
	Repo         string     `json:"repo"`
	Agent        string     `json:"agent"`
	Model        string     `json:"model"`
	IsArchived   bool       `json:"isArchived,omitempty"`
	UpdatedAt    int64      `json:"updatedAt"`
	Turns        []wireTurn `json:"turns"`
}

// sessionResource 构造会话频道资源标识。
func sessionResource(id string) string { return protocol.ChannelSession + id }

// chatResource 构造聊天频道资源标识。
func chatResource(id string) string { return protocol.ChannelChat + id }

// statusValue 将字符串状态映射为 AHP 状态位掩码，归档时附加归档位。
func statusValue(status string, archived bool) int {
	v := StatusIdle
	switch status {
	case "running":
		v = StatusInProgress
	case "failed", "error":
		v = StatusError
	case "waiting_for_input", "needs_approval":
		v = StatusInputNeeded
	}
	if archived {
		v |= 64
	}
	return v
}

// isoTime 将毫秒时间戳转换为 RFC3339 格式的 UTC 时间字符串，无效时取当前时间。
func isoTime(millis int64) string {
	if millis <= 0 {
		millis = time.Now().UnixMilli()
	}
	return time.UnixMilli(millis).UTC().Format(time.RFC3339Nano)
}

// toWireAttachments 将轮次附件转换为对外的附件描述。
func toWireAttachments(list []TurnAttachment) []wireAttachment {
	if len(list) == 0 {
		return nil
	}
	out := make([]wireAttachment, 0, len(list))
	for _, a := range list {
		url := a.URL
		if url == "" && a.ID != "" {
			url = "/api/attachments/" + a.ID
		}
		out = append(out, wireAttachment{
			ID:     a.ID,
			Name:   a.Name,
			Mime:   a.Mime,
			Size:   a.Size,
			Sha256: a.Sha256,
			URL:    url,
		})
	}
	return out
}

// toWireTurn 将内部回合转换为传输结构：用户回合填充消息来源，智能体回合填充响应片段。
func toWireTurn(t Turn) wireTurn {
	started := isoTime(t.CreatedAt)
	out := wireTurn{
		ID:            t.ID,
		Role:          t.Role,
		Text:          t.Text,
		CreatedAt:     t.CreatedAt,
		Attachments:   toWireAttachments(t.Attachments),
		StartedAt:     started,
		ResponseParts: []wireResponsePart{},
		State:         "completed",
		RunTurnID:     t.RunTurnID,
		Changes:       t.Changes,
	}
	// 用户回合将文本与附件放入 message 对象；其他角色作为 markdown 响应片段返回。
	if t.Role == "user" {
		out.Message = wireMessage{Text: t.Text, Origin: map[string]any{"kind": "user"}, Attachments: toWireAttachments(t.Attachments)}
	} else {
		out.Message = wireMessage{Text: "", Origin: map[string]any{"kind": "agent"}}
		out.ResponseParts = []wireResponsePart{{
			Kind:    "markdown",
			ID:      t.ID + "-part-1",
			Content: t.Text,
		}}
	}
	return out
}

// toWireTurns 批量转换回合列表。
func toWireTurns(turns []Turn) []wireTurn {
	out := make([]wireTurn, 0, len(turns))
	for _, t := range turns {
		out = append(out, toWireTurn(t))
	}
	return out
}

// toWireSession 将内部会话转换为传输结构，同时填充新旧字段与默认聊天信息。
func toWireSession(s *Session) wireSession {
	turns := toWireTurns(s.Turns)
	modified := isoTime(s.UpdatedAt)
	created := modified
	if len(s.Turns) > 0 {
		created = isoTime(s.Turns[0].CreatedAt)
	}
	ws := wireSession{
		Provider:    s.Agent,
		Title:       s.Title,
		Status:      s.Status,
		StatusValue: statusValue(s.Status, s.IsArchived),
		Activity:    s.Status,
		Resource:    sessionResource(s.ID),
		SessionUUID: s.ID,
		CreatedAt:   created,
		ModifiedAt:  modified,
		Changes:     wireChangesSummary{},
		Meta:        map[string]any{"repo": s.Repo, "model": s.Model, "isArchived": s.IsArchived, "parentChatId": s.ParentChatID},
		Chats: []wireChatSummary{{
			ID:          s.ID,
			ChatUUID:    s.ID,
			Resource:    chatResource(s.ID),
			Title:       s.Title,
			Status:      s.Status,
			StatusValue: statusValue(s.Status, s.IsArchived),
			ModifiedAt:  modified,
			UpdatedAt:   s.UpdatedAt,
			Changes:     wireChangesSummary{},
			Turns:       turns,
		}},
		DefaultChat:  chatResource(s.ID),
		ID:           s.ID,
		ParentChatID: s.ParentChatID,
		Repo:         s.Repo,
		Agent:        s.Agent,
		Model:        s.Model,
		IsArchived:   s.IsArchived,
		UpdatedAt:    s.UpdatedAt,
		Turns:        turns,
	}
	return ws
}

// toWireSessions 批量转换会话列表，跳过空会话。
func toWireSessions(sessions []*Session) []wireSession {
	out := make([]wireSession, 0, len(sessions))
	for _, s := range sessions {
		if s != nil {
			out = append(out, toWireSession(s))
		}
	}
	return out
}
