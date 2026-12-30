// 团队内部简报（intercom）：把成员间的简报写进团队运行会话，并广播
// `team.brief` 代理事件。
//
// 会话存储与事件总线由其他批次移植；这里以可注入钩子表达，接线时设置
// AppendTeamBriefHook / PublishAgentEventHook 即可（未接线时安全空转）。
//
// 来源：core/team/intercom.ts
package team

import "time"

// TeamBrief 是团队内的一条简报（对应 core/index.d.ts 的 TeamBrief）。
type TeamBrief struct {
	BriefID   string `json:"briefId"`
	From      string `json:"from"`
	To        string `json:"to"`
	Type      string `json:"type"`
	Content   string `json:"content"`
	CreatedAt string `json:"createdAt"`
}

// TeamBriefInput 是分享一条简报的入参。
type TeamBriefInput struct {
	TeamRunID string
	From      string
	To        string
	Type      string
	Content   string
}

var (
	// AppendTeamBriefHook 对应 session.AppendTeamBrief；返回 nil 表示未写入。
	AppendTeamBriefHook func(teamRunID string, brief TeamBrief) *TeamBrief
	// GetTeamRunSessionIDHook 对应 session.GetTeamRunSessionId。
	GetTeamRunSessionIDHook func(teamRunID string) string
	// GetCurrentSessionIDHook 对应 session.GetCurrentSession().sessionId。
	GetCurrentSessionIDHook func() string
	// PublishAgentEventHook 对应 protocol.PublishAgentEvent。
	PublishAgentEventHook func(event map[string]any)
)

// ShareTeamBrief 写入一条简报并广播事件；简报未写入时返回 nil。
func ShareTeamBrief(input TeamBriefInput) *TeamBrief {
	if AppendTeamBriefHook == nil {
		return nil
	}
	brief := AppendTeamBriefHook(input.TeamRunID, TeamBrief{
		From:    input.From,
		To:      input.To,
		Type:    input.Type,
		Content: input.Content,
	})
	if brief == nil {
		return nil
	}
	sessionID := ""
	if GetTeamRunSessionIDHook != nil {
		sessionID = GetTeamRunSessionIDHook(input.TeamRunID)
	}
	if sessionID == "" && GetCurrentSessionIDHook != nil {
		sessionID = GetCurrentSessionIDHook()
	}
	if PublishAgentEventHook != nil {
		PublishAgentEventHook(map[string]any{
			"type":      "team.brief",
			"sessionId": sessionID,
			"turnId":    input.TeamRunID,
			"seq":       1,
			"timestamp": time.Now().UnixMilli(),
			"teamRunId": input.TeamRunID,
			"from":      brief.From,
			"to":        brief.To,
			"briefType": brief.Type,
			"content":   brief.Content,
		})
	}
	return brief
}
