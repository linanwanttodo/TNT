// 链接白名单测试。
//
// 来源：core/util/safeLink.vitest.ts
package util

import "testing"

func TestIsAllowedLinkURLAllowsHTTPHTTPSMailto(t *testing.T) {
	for _, raw := range []string{
		"https://example.com/docs",
		"http://127.0.0.1:47693/#token=abc",
		"mailto:someone@example.com",
		"  HTTPS://Example.COM  ",
	} {
		if !IsAllowedLinkURL(raw) {
			t.Errorf("IsAllowedLinkURL(%q) = false, want true", raw)
		}
	}
}

func TestIsAllowedLinkURLRejectsOtherSchemes(t *testing.T) {
	for _, raw := range []string{
		"command:tnt.openAgent",
		"javascript:alert(1)",
		"data:text/html,<script>alert(1)</script>",
		"file:///etc/passwd",
		"vscode://file/etc/passwd",
	} {
		if IsAllowedLinkURL(raw) {
			t.Errorf("IsAllowedLinkURL(%q) = true, want false", raw)
		}
	}
}

func TestIsAllowedLinkURLRejectsRelativeAndEmpty(t *testing.T) {
	for _, raw := range []string{
		"#anchor", "./relative/path", "//example.com", "", "   ",
	} {
		if IsAllowedLinkURL(raw) {
			t.Errorf("IsAllowedLinkURL(%q) = true, want false", raw)
		}
	}
	if IsAllowedLinkURL(nil) {
		t.Error("IsAllowedLinkURL(nil) = true, want false")
	}
	if IsAllowedLinkURL(42) {
		t.Error("IsAllowedLinkURL(42) = true, want false")
	}
}

func TestIsAllowedLinkURLRejectsControlCharacters(t *testing.T) {
	for _, raw := range []string{
		"java\tscript:alert(1)",
		"https://example.com/\x00",
		"https://example.com/\u009c",
	} {
		if IsAllowedLinkURL(raw) {
			t.Errorf("IsAllowedLinkURL(%q) = true, want false", raw)
		}
	}
}

func TestSafeLinkHref(t *testing.T) {
	if got, ok := SafeLinkHref(" https://example.com "); !ok || got != "https://example.com" {
		t.Errorf("SafeLinkHref = (%q, %v), want (https://example.com, true)", got, ok)
	}
	if _, ok := SafeLinkHref("command:tnt.openAgent"); ok {
		t.Error("SafeLinkHref(command:) ok = true, want false")
	}
}
