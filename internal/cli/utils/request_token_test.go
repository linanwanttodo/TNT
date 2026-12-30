// 请求令牌解析与比较的测试（TS 侧无对应测试，属于新逻辑的边界覆盖）。
//
// 来源：extensions/cli/src/utils/requestToken.ts
package utils

import (
	"net/http/httptest"
	"testing"
)

func TestRequestToken(t *testing.T) {
	cases := []struct {
		name    string
		headers map[string][]string
		want    string
		wantOK  bool
	}{
		{name: "bearer header", headers: map[string][]string{"Authorization": {"Bearer abc123"}}, want: "abc123", wantOK: true},
		{name: "cookie only", headers: map[string][]string{"Cookie": {"other=1; " + TokenCookie + "=tok ; more=2"}}, want: "tok", wantOK: true},
		{name: "bearer wins over cookie", headers: map[string][]string{"Authorization": {"Bearer bearer"}, "Cookie": {TokenCookie + "=cookie"}}, want: "bearer", wantOK: true},
		{name: "multiple cookie headers", headers: map[string][]string{"Cookie": {"a=1", TokenCookie + "=x"}}, want: "x", wantOK: true},
		{name: "no token", headers: map[string][]string{}, wantOK: false},
		{name: "other cookie only", headers: map[string][]string{"Cookie": {"a=b"}}, wantOK: false},
		{name: "non-bearer authorization ignored", headers: map[string][]string{"Authorization": {"Basic xyz"}}, wantOK: false},
		{name: "segment without equals ignored", headers: map[string][]string{"Cookie": {"junk; " + TokenCookie + "=y"}}, want: "y", wantOK: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/", nil)
			for k, values := range tc.headers {
				for _, v := range values {
					req.Header.Add(k, v)
				}
			}
			got, ok := RequestToken(req)
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tc.wantOK)
			}
			if got != tc.want {
				t.Errorf("token = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestTokenEquals(t *testing.T) {
	if !TokenEquals("secret", "secret") {
		t.Error("equal tokens should compare equal")
	}
	if TokenEquals("secret", "secreT") {
		t.Error("different tokens should not compare equal")
	}
	if TokenEquals("secret", "secret-longer") {
		t.Error("different lengths should not compare equal")
	}
	if !TokenEquals("", "") {
		t.Error("empty tokens equal")
	}
}
