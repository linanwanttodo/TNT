// GenerateImage 下载守卫测试：同 origin、公网 https、私有/元数据地址与非 http 协议。
//
// 来源：core/tools/generateImage.vitest.ts
package tools

import (
	"strings"
	"testing"
)

func TestImageURLRefusal(t *testing.T) {
	const endpoint = "https://api.example.com/v1"

	t.Run("allows https URLs on other public hosts", func(t *testing.T) {
		if got := ImageURLRefusal("https://cdn.example.net/img.png", endpoint); got != "" {
			t.Fatalf("expected allowed, got %q", got)
		}
	})

	t.Run("allows same-origin URLs whatever their scheme", func(t *testing.T) {
		if got := ImageURLRefusal("https://api.example.com/files/img.png", endpoint); got != "" {
			t.Fatalf("expected allowed, got %q", got)
		}
		if got := ImageURLRefusal("http://localhost:11434/img.png", "http://localhost:11434/v1"); got != "" {
			t.Fatalf("expected local same-origin allowed, got %q", got)
		}
	})

	t.Run("refuses plain http from another origin", func(t *testing.T) {
		if got := ImageURLRefusal("http://cdn.example.net/img.png", endpoint); got == "" || !strings.Contains(got, "https") {
			t.Fatalf("expected https refusal, got %q", got)
		}
	})

	t.Run("refuses loopback, private and metadata addresses", func(t *testing.T) {
		for _, rawURL := range []string{
			"https://169.254.169.254/latest/meta-data/",
			"https://127.0.0.1/img.png",
			"https://10.0.0.5/img.png",
			"https://192.168.1.10/img.png",
			"https://[::1]/img.png",
			"https://metadata.google.internal/computeMetadata/v1/",
			"https://localhost/img.png",
		} {
			if got := ImageURLRefusal(rawURL, endpoint); got == "" {
				t.Errorf("%s: expected refusal", rawURL)
			}
		}
	})

	t.Run("refuses non-http schemes", func(t *testing.T) {
		if got := ImageURLRefusal("file:///etc/passwd", endpoint); got == "" {
			t.Fatal("expected refusal")
		}
	})
}
