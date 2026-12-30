// getSecureID 的 parity 测试。
// 来源：core/llm/utils/getSecureID.vitest.ts
package utils

import (
	"regexp"
	"testing"
)

var secureIDPattern = regexp.MustCompile(`^<!-- SID: [0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12} -->$`)

func TestGetSecureID(t *testing.T) {
	secureIDUUID = ""
	first := GetSecureID()
	if !secureIDPattern.MatchString(first) {
		t.Fatalf("first result %q does not match UUID pattern", first)
	}
	if secureIDUUID == "" {
		t.Fatal("secureIDUUID should be set")
	}
	second := GetSecureID()
	if first != second {
		t.Fatalf("expected reuse: %q != %q", first, second)
	}

	secureIDUUID = "persistent-uuid"
	if got := GetSecureID(); got != "<!-- SID: persistent-uuid -->" {
		t.Fatalf("got %q", got)
	}
	if secureIDUUID != "persistent-uuid" {
		t.Fatalf("secureIDUUID changed to %q", secureIDUUID)
	}
	secureIDUUID = ""
}
