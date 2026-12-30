// 用户简报（user brief）在请求中的位置测试：落在历史末尾、用户消息之前，不改动系统字段与工具。
//
// 来源：extensions/cli/src/stream/userBriefPlacement.test.ts
package stream_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/agent"
	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

const placementUserText = "Fix the loader crash in src/parser.ts. It must fall back to defaults and `npm test` must pass."
const placementSystem = "SYSTEM PROMPT"

var placementTools = []core.Tool{{
	Type: "function",
	Function: core.ToolFunction{
		Name:        "Read",
		Description: "Read a file",
		Parameters:  map[string]any{"type": "object", "properties": map[string]any{}},
	},
}}

func placementBaseHistory(t *testing.T) []core.ChatHistoryItem {
	t.Helper()
	history, err := util.ConvertToUnifiedHistory([]util.ChatCompletionMessageParam{
		{Role: "user", Content: "Earlier request about the docs."},
		{Role: "assistant", Content: "Done."},
		{Role: "user", Content: placementUserText},
	})
	if err != nil {
		t.Fatalf("convert history: %v", err)
	}
	return history
}

func placementHash(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func placementContent(message util.ChatCompletionMessageParam) string {
	text, _ := message.Content.(string)
	return text
}

func TestUserBriefInRequest(t *testing.T) {
	t.Run("lands after the history and immediately before the user message", func(t *testing.T) {
		base := placementBaseHistory(t)
		enabled := true
		briefed, _, _ := agent.WithUserBrief(base, agent.UserBriefContext{Enabled: &enabled})
		messages := corestream.ComposeRequestMessages(corestream.ComposeRequestMessagesOptions{
			ChatHistory: briefed, SystemMessage: placementSystem,
		})
		if len(messages) != len(base)+2 {
			t.Fatalf("messages = %d, want %d", len(messages), len(base)+2)
		}
		if messages[0].Role != "system" || placementContent(messages[0]) != placementSystem {
			t.Fatalf("messages[0] = %+v", messages[0])
		}
		if messages[1].Role != "user" || placementContent(messages[1]) != "Earlier request about the docs." {
			t.Fatalf("messages[1] = %+v", messages[1])
		}
		if messages[2].Role != "assistant" || placementContent(messages[2]) != "Done." {
			t.Fatalf("messages[2] = %+v", messages[2])
		}
		if messages[3].Role != "user" || !agent.IsUserBriefContent(placementContent(messages[3])) {
			t.Fatalf("messages[3] = %+v", messages[3])
		}
		if messages[4].Role != "user" || placementContent(messages[4]) != placementUserText {
			t.Fatalf("messages[4] = %+v", messages[4])
		}
	})

	t.Run("sends the identical request when the toggle is off", func(t *testing.T) {
		base := placementBaseHistory(t)
		without := corestream.ComposeRequestMessages(corestream.ComposeRequestMessagesOptions{
			ChatHistory: base, SystemMessage: placementSystem,
		})
		disabled := false
		off, _, _ := agent.WithUserBrief(base, agent.UserBriefContext{Enabled: &disabled})
		after := corestream.ComposeRequestMessages(corestream.ComposeRequestMessagesOptions{
			ChatHistory: off, SystemMessage: placementSystem,
		})
		if !reflect.DeepEqual(after, without) {
			t.Fatalf("after = %#v, want %#v", after, without)
		}
	})

	t.Run("keeps the system and tool hashes unchanged", func(t *testing.T) {
		base := placementBaseHistory(t)
		before := corestream.ComposeRequestMessages(corestream.ComposeRequestMessagesOptions{
			ChatHistory: base, SystemMessage: placementSystem,
		})
		enabled := true
		briefed, _, _ := agent.WithUserBrief(base, agent.UserBriefContext{Enabled: &enabled})
		after := corestream.ComposeRequestMessages(corestream.ComposeRequestMessagesOptions{
			ChatHistory: briefed, SystemMessage: placementSystem,
		})
		if placementHash(t, map[string]any{"system": before[0], "tools": placementTools}) !=
			placementHash(t, map[string]any{"system": after[0], "tools": placementTools}) {
			t.Fatal("system or tool hash changed")
		}
		var systems []util.ChatCompletionMessageParam
		for _, message := range after {
			if message.Role == "system" {
				systems = append(systems, message)
			}
		}
		if len(systems) != 1 || !reflect.DeepEqual(systems[0], before[0]) {
			t.Fatalf("system messages = %#v", systems)
		}
	})

	t.Run("does not move on a later round", func(t *testing.T) {
		base := placementBaseHistory(t)
		enabled := true
		briefed, _, _ := agent.WithUserBrief(base, agent.UserBriefContext{Enabled: &enabled})
		roundOne := corestream.ComposeRequestMessages(corestream.ComposeRequestMessagesOptions{
			ChatHistory: briefed, SystemMessage: placementSystem,
		})
		working, err := util.ConvertToUnifiedHistory([]util.ChatCompletionMessageParam{
			{Role: "assistant", Content: "working"},
		})
		if err != nil {
			t.Fatalf("convert working message: %v", err)
		}
		roundTwoHistory := append(append([]core.ChatHistoryItem{}, briefed...), working...)
		roundTwo := corestream.ComposeRequestMessages(corestream.ComposeRequestMessagesOptions{
			ChatHistory: roundTwoHistory, SystemMessage: placementSystem,
		})
		if !reflect.DeepEqual(roundTwo[:len(roundOne)], roundOne) {
			t.Fatalf("prefix moved: roundTwo[:%d] = %#v, want %#v", len(roundOne), roundTwo[:len(roundOne)], roundOne)
		}
	})
}
