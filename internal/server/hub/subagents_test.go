// 文件说明：测试子代理会话的创建、列表过滤、状态事件、销毁通知与随父会话清理。
package hub

import (
	"sync"
	"testing"

	"github.com/linanwanttodo/TNT/internal/server/protocol"
)

// 收集事件钩子，便于断言子代理事件内容与频道归属。
type eventCollector struct {
	mu     sync.Mutex
	events []protocol.Event
}

// add 追加一条广播事件。
func (c *eventCollector) add(ev protocol.Event) {
	c.mu.Lock()
	c.events = append(c.events, ev)
	c.mu.Unlock()
}

// byMethod 返回指定方法名的事件列表。
func (c *eventCollector) byMethod(method string) []protocol.Event {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]protocol.Event, 0)
	for _, ev := range c.events {
		if ev.Method == method {
			out = append(out, ev)
		}
	}
	return out
}

// TestSubagentCreateAndList 验证父子会话的创建、过滤查询与 started 事件。
func TestSubagentCreateAndList(t *testing.T) {
	h := newTestHub(t)
	col := &eventCollector{}
	h.SetEventHook(col.add)

	parentID := sessionIDFrom(t, call(t, h, protocol.MethodCreateSession, map[string]any{"prompt": "parent task"}))
	childResp := call(t, h, protocol.MethodCreateSession, map[string]any{
		"prompt":       "child task",
		"parentChatId": parentID,
		"agent":        "codex",
	})
	childID := sessionIDFrom(t, childResp)
	if childID == parentID {
		t.Fatalf("child id equals parent id")
	}

	// 后续普通查询只返回顶层会话，子会话通过父会话过滤返回
	top := call(t, h, protocol.MethodListSessions, nil)
	items := top.Result.(map[string]any)["items"].([]any)
	for _, raw := range items {
		s := raw.(map[string]any)
		if s["id"] == childID {
			t.Fatalf("child session leaked into top-level list")
		}
	}
	children := call(t, h, protocol.MethodListSessions, map[string]any{"parentChatId": parentID})
	childItems := children.Result.(map[string]any)["items"].([]any)
	if len(childItems) != 1 {
		t.Fatalf("children count = %d, want 1", len(childItems))
	}
	child := childItems[0].(map[string]any)
	if child["id"] != childID {
		t.Fatalf("child id = %v, want %s", child["id"], childID)
	}
	if child["parentChatId"] != parentID {
		t.Fatalf("wire parentChatId = %v, want %s", child["parentChatId"], parentID)
	}

	// 父频道应收到 subagent/started 事件
	started := col.byMethod("subagent/started")
	if len(started) != 1 {
		t.Fatalf("subagent/started events = %d, want 1", len(started))
	}
	if got := eventChannel(started[0]); got != protocol.ChannelChat+parentID {
		t.Fatalf("started channel = %q, want %q", got, protocol.ChannelChat+parentID)
	}
	sub, _ := started[0].Params["subagent"].(map[string]any)
	if sub == nil || sub["id"] != childID {
		t.Fatalf("started subagent payload invalid: %#v", started[0].Params)
	}

	// 不存在的父会话应被拒绝
	bad := call(t, h, protocol.MethodCreateSession, map[string]any{"prompt": "orphan", "parentChatId": "no-such-parent"})
	if code := responseErrorCode(t, bad); code != protocol.ErrSessionNotFound {
		t.Fatalf("unknown parent code = %d, want %d", code, protocol.ErrSessionNotFound)
	}
}

