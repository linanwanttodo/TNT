// `/meeting` 参数解析测试。
//
// 来源：extensions/cli/src/meeting/parse.test.ts
package meeting

import (
	"reflect"
	"testing"
)

func TestParseMeetingCommand(t *testing.T) {
	t.Run("opens with the default panel and round limit", func(t *testing.T) {
		got := ParseMeetingCommand([]string{"why", "is", "CI", "red"})
		if got.Kind != "start" || got.Topic != "why is CI red" {
			t.Fatalf("got %+v", got)
		}
		if !reflect.DeepEqual(got.Members, []string{"explore", "verification", "research"}) {
			t.Fatalf("members = %v", got.Members)
		}
		if got.MaxRounds != 6 || got.MaxUsd != nil || got.MaxTokens != nil || !got.Isolate || got.Wait {
			t.Fatalf("unexpected start defaults: %+v", got)
		}
	})

	t.Run("reads members, rounds, budget and tokens in both flag forms", func(t *testing.T) {
		got := ParseMeetingCommand([]string{
			"--members=explore,debug", "ship", "it?", "--rounds", "3",
			"--budget=1.5", "--tokens", "50000", "--wait",
		})
		if got.Kind != "start" || got.Topic != "ship it?" {
			t.Fatalf("got %+v", got)
		}
		if !reflect.DeepEqual(got.Members, []string{"explore", "debug"}) || got.MaxRounds != 3 {
			t.Fatalf("members/rounds = %+v", got)
		}
		if got.MaxUsd == nil || *got.MaxUsd != 1.5 || got.MaxTokens == nil || *got.MaxTokens != 50000 || !got.Isolate || !got.Wait {
			t.Fatalf("limits = %+v", got)
		}
	})

	t.Run("parses the subcommands", func(t *testing.T) {
		cases := []struct {
			args []string
			kind string
		}{
			{[]string{}, "status"},
			{[]string{"status"}, "status"},
			{[]string{"stop"}, "stop"},
			{[]string{"stop", "explore"}, "stop"},
			{[]string{"review"}, "review"},
			{[]string{"summary", "--wait"}, "summary"},
			{[]string{"say", "@explore", "dig", "deeper"}, "say"},
		}
		for _, tc := range cases {
			if got := ParseMeetingCommand(tc.args); got.Kind != tc.kind {
				t.Fatalf("args %v -> kind %q, want %q", tc.args, got.Kind, tc.kind)
			}
		}
		if got := ParseMeetingCommand([]string{"stop", "explore"}); got.Member != "explore" {
			t.Fatalf("stop member = %q", got.Member)
		}
		if got := ParseMeetingCommand([]string{"review"}); got.Wait {
			t.Fatal("review default should not wait")
		}
		if got := ParseMeetingCommand([]string{"summary", "--wait"}); !got.Wait {
			t.Fatal("summary --wait should wait")
		}
		got := ParseMeetingCommand([]string{"say", "@explore", "dig", "deeper"})
		if got.Text != "@explore dig deeper" || got.Wait {
			t.Fatalf("say = %+v", got)
		}
	})

	t.Run("rejects malformed limits instead of guessing", func(t *testing.T) {
		cases := [][]string{
			{"topic", "--rounds", "0"},
			{"topic", "--rounds", "99"},
			{"topic", "--rounds", "many"},
			{"topic", "--budget", "-1"},
			{"topic", "--tokens", "1.5"},
			{"topic", "--members", ","},
			{"topic", "--bogus", "x"},
			{"--rounds", "3"},
			{"say"},
		}
		for _, args := range cases {
			if got := ParseMeetingCommand(args); got.Kind != "error" {
				t.Errorf("args %v -> kind %q, want error", args, got.Kind)
			}
		}
	})
}

func TestParseMeetingCommandPhase2(t *testing.T) {
	t.Run("parses external members, --shared, merge and permission commands", func(t *testing.T) {
		start := ParseMeetingCommand([]string{"topic", "--members", "explore,acp:ext-agent", "--shared"})
		if start.Kind != "start" {
			t.Fatalf("kind = %q", start.Kind)
		}
		if !reflect.DeepEqual(start.Members, []string{"explore", "acp:ext-agent"}) || start.Isolate {
			t.Fatalf("start = %+v", start)
		}
		if got := ParseMeetingCommand([]string{"merge", "ext-agent"}); got.Kind != "merge" || got.Member != "ext-agent" || got.Confirm {
			t.Fatalf("merge = %+v", got)
		}
		if got := ParseMeetingCommand([]string{"merge", "ext-agent", "--confirm"}); got.Kind != "merge" || got.Member != "ext-agent" || !got.Confirm {
			t.Fatalf("merge --confirm = %+v", got)
		}
		if got := ParseMeetingCommand([]string{"permissions"}); got.Kind != "permissions" {
			t.Fatalf("permissions = %+v", got)
		}
		if got := ParseMeetingCommand([]string{"approve", "perm-1"}); got.Kind != "approve" || got.RequestID != "perm-1" || got.OptionID != nil {
			t.Fatalf("approve = %+v", got)
		}
		if got := ParseMeetingCommand([]string{"deny", "perm-1"}); got.Kind != "deny" || got.RequestID != "perm-1" {
			t.Fatalf("deny = %+v", got)
		}
		if got := ParseMeetingCommand([]string{"start", "topic", "--isolate=false"}); got.Kind != "error" {
			t.Fatalf("isolate=false should be an error, got %+v", got)
		}
		if got := ParseMeetingCommand([]string{"start", "topic", "--isolate"}); got.Kind != "start" {
			t.Fatalf("isolate flag = %+v", got)
		}
		if got := ParseMeetingCommand([]string{"merge"}); got.Kind != "error" {
			t.Fatalf("merge without member should error: %+v", got)
		}
		if got := ParseMeetingCommand([]string{"approve"}); got.Kind != "error" {
			t.Fatalf("approve without id should error: %+v", got)
		}
	})
}
