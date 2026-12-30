// 顶部边框与普通横线的形状测试。
// 来源：extensions/cli/src/ui/utils/borderLine.test.ts
package utils

import (
	"strings"
	"testing"
)

func buildBorderLine(width int, label string) (ComposerBorder, string) {
	border := ComposeTopBorder(width, label)
	return border, border.Prefix + border.Label + border.Suffix
}

func TestComposeTopBorderEmbedsLabel(t *testing.T) {
	_, line := buildBorderLine(20, "[plan]")
	if !strings.HasPrefix(line, "─[plan]") {
		t.Fatalf("line = %q, want prefix ─[plan]", line)
	}
	if !strings.HasSuffix(line, "─") {
		t.Fatalf("line = %q, want suffix ─", line)
	}
	if len([]rune(line)) != 20 {
		t.Fatalf("line width = %d, want 20", len([]rune(line)))
	}
	rest := []rune(line)[len([]rune("─[plan]")):]
	if len(rest) != 13 {
		t.Fatalf("rest width = %d, want 13", len(rest))
	}
	if strings.ReplaceAll(string(rest), "─", "") != "" {
		t.Fatalf("rest = %q, want only rule chars", string(rest))
	}
}

func TestComposeTopBorderPlainRule(t *testing.T) {
	_, line := buildBorderLine(12, "")
	if len([]rune(line)) != 12 {
		t.Fatalf("line width = %d, want 12", len([]rune(line)))
	}
	if strings.ReplaceAll(line, "─", "") != "" {
		t.Fatalf("line = %q, want only rule chars", line)
	}
}

func TestComposeTopBorderGrowsForTinyTerminal(t *testing.T) {
	border, line := buildBorderLine(4, "[auto]")
	if border.Width != 7 {
		t.Fatalf("width = %d, want 7", border.Width)
	}
	if len([]rune(line)) != 7 {
		t.Fatalf("line width = %d, want 7", len([]rune(line)))
	}
	if !strings.HasPrefix(line, "─[auto]") {
		t.Fatalf("line = %q, want prefix ─[auto]", line)
	}
}

func TestComposeRule(t *testing.T) {
	if got := ComposeRule(5); got != "─────" {
		t.Fatalf("ComposeRule(5) = %q", got)
	}
	if got := ComposeRule(0); got != "─" {
		t.Fatalf("ComposeRule(0) = %q", got)
	}
}
