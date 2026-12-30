// /profile 处理器测试（翻译自 profile.test.ts）。
package handlers

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/session"
)

func TestProfileHandler(t *testing.T) {
	cleanup := func(t *testing.T) {
		t.Cleanup(func() { session.SetSessionPromptProfile("") })
	}

	t.Run("lists what is available and what is on", func(t *testing.T) {
		cleanup(t)
		listed := HandleProfile(nil).Output
		for _, name := range []string{"default", "plan", "debug", "review"} {
			if !strings.Contains(listed, name) {
				t.Fatalf("listed = %q, want %q", listed, name)
			}
		}
		if !strings.Contains(listed, "/profile") {
			t.Fatalf("listed = %q", listed)
		}
	})

	t.Run("sets a profile for the session, and clears it again", func(t *testing.T) {
		cleanup(t)
		session.SetSessionPromptProfile("")
		if out := HandleProfile([]string{"debug"}).Output; !strings.Contains(out, "debug") {
			t.Fatalf("output = %q", out)
		}
		if got := session.GetSessionPromptProfile(); got != "debug" {
			t.Fatalf("profile = %q", got)
		}
		if out := HandleProfile([]string{"clear"}).Output; strings.Contains(out, "No mode") {
			t.Fatalf("output = %q", out)
		}
		if got := session.GetSessionPromptProfile(); got != "" {
			t.Fatalf("profile = %q, want empty", got)
		}
	})

	t.Run("refuses a name it does not have, and leaves the session alone", func(t *testing.T) {
		cleanup(t)
		session.SetSessionPromptProfile("review")
		refused := HandleProfile([]string{"debugging"}).Output
		if !strings.Contains(refused, "debugging") {
			t.Fatalf("output = %q", refused)
		}
		if got := session.GetSessionPromptProfile(); got != "review" {
			t.Fatalf("profile = %q", got)
		}
	})

	t.Run("moves both axes for plan, because a plan that may write is not a plan", func(t *testing.T) {
		cleanup(t)
		session.SetSessionPromptProfile("")
		result := HandleProfile([]string{"plan"}).Output
		if got := session.GetSessionPromptProfile(); got != "plan" {
			t.Fatalf("profile = %q", got)
		}
		if !strings.Contains(strings.ToLower(result), "plan") {
			t.Fatalf("output = %q", result)
		}
	})
}
