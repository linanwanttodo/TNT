// MCP 选择器本地化测试：标题、菜单、详情在 zh-CN 下的文案与数量标签。
//
// 来源：extensions/cli/src/ui/MCPSelector.locale.test.tsx
package ui

import (
	"regexp"
	"strings"
	"testing"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

var tnt250ANSIRe = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func tnt250ContentLines(frame string) []string {
	raw := strings.Split(tnt250ANSIRe.ReplaceAllString(frame, ""), "\n")
	out := make([]string, 0, len(raw))
	for _, line := range raw {
		trimmed := strings.TrimFunc(line, func(r rune) bool {
			return unicode.IsSpace(r) || r == '│'
		})
		out = append(out, trimmed)
	}
	return out
}

func tnt250LinesContain(lines []string, want string) bool {
	for _, line := range lines {
		if line == want {
			return true
		}
	}
	return false
}

func tnt250LinesHavePrefix(lines []string, prefix string) bool {
	for _, line := range lines {
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}
	return false
}

func TestTNT250MCPSelectorLocale(t *testing.T) {
	previous := i18n.GetLocale()
	t.Cleanup(func() { i18n.SetLocale(previous) })

	t.Run("renders its header and menu in the active locale", func(t *testing.T) {
		i18n.SetLocale(i18n.LocaleZhCN)
		model := NewMCPSelectorModel(MCPSelectorOptions{
			OnCancel:    func() {},
			Connections: []coreservices.MCPConnectionInfo{},
		})
		lines := tnt250ContentLines(model.View().Content)
		if !tnt250LinesContain(lines, "MCP 服务器") {
			t.Fatalf("lines missing title: %q", lines)
		}
		if !tnt250LinesContain(lines, "返回") {
			t.Fatalf("lines missing back label: %q", lines)
		}
	})

	t.Run("renders the server detail in the active locale", func(t *testing.T) {
		i18n.SetLocale(i18n.LocaleZhCN)
		model := NewMCPSelectorModel(MCPSelectorOptions{
			OnCancel: func() {},
			Connections: []coreservices.MCPConnectionInfo{{
				Config: coreservices.MCPServerConfig{
					Name:    "alpha",
					Command: "node",
					Args:    []string{"server.js"},
				},
				Status:   coreservices.MCPServerStatusConnected,
				Tools:    []coreservices.MCPTool{{"name": "read"}, {"name": "write"}},
				Prompts:  []coreservices.MCPPrompt{{"name": "summarize"}},
				Warnings: []string{"slow start"},
			}},
		})
		model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		lines := tnt250ContentLines(model.View().Content)
		for _, want := range []string{"服务器：alpha", "工具：2", "提示词：1"} {
			if !tnt250LinesContain(lines, want) {
				t.Fatalf("lines missing %q: %q", want, lines)
			}
		}
		if !tnt250LinesHavePrefix(lines, "状态：") {
			t.Fatalf("lines missing status prefix: %q", lines)
		}
	})
}
