// hyperlink 的单元测试，逐条对应 TS 的 hyperlink.test.ts。
//
// 来源：extensions/cli/src/ui/hyperlink.test.ts
package ui

import "testing"

func TestHyperlink(t *testing.T) {
	t.Run("wraps allowed links in OSC 8 using the trimmed target", func(t *testing.T) {
		if got := Hyperlink("docs", " https://example.com/a ", true); got != "\x1b]8;;https://example.com/a\x1b\\docs\x1b]8;;\x1b\\" {
			t.Fatalf("https: got %q", got)
		}
		if got := Hyperlink("mail", "mailto:someone@example.com", true); got != "\x1b]8;;mailto:someone@example.com\x1b\\mail\x1b]8;;\x1b\\" {
			t.Fatalf("mailto: got %q", got)
		}
	})

	t.Run("renders blocked schemes and control characters as plain labels", func(t *testing.T) {
		for _, url := range []string{
			"command:tnt.openAgent",
			"javascript:alert(1)",
			"file:///etc/passwd",
			"https://example.com/\u009c",
			"",
		} {
			if got := Hyperlink("label", url, true); got != "label" {
				t.Fatalf("url %q: got %q", url, got)
			}
		}
	})

	t.Run("renders a plain label when hyperlinks are disabled", func(t *testing.T) {
		if got := Hyperlink("docs", "https://example.com", false); got != "docs" {
			t.Fatalf("got %q", got)
		}
	})
}
