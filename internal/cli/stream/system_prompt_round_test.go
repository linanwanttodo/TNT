// 系统提示词单轮状态测试：首轮重写、同文保留、追加更新及其锚点位置。
//
// 来源：extensions/cli/src/stream/systemPromptRound.test.ts
package stream_test

import (
	"strings"
	"testing"

	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
)

func newSystemPromptRoundState(previous, request *string, updates []string) *corestream.SystemPromptRoundState {
	if updates == nil {
		updates = []string{}
	}
	return &corestream.SystemPromptRoundState{Previous: previous, Request: request, Updates: updates}
}

func roundStrPtr(value string) *string { return &value }

func TestSystemPromptStateRoundMoves(t *testing.T) {
	t.Run("rewrites the field on the first round of a series", func(t *testing.T) {
		state := newSystemPromptRoundState(nil, nil, nil)
		result := corestream.AdvanceSystemPrompt(corestream.AdvanceSystemPromptInput{
			State: state, Next: "first prompt", ModelName: "test-model", CarriesInHistory: true,
		})
		if result.SystemMessage != "first prompt" {
			t.Fatalf("systemMessage = %q", result.SystemMessage)
		}
		if state.Previous == nil || *state.Previous != "first prompt" {
			t.Fatalf("previous = %v", state.Previous)
		}
		if state.Request == nil || *state.Request != "first prompt" {
			t.Fatalf("request = %v", state.Request)
		}
		if len(state.Updates) != 0 {
			t.Fatalf("updates = %#v", state.Updates)
		}
	})

	t.Run("leaves the prefix alone when the prompt did not move", func(t *testing.T) {
		state := &corestream.SystemPromptRoundState{
			Previous: roundStrPtr("same"), Request: roundStrPtr("same"), Updates: []string{"earlier"},
		}
		result := corestream.AdvanceSystemPrompt(corestream.AdvanceSystemPromptInput{
			State: state, Next: "same", ModelName: "test-model", CarriesInHistory: true,
		})
		if result.SystemMessage != "same" {
			t.Fatalf("systemMessage = %q", result.SystemMessage)
		}
		if len(state.Updates) != 1 || state.Updates[0] != "earlier" {
			t.Fatalf("updates = %#v", state.Updates)
		}
		if len(result.Warnings) != 0 {
			t.Fatalf("warnings = %#v", result.Warnings)
		}
	})

	t.Run("appends an update without rewriting the field", func(t *testing.T) {
		state := newSystemPromptRoundState(roundStrPtr("first"), roundStrPtr("first"), []string{})
		result := corestream.AdvanceSystemPrompt(corestream.AdvanceSystemPromptInput{
			State: state, Next: "second", ModelName: "test-model", CarriesInHistory: true,
		})
		if result.SystemMessage != "first" {
			t.Fatalf("systemMessage = %q", result.SystemMessage)
		}
		if len(state.Updates) != 1 || state.Updates[0] != "second" {
			t.Fatalf("updates = %#v", state.Updates)
		}
		if state.Request == nil || *state.Request != "first" {
			t.Fatalf("request = %v", state.Request)
		}
		if len(result.Warnings) != 0 {
			t.Fatalf("warnings = %#v", result.Warnings)
		}
	})

	t.Run("keeps the earlier updates array intact for the remembered header", func(t *testing.T) {
		earlier := []string{"old"}
		state := &corestream.SystemPromptRoundState{
			Previous: roundStrPtr("first"), Request: roundStrPtr("first"), Updates: earlier,
		}
		corestream.AdvanceSystemPrompt(corestream.AdvanceSystemPromptInput{
			State: state, Next: "second", ModelName: "test-model", CarriesInHistory: true,
		})
		if len(earlier) != 1 || earlier[0] != "old" {
			t.Fatalf("earlier = %#v, want [old]", earlier)
		}
	})

	t.Run("rewrites when the dialect cannot carry a second system message", func(t *testing.T) {
		state := &corestream.SystemPromptRoundState{
			Previous: roundStrPtr("first"), Request: roundStrPtr("first"), Updates: []string{"old"},
		}
		result := corestream.AdvanceSystemPrompt(corestream.AdvanceSystemPromptInput{
			State: state, Next: "second", ModelName: "test-model", CarriesInHistory: false,
		})
		if result.SystemMessage != "second" {
			t.Fatalf("systemMessage = %q", result.SystemMessage)
		}
		if len(state.Updates) != 0 {
			t.Fatalf("updates = %#v", state.Updates)
		}
		if state.Request == nil || *state.Request != "second" {
			t.Fatalf("request = %v", state.Request)
		}
		if !strings.Contains(strings.Join(result.Warnings, " "), "cached tokens rebilled") {
			t.Fatalf("warnings = %#v", result.Warnings)
		}
	})

	t.Run("still appends when the configuration asked for it, and says so", func(t *testing.T) {
		state := newSystemPromptRoundState(roundStrPtr("first"), roundStrPtr("first"), []string{})
		supports := true
		result := corestream.AdvanceSystemPrompt(corestream.AdvanceSystemPromptInput{
			State: state, Next: "second", ModelName: "test-model",
			SupportsInHistoryUpdate: &supports, CarriesInHistory: false,
		})
		if len(state.Updates) != 1 || state.Updates[0] != "second" {
			t.Fatalf("updates = %#v", state.Updates)
		}
		if !strings.Contains(strings.Join(result.Warnings, " "), "not known to carry") {
			t.Fatalf("warnings = %#v", result.Warnings)
		}
	})

	t.Run("names the section that moved rather than the whole prompt", func(t *testing.T) {
		previous := "<base>\n</base>\n<context name=\"userRules\">old</context>"
		next := "<base>\n</base>\n<context name=\"userRules\">new</context>"
		state := &corestream.SystemPromptRoundState{
			Previous: &previous, Request: &previous, Updates: []string{},
		}
		result := corestream.AdvanceSystemPrompt(corestream.AdvanceSystemPromptInput{
			State: state, Next: next, ModelName: "test-model", CarriesInHistory: false,
		})
		if !strings.Contains(strings.Join(result.Warnings, " "), "userRules rewritten") {
			t.Fatalf("warnings = %#v", result.Warnings)
		}
	})
}

