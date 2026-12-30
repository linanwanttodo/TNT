// 文件用途：团队内部简报测试（1:1 翻译自 intercom.test.ts）：简报写入团队运行
// 存储并广播 team.brief 代理事件。
//
// 说明：core/team/intercom.go 以可注入钩子表达会话存储与事件总线；本测试用
// 内存存储钩子模拟会话账本，并接到真实 core/protocol 事件总线上（core/session
// 的团队账本另有已落盘实现，本测试不依赖它）。事件名与字段断言与 TS 一致。
//
// 来源：extensions/cli/src/team/intercom.test.ts
package team

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/protocol"
	coreteam "github.com/linanwanttodo/TNT/internal/core/team"
)

func TestTeamIntercomPersistsAndPublishesShortMemberBrief(t *testing.T) {
	stored := map[string][]coreteam.TeamBrief{}
	previousAppend := coreteam.AppendTeamBriefHook
	previousSession := coreteam.GetTeamRunSessionIDHook
	previousPublish := coreteam.PublishAgentEventHook
	t.Cleanup(func() {
		coreteam.AppendTeamBriefHook = previousAppend
		coreteam.GetTeamRunSessionIDHook = previousSession
		coreteam.PublishAgentEventHook = previousPublish
		protocol.ResetAgentEventBus()
	})
	coreteam.AppendTeamBriefHook = func(teamRunID string, brief coreteam.TeamBrief) *coreteam.TeamBrief {
		brief.BriefID = "brief-1"
		brief.CreatedAt = "2026-01-01T00:00:00.000Z"
		stored[teamRunID] = append(stored[teamRunID], brief)
		return &brief
	}
	coreteam.GetTeamRunSessionIDHook = func(teamRunID string) string { return "session-1" }
	coreteam.PublishAgentEventHook = func(event map[string]any) {
		sessionID, _ := event["sessionId"].(string)
		turnID, _ := event["turnId"].(string)
		seq, _ := event["seq"].(int)
		timestamp, _ := event["timestamp"].(int64)
		eventType, _ := event["type"].(string)
		teamRunID, _ := event["teamRunId"].(string)
		from, _ := event["from"].(string)
		to, _ := event["to"].(string)
		briefType, _ := event["briefType"].(string)
		protocol.PublishAgentEvent(protocol.AgentEvent{
			SessionID: sessionID,
			TurnID:    turnID,
			Seq:       seq,
			Timestamp: timestamp,
			AgentEventInput: protocol.AgentEventInput{
				Type:      eventType,
				TeamRunID: teamRunID,
				From:      from,
				To:        to,
				BriefType: briefType,
			},
		})
	}

	events := []protocol.AgentEvent{}
	unsubscribe := protocol.SubscribeAgentEvents(func(event protocol.AgentEvent) {
		events = append(events, event)
	}, "")
	t.Cleanup(unsubscribe)

	const runID = "team-run-1"
	brief := coreteam.ShareTeamBrief(coreteam.TeamBriefInput{
		TeamRunID: runID,
		From:      "implementer",
		To:        "tester",
		Type:      "sync",
		Content:   "Endpoint is ready.",
	})
	if brief == nil {
		t.Fatal("brief not created")
	}
	if brief.From != "implementer" || brief.To != "tester" || brief.Content != "Endpoint is ready." {
		t.Fatalf("brief = %#v", brief)
	}
	if got := stored[runID]; len(got) != 1 {
		t.Fatalf("stored briefs = %d", len(got))
	}
	if len(events) != 1 {
		t.Fatalf("events = %d", len(events))
	}
	event := events[0]
	if event.Type != "team.brief" || event.TeamRunID != runID || event.From != "implementer" || event.To != "tester" {
		t.Fatalf("event = %#v", event)
	}
}
