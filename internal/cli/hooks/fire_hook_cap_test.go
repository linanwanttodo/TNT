// Hook 上下文预算测试：短上下文原样保留、整本手册被截断、内联技能提醒被压缩、逐提示预算更小。
//
// 来源：extensions/cli/src/hooks/fireHook.cap.test.ts
package hooks

import (
	"strings"
	"testing"

	corehooks "github.com/linanwanttodo/TNT/internal/core/hooks"
)

func TestCapHookContextLeavesShortContextUntouched(t *testing.T) {
	note := "<EXTREMELY_IMPORTANT>You have superpowers.</EXTREMELY_IMPORTANT>"
	if got := corehooks.CapHookContext(note); got != note {
		t.Fatalf("short note changed: %q", got)
	}
}

func TestCapHookContextTruncatesLongManual(t *testing.T) {
	manual := strings.Repeat("x", 50_000)
	capped := corehooks.CapHookContext(manual)
	if len(capped) >= len(manual) {
		t.Fatalf("expected truncation, got length %d", len(capped))
	}
	if !strings.Contains(capped, "hook context truncated") {
		t.Errorf("missing truncation marker: %q", capped[max(0, len(capped)-200):])
	}
	if !strings.Contains(capped, "Skills tool") {
		t.Errorf("missing Skills tool pointer")
	}
}

func TestCapHookContextKeepsTruncationPointInsideBudget(t *testing.T) {
	capped := corehooks.CapHookContext(strings.Repeat("y", 10_000))
	// 预算加上标记，再给提示行留点余量。
	if len(capped) >= 4200 {
		t.Fatalf("capped length = %d, want < 4200", len(capped))
	}
}

func TestCompactSkillReminderReplacesInlinedSkillManual(t *testing.T) {
	manual := strings.Join([]string{
		"<system-reminder>",
		"**Below is the full content of your 'superpowers:using-superpowers' skill**",
		"Use when starting any conversation - establishes how to find and use skills,",
		"requiring skill invocation before ANY response including clarifying questions.",
		"If you think there is even a 1% chance a skill might apply, you ABSOLUTELY MUST invoke the skill.",
		strings.Repeat(" ", 1400),
		"</system-reminder>",
	}, "\n")
	compact := corehooks.CompactSkillReminder(manual)
	if len(compact) >= 300 {
		t.Fatalf("compact length = %d, want < 300", len(compact))
	}
	if !strings.Contains(compact, "Skills are available") {
		t.Errorf("missing skills pointer")
	}
	if !strings.Contains(compact, "Background context") {
		t.Errorf("missing background context note")
	}
	if strings.Contains(compact, "ABSOLUTELY MUST") {
		t.Errorf("manual content leaked into compact reminder")
	}
}

func TestCompactSkillReminderLeavesOrdinaryContextAlone(t *testing.T) {
	note := "Session started in /tmp with model X"
	if got := corehooks.CompactSkillReminder(note); got != note {
		t.Fatalf("ordinary note changed: %q", got)
	}
}

func TestPerPromptHookContextBudgetIsSmaller(t *testing.T) {
	long := strings.Repeat("x", 5000)
	capped := corehooks.CapHookContext(long, 1000)
	if !strings.Contains(capped, "truncated at 1000 characters") {
		t.Errorf("expected 1000-char truncation notice")
	}
	if !strings.HasPrefix(capped, strings.Repeat("x", 1000)) {
		t.Errorf("expected head of 1000 x's preserved")
	}
	if !strings.Contains(corehooks.CapHookContext(long), "truncated at 4000 characters") {
		t.Errorf("expected default 4000-char truncation notice")
	}
}
