// 文件说明：测试会话列表与回合查询接口返回的传输结构字段是否完整且兼容新旧协议。
package hub

import (
	"encoding/json"
	"testing"

	"github.com/linanwanttodo/TNT/internal/server/protocol"
)

// TestListSessionsWireShape 校验会话列表项同时包含真实 AHP 字段与旧版兼容字段。
func TestListSessionsWireShape(t *testing.T) {
	h := newTestHub(t)

	resp := call(t, h, protocol.MethodListSessions, nil)
	if resp.Error != nil {
		t.Fatalf("listSessions failed: %+v", resp.Error)
	}
	raw, err := json.Marshal(resp)
	if err != nil {
		t.Fatalf("marshal response: %v", err)
	}
	var decoded struct {
		Result struct {
			Items []map[string]any `json:"items"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if len(decoded.Result.Items) == 0 {
		t.Fatalf("expected sessions")
	}
	s := decoded.Result.Items[0]
	id, _ := s["id"].(string)
	if id == "" {
		t.Fatalf("legacy id missing: %v", s)
	}

	// 校验真实 AHP 会话摘要字段齐全。
	for _, key := range []string{
		"provider", "title", "status", "statusValue", "activity", "resource",
		"sessionUuid", "createdAt", "modifiedAt", "changes", "meta",
		"chats", "defaultChat",
	} {
		if _, ok := s[key]; !ok {
			t.Fatalf("session missing real protocol field %q: %v", key, s)
		}
	}
	if got := s["resource"]; got != protocol.ChannelSession+id {
		t.Fatalf("resource = %v, want %s", got, protocol.ChannelSession+id)
	}
	if got := s["sessionUuid"]; got != id {
		t.Fatalf("sessionUuid = %v, want %s", got, id)
	}
	if got := s["defaultChat"]; got != protocol.ChannelChat+id {
		t.Fatalf("defaultChat = %v, want %s", got, protocol.ChannelChat+id)
	}
	if _, ok := s["createdAt"].(string); !ok {
		t.Fatalf("createdAt is not a string: %v", s["createdAt"])
	}

	// 校验旧版兼容字段齐全。
	for _, key := range []string{"id", "repo", "agent", "model", "updatedAt", "turns"} {
		if _, ok := s[key]; !ok {
			t.Fatalf("session missing legacy field %q", key)
		}
	}

	// 校验默认聊天摘要的资源标识与 UUID 字段。
	chats, ok := s["chats"].([]any)
	if !ok || len(chats) == 0 {
		t.Fatalf("chats missing or empty: %v", s["chats"])
	}
	chat := chats[0].(map[string]any)
	for _, key := range []string{"resource", "chatUuid", "title", "status", "modifiedAt", "turns"} {
		if _, ok := chat[key]; !ok {
			t.Fatalf("chat summary missing %q: %v", key, chat)
		}
	}
	if got := chat["resource"]; got != protocol.ChannelChat+id {
		t.Fatalf("chat resource = %v, want %s", got, protocol.ChannelChat+id)
	}
	if got := chat["chatUuid"]; got != id {
		t.Fatalf("chatUuid = %v, want %s", got, id)
	}

	// 校验回合同时包含新协议的 message/responseParts 与旧版字段。
	turns, ok := s["turns"].([]any)
	if !ok || len(turns) == 0 {
		t.Fatalf("turns missing or empty: %v", s["turns"])
	}
	turn := turns[0].(map[string]any)
	for _, key := range []string{
		"id", "startedAt", "message", "responseParts", "state",
		"role", "text", "createdAt",
	} {
		if _, ok := turn[key]; !ok {
			t.Fatalf("turn missing %q: %v", key, turn)
		}
	}
	msg, ok := turn["message"].(map[string]any)
	if !ok || msg["text"] == nil {
		t.Fatalf("turn message shape invalid: %v", turn["message"])
	}
	if _, ok := msg["origin"].(map[string]any); !ok {
		t.Fatalf("turn message origin invalid: %v", msg)
	}
	if _, ok := turn["responseParts"].([]any); !ok {
		t.Fatalf("turn responseParts invalid: %v", turn["responseParts"])
	}
}

// TestFetchTurnsWireShape 校验按聊天频道拉取回合接口返回的字段结构。
func TestFetchTurnsWireShape(t *testing.T) {
	h := newTestHub(t)
	resp := call(t, h, protocol.MethodListSessions, nil)
	if resp.Error != nil {
		t.Fatalf("listSessions failed: %+v", resp.Error)
	}
	items := resp.Result.(map[string]any)["items"].([]any)
	firstSession := items[0].(map[string]any)
	id, _ := firstSession["id"].(string)
	if id == "" {
		t.Fatalf("session has no id")
	}

	// 使用聊天频道请求回合列表并验证内容与游标字段。
	resp = call(t, h, protocol.MethodFetchTurns, map[string]any{"channel": protocol.ChannelChat + id})
	if resp.Error != nil {
		t.Fatalf("fetchTurns failed: %+v", resp.Error)
	}
	result := resp.Result.(map[string]any)
	turns := result["turns"].([]any)
	if len(turns) == 0 {
		t.Fatalf("expected turns")
	}
	first := turns[0].(map[string]any)
	if first["role"] != "user" || first["text"] == "" {
		t.Fatalf("legacy turn fields mismatch: %v", first)
	}
	if _, ok := first["message"].(map[string]any); !ok {
		t.Fatalf("real message object missing: %v", first)
	}
	if _, ok := first["responseParts"].([]any); !ok {
		t.Fatalf("real responseParts missing: %v", first)
	}
	if _, ok := result["turnsNextCursor"]; !ok {
		t.Fatalf("turnsNextCursor missing: %v", result)
	}
}
