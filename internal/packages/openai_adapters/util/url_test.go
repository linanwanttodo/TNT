// 文件说明：Data URL 解析工具的自检测试。
// 来源：packages/openai-adapters/src/util/url.ts（TS 侧无对应测试）
package util

import "testing"

func TestParseDataURL(t *testing.T) {
	cases := []struct {
		name    string
		input   string
		wantNil bool
		mime    string
		base64  string
	}{
		{name: "simple", input: "data:image/png;base64,AAAA", mime: "data:image/png;base64", base64: "AAAA"},
		{name: "comma in data", input: "a,b,c", mime: "a", base64: "b,c"},
		{name: "no comma", input: "just-text", wantNil: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := ParseDataURL(c.input)
			if c.wantNil {
				if got != nil {
					t.Fatalf("ParseDataURL = %+v, want nil", got)
				}
				return
			}
			if got == nil {
				t.Fatalf("ParseDataURL = nil")
			}
			if got.MimeType != c.mime || got.Base64Data != c.base64 {
				t.Fatalf("ParseDataURL = %+v, want mime=%q data=%q", got, c.mime, c.base64)
			}
		})
	}
}

func TestExtractBase64FromDataURL(t *testing.T) {
	got := ExtractBase64FromDataURL("data:text/plain;base64,SGVsbG8=")
	if got == nil || *got != "SGVsbG8=" {
		t.Fatalf("ExtractBase64FromDataURL = %v", got)
	}
	if got := ExtractBase64FromDataURL("invalid"); got != nil {
		t.Fatalf("ExtractBase64FromDataURL(invalid) = %v", *got)
	}
}
