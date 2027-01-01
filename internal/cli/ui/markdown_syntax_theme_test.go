// 围栏代码块按传入的语法主题着色（而不是固定默认主题）。
package ui

import (
	"strings"
	"testing"
)

func TestMarkdownFenceUsesSyntaxTheme(t *testing.T) {
	previousColors := uiColorsEnabled
	uiColorsEnabled = true
	t.Cleanup(func() { uiColorsEnabled = previousColors })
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
