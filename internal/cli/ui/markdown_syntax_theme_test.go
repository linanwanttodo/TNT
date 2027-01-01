// 围栏代码块按传入的语法主题着色（而不是固定默认主题）。
package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

func TestMarkdownFenceUsesSyntaxTheme(t *testing.T) {
	previous := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI)
	t.Cleanup(func() { lipgloss.SetColorProfile(previous) })

	content := "```js\nconst x = 1\n```"
	first := MarkdownDefaultTheme
	first.Keyword = "red"
	first.Number = "green"
	second := MarkdownDefaultTheme
	second.Keyword = "blue"
	second.Number = "yellow"
	firstOut := RenderMarkdownString(content, &first)
	secondOut := RenderMarkdownString(content, &second)
	if firstOut == secondOut {
		t.Fatalf("fence colours did not follow the syntax theme: %q", firstOut)
	}
	if !strings.Contains(firstOut, "\x1b[") {
		t.Fatalf("expected coloured fence output, got %q", firstOut)
	}
}
