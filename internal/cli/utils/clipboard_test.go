// 剪贴板图片读取的测试：覆盖 Wayland/WSL/X11/原生助手各通道的优先级与 MIME 校验。
//
// 来源：extensions/cli/src/utils/clipboard.test.ts
package utils

import (
	"bytes"
	"testing"
)

var (
	testPNG  = []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d}
	testJPEG = []byte{0xff, 0xd8, 0xff, 0xdb, 0x00, 0x43}
)

// stubClipboard 替换命令执行与原生读取钩子，返回原生读取调用次数。
func stubClipboard(
	t *testing.T,
	run func(command string, args []string) ([]byte, bool),
	native func() ([]byte, bool),
) *int {
	t.Helper()
	nativeCalls := 0
	prevRun := clipboardRunCommand
	prevNative := clipboardNativeReader
	clipboardRunCommand = func(command string, args []string, _ ClipboardCommandOptions) ([]byte, bool) {
		if run == nil {
			return nil, false
		}
		return run(command, args)
	}
	clipboardNativeReader = func() ([]byte, bool) {
		nativeCalls++
		if native == nil {
			return nil, false
		}
		return native()
	}
	resetNativeStatusCache()
	t.Cleanup(func() {
		clipboardRunCommand = prevRun
		clipboardNativeReader = prevNative
		resetNativeStatusCache()
	})
	return &nativeCalls
}

func argsContain(args []string, needle string) bool {
	for _, arg := range args {
		if arg == needle {
			return true
		}
	}
	return false
}

func TestClipboardImageReads(t *testing.T) {
	t.Run("reads a Wayland image through wl-paste", func(t *testing.T) {
		stubClipboard(t, func(command string, args []string) ([]byte, bool) {
			if command != "wl-paste" {
				return nil, false
			}
			if len(args) > 0 && args[0] == "--list-types" {
				return []byte("text/plain\nimage/png\n"), true
			}
			if len(args) > 0 && args[0] == "--type" {
				return testPNG, true
			}
			return nil, false
		}, nil)

		image := ReadClipboardImage(ClipboardReadOptions{
			Env:      map[string]string{"WAYLAND_DISPLAY": "wayland-0"},
			Platform: "linux",
		})

		if image == nil || !bytes.Equal(image.Bytes, testPNG) || image.MimeType != "image/png" {
			t.Fatalf("got %+v, want png image", image)
		}
	})

	t.Run("returns null when Wayland has only text on the clipboard", func(t *testing.T) {
		stubClipboard(t, func(string, []string) ([]byte, bool) {
			return []byte("text/plain\n"), true
		}, nil)

		image := ReadClipboardImage(ClipboardReadOptions{
			Env:      map[string]string{"WAYLAND_DISPLAY": "wayland-0"},
			Platform: "linux",
		})

		if image != nil {
			t.Fatalf("got %+v, want nil", image)
		}
	})

	t.Run("falls back to xclip when wl-paste is unavailable", func(t *testing.T) {
		stubClipboard(t, func(command string, args []string) ([]byte, bool) {
			if command == "wl-paste" {
				return nil, false
			}
			if command == "xclip" && argsContain(args, "TARGETS") {
				return []byte("image/jpeg\n"), true
			}
			if command == "xclip" && argsContain(args, "image/jpeg") {
				return testJPEG, true
			}
			return nil, false
		}, nil)

		image := ReadClipboardImage(ClipboardReadOptions{
			Env:      map[string]string{"WAYLAND_DISPLAY": "wayland-0"},
			Platform: "linux",
		})

		if image == nil || !bytes.Equal(image.Bytes, testJPEG) || image.MimeType != "image/jpeg" {
			t.Fatalf("got %+v, want jpeg image", image)
		}
	})

	t.Run("falls back to the bundled X11 helper when no tools are installed", func(t *testing.T) {
		stubClipboard(t, nil, func() ([]byte, bool) { return testPNG, true })

		image := ReadClipboardImage(ClipboardReadOptions{
			Env:      map[string]string{"DISPLAY": ":1"},
			Platform: "linux",
		})

		if image == nil || !bytes.Equal(image.Bytes, testPNG) || image.MimeType != "image/png" {
			t.Fatalf("got %+v, want png image", image)
		}
	})

	t.Run("rejects an image format the providers do not accept", func(t *testing.T) {
		stubClipboard(t, nil, func() ([]byte, bool) {
			return []byte("BM000000000000000000000000"), true
		})

		image := ReadClipboardImage(ClipboardReadOptions{
			Env:      map[string]string{"DISPLAY": ":1"},
			Platform: "linux",
		})

		if image != nil {
			t.Fatalf("got %+v, want nil", image)
		}
	})

	t.Run("uses the native helper for the cheap status probe when tools are absent", func(t *testing.T) {
		stubClipboard(t, nil, func() ([]byte, bool) { return testPNG, true })

		if !ClipboardHasImage(ClipboardReadOptions{
			Env:      map[string]string{"DISPLAY": ":1"},
			Platform: "linux",
		}) {
			t.Fatal("want clipboard to report an image")
		}
	})

	t.Run("detects an image from the Wayland type list without reading its bytes", func(t *testing.T) {
		nativeCalls := stubClipboard(t, func(string, []string) ([]byte, bool) {
			return []byte("text/plain\nimage/webp\n"), true
		}, func() ([]byte, bool) { return testPNG, true })

		if !ClipboardHasImage(ClipboardReadOptions{
			Env:      map[string]string{"WAYLAND_DISPLAY": "wayland-0"},
			Platform: "linux",
		}) {
			t.Fatal("want clipboard to report an image")
		}
		if *nativeCalls != 0 {
			t.Fatalf("native helper called %d times, want 0", *nativeCalls)
		}
	})
}