// TestSubagentStatusEvents 验证子会话状态变化会同步到父频道的 updated/finished 事件。
func TestSubagentStatusEvents(t *testing.T) {
	h := newTestHub(t)
	col := &eventCollector{}
	h.SetEventHook(col.add)

	parentID := sessionIDFrom(t, call(t, h, protocol.MethodCreateSession, map[string]any{"prompt": "parent"}))
	childID := sessionIDFrom(t, call(t, h, protocol.MethodCreateSession, map[string]any{"prompt": "child", "parentChatId": parentID}))

	// 开始一轮对话：状态变为 running，应触发 updated
	if _, err := h.prepareTurn(childID, "do work"); err != nil {
		t.Fatalf("prepareTurn: %v", err)
	}
	updated := col.byMethod("subagent/updated")
	if len(updated) == 0 {
		t.Fatalf("expected subagent/updated after prepareTurn")
	}
	last := updated[len(updated)-1]
	if got := eventChannel(last); got != protocol.ChannelChat+parentID {
		t.Fatalf("updated channel = %q, want %q", got, protocol.ChannelChat+parentID)
	}
	sub, _ := last.Params["subagent"].(map[string]any)
	if sub["status"] != "running" {
		t.Fatalf("updated status = %v, want running", sub["status"])
	}

	// 等待输入：状态变为 waiting_for_input，应触发 updated
	resp := call(t, h, protocol.MethodDispatchAction, map[string]any{
		"channel": protocol.ChannelChat + childID,
		"action":  map[string]any{"type": "requestInput", "requestId": "r-1", "request": map[string]any{"message": "confirm?"}},
	})
	if resp.Error != nil {
		t.Fatalf("requestInput failed: %+v", resp.Error)
	}
	updated = col.byMethod("subagent/updated")
	last = updated[len(updated)-1]
	sub, _ = last.Params["subagent"].(map[string]any)
	if sub["status"] != "waiting_for_input" {
		t.Fatalf("updated status = %v, want waiting_for_input", sub["status"])
	}

	// 完成本轮：应触发 finished，且状态回到 idle
	h.finishTurn(childID, "turn-1", "done")
	finished := col.byMethod("subagent/finished")
	if len(finished) != 1 {
		t.Fatalf("subagent/finished events = %d, want 1", len(finished))
	}
	if got := eventChannel(finished[0]); got != protocol.ChannelChat+parentID {
		t.Fatalf("finished channel = %q, want %q", got, protocol.ChannelChat+parentID)
	}
	finSub, _ := finished[0].Params["subagent"].(map[string]any)
	if finSub["status"] != "idle" {
		t.Fatalf("finished status = %v, want idle", finSub["status"])
	}
}

// TestSubagentDisposeNotifiesParent 验证删除子会话时父频道收到 finished 事件。
func TestSubagentDisposeNotifiesParent(t *testing.T) {
	h := newTestHub(t)
	col := &eventCollector{}
	h.SetEventHook(col.add)

	parentID := sessionIDFrom(t, call(t, h, protocol.MethodCreateSession, map[string]any{"prompt": "parent"}))
	childID := sessionIDFrom(t, call(t, h, protocol.MethodCreateSession, map[string]any{"prompt": "child", "parentChatId": parentID}))

	resp := call(t, h, protocol.MethodDisposeSession, map[string]any{"session": childID})
	if resp.Error != nil {
		t.Fatalf("dispose child failed: %+v", resp.Error)
	}
	if got := len(col.byMethod("subagent/finished")); got != 1 {
		t.Fatalf("subagent/finished events = %d, want 1", got)
	}
}

// TestSubagentRemovedWithParent 验证删除父会话会一并清理其子会话。
func TestSubagentRemovedWithParent(t *testing.T) {
	h := newTestHub(t)

	parentID := sessionIDFrom(t, call(t, h, protocol.MethodCreateSession, map[string]any{"prompt": "parent"}))
	childID := sessionIDFrom(t, call(t, h, protocol.MethodCreateSession, map[string]any{"prompt": "child", "parentChatId": parentID}))

	resp := call(t, h, protocol.MethodDisposeSession, map[string]any{"session": parentID})
	if resp.Error != nil {
		t.Fatalf("dispose parent failed: %+v", resp.Error)
	}
	h.mu.Lock()
	_, parentStillThere := h.sessions[parentID]
	_, childStillThere := h.sessions[childID]
	h.mu.Unlock()
	if parentStillThere || childStillThere {
		t.Fatalf("parent/child still present after dispose: parent=%v child=%v", parentStillThere, childStillThere)
	}
}