func TestWhereInHistoryUpdateIsProduced(t *testing.T) {
	t.Run("records the history position the round appended it at", func(t *testing.T) {
		state := newSystemPromptRoundState(roundStrPtr("first"), roundStrPtr("first"), []string{})
		historyLength := 7
		corestream.AdvanceSystemPrompt(corestream.AdvanceSystemPromptInput{
			State: state, Next: "second", ModelName: "test-model", CarriesInHistory: true, HistoryLength: &historyLength,
		})
		if len(state.Updates) != 1 || state.Updates[0] != "second" {
			t.Fatalf("updates = %#v", state.Updates)
		}
		if len(state.UpdateAnchors) != 1 || state.UpdateAnchors[0] != 7 {
			t.Fatalf("updateAnchors = %#v", state.UpdateAnchors)
		}
	})

	t.Run("keeps the two arrays aligned when more updates arrive", func(t *testing.T) {
		state := &corestream.SystemPromptRoundState{
			Previous: roundStrPtr("first"), Request: roundStrPtr("first"),
			Updates: []string{"old"}, UpdateAnchors: []int{3},
		}
		corestream.AppendSystemPromptUpdates(state, []string{"one", "two"}, 9)
		if !equalStrings(state.Updates, []string{"old", "one", "two"}) {
			t.Fatalf("updates = %#v", state.Updates)
		}
		if len(state.UpdateAnchors) != 3 || state.UpdateAnchors[0] != 3 || state.UpdateAnchors[1] != 9 || state.UpdateAnchors[2] != 9 {
			t.Fatalf("updateAnchors = %#v", state.UpdateAnchors)
		}
	})

	t.Run("re-points every update after a history rewrite", func(t *testing.T) {
		state := &corestream.SystemPromptRoundState{
			Previous: roundStrPtr("first"), Request: roundStrPtr("first"),
			Updates: []string{"one", "two"}, UpdateAnchors: []int{2, 5},
		}
		corestream.ReanchorSystemPromptUpdates(state, 1)
		if len(state.UpdateAnchors) != 2 || state.UpdateAnchors[0] != 1 || state.UpdateAnchors[1] != 1 {
			t.Fatalf("updateAnchors = %#v", state.UpdateAnchors)
		}
		if !equalStrings(state.Updates, []string{"one", "two"}) {
			t.Fatalf("updates = %#v", state.Updates)
		}
	})

	t.Run("does nothing to a series with no updates", func(t *testing.T) {
		state := newSystemPromptRoundState(nil, nil, nil)
		corestream.ReanchorSystemPromptUpdates(state, 4)
		if len(state.Updates) != 0 {
			t.Fatalf("updates = %#v", state.Updates)
		}
		if state.UpdateAnchors != nil {
			t.Fatalf("updateAnchors = %#v, want nil", state.UpdateAnchors)
		}
	})
}
