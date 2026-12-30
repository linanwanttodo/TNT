// 剪贴板兼容包装层的测试：读取器被替换，只验证转发契约。
//
// 来源：extensions/cli/src/utils/clipboardWrappers.test.ts
package utils

import (
	"bytes"
	"testing"
)

func TestClipboardCompatibilityWrappers(t *testing.T) {
	png := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}

	t.Run("returns the reader's bytes", func(t *testing.T) {
		calls := 0
		prevRead := readClipboardImageFn
		readClipboardImageFn = func(ClipboardReadOptions) *ClipboardImage {
			calls++
			return &ClipboardImage{Bytes: png, MimeType: "image/png"}
		}
		t.Cleanup(func() { readClipboardImageFn = prevRead })

		got := GetClipboardImage()
		if !bytes.Equal(got, png) {
			t.Fatalf("got %v, want %v", got, png)
		}
		if calls != 1 {
			t.Fatalf("reader called %d times, want 1", calls)
		}
	})

	t.Run("returns null when the reader finds nothing", func(t *testing.T) {
		prevRead := readClipboardImageFn
		readClipboardImageFn = func(ClipboardReadOptions) *ClipboardImage { return nil }
		t.Cleanup(func() { readClipboardImageFn = prevRead })

		if got := GetClipboardImage(); got != nil {
			t.Fatalf("got %v, want nil", got)
		}
	})

	t.Run("forwards the probe's answer unchanged", func(t *testing.T) {
		prevProbe := clipboardHasImageFn
		clipboardHasImageFn = func(ClipboardReadOptions) bool { return true }
		t.Cleanup(func() { clipboardHasImageFn = prevProbe })

		if !CheckClipboardForImage() {
			t.Fatal("want true")
		}
	})
}
