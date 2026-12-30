// 平台分类与快捷键标签测试。
// 来源：core/util/platform.vitest.ts
package util

import "testing"

func TestPlatformFromString(t *testing.T) {
	t.Run("classifies OS names", func(t *testing.T) {
		cases := map[string]Platform{
			"darwin":  PlatformMac,
			"linux":   PlatformLinux,
			"win32":   PlatformWindows,
			"freebsd": PlatformUnknown,
		}
		for input, want := range cases {
			if got := PlatformFromString(input); got != want {
				t.Errorf("PlatformFromString(%q) = %q, want %q", input, got, want)
			}
		}
	})

	t.Run("classifies browser platform strings", func(t *testing.T) {
		cases := map[string]Platform{
			"MacIntel":     PlatformMac,
			"Linux x86_64": PlatformLinux,
			"Win32":        PlatformWindows,
			"":             PlatformUnknown,
		}
		for input, want := range cases {
			if got := PlatformFromString(input); got != want {
				t.Errorf("PlatformFromString(%q) = %q, want %q", input, got, want)
			}
		}
	})
}

func TestPlatformKeyLabels(t *testing.T) {
	if MetaKeyLabel(PlatformMac) != "⌘" {
		t.Error("mac meta label should be ⌘")
	}
	if MetaKeyLabel(PlatformLinux) != "Ctrl" {
		t.Error("linux meta label should be Ctrl")
	}
	if MetaKeyLabel(PlatformUnknown) != "Ctrl" {
		t.Error("unknown meta label should be Ctrl")
	}
	if MetaKeyName(PlatformMac) != "Cmd" || MetaKeyName(PlatformWindows) != "Ctrl" {
		t.Error("metaKeyName mismatch")
	}
	if AltKeyLabel(PlatformMac) != "⌥" || AltKeyLabel(PlatformWindows) != "Alt" {
		t.Error("altKeyLabel mismatch")
	}
}
