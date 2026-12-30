// flagProcessor 的等价测试：旧模式别名、权限覆盖项与统一 flag 处理。
//
// 来源：extensions/cli/src/config/flagProcessor.test.ts
package config

import (
	"reflect"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func modePtr(mode PermissionMode) *PermissionMode { return &mode }

func strPtr(value string) *string { return &value }

func floatPtr(value float64) *float64 { return &value }

func assertMode(t *testing.T, got *PermissionMode, want *PermissionMode) {
	t.Helper()
	if want == nil {
		if got != nil {
			t.Fatalf("want nil mode, got %q", *got)
		}
		return
	}
	if got == nil || *got != *want {
		t.Fatalf("want mode %q, got %v", *want, got)
	}
}

func TestConvertLegacyModeFlags(t *testing.T) {
	cases := []struct {
		name     string
		readonly bool
		auto     bool
		mode     string
		want     *PermissionMode
	}{
		{"readonly true returns plan", true, false, "", modePtr(PermissionModePlan)},
		{"auto true returns bypassPermissions", false, true, "", modePtr(PermissionModeBypassPermissions)},
		{"both false returns undefined", false, false, "", nil},
		{"no flags returns undefined", false, false, "", nil},
		{"mode agent maps to default", false, false, "agent", modePtr(PermissionModeDefault)},
		{"mode plan maps to plan", false, false, "plan", modePtr(PermissionModePlan)},
		{"mode auto maps to bypassPermissions", false, false, "auto", modePtr(PermissionModeBypassPermissions)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ConvertLegacyModeFlags(tc.readonly, tc.auto, tc.mode)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			assertMode(t, got, tc.want)
		})
	}

	t.Run("throws when both readonly and auto", func(t *testing.T) {
		_, err := ConvertLegacyModeFlags(true, true, "")
		if err == nil || err.Error() != i18n.T("cli.readonlyAutoConflict", nil) {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("rejects an unknown mode", func(t *testing.T) {
		_, err := ConvertLegacyModeFlags(false, false, "yolo")
		want := stripPrefix(i18n.T("cli.invalidMode", map[string]any{"value": "yolo"}))
		if err == nil || err.Error() != want {
			t.Fatalf("want %q, got %v", want, err)
		}
		if !strings.Contains(want, "Invalid --mode") && i18n.GetLocale() == i18n.LocaleEn {
			t.Fatalf("unexpected message template: %q", want)
		}
	})

	t.Run("rejects mode combined with legacy flags", func(t *testing.T) {
		_, err := ConvertLegacyModeFlags(true, false, "plan")
		want := stripPrefix(i18n.T("cli.modeConflictsWithReadonlyAuto", nil))
		if err == nil || err.Error() != want {
			t.Fatalf("want %q, got %v", want, err)
		}
	})
}

func TestBuildPermissionOverrides(t *testing.T) {
	t.Run("all parameters", func(t *testing.T) {
		got := BuildPermissionOverrides(
			[]string{"readFile"},
			[]string{"writeFile"},
			[]string{"runTerminalCommand"},
			modePtr(PermissionModePlan),
		)
		want := PermissionOverrides{
			Allow:   []string{"readFile"},
			Ask:     []string{"writeFile"},
			Exclude: []string{"runTerminalCommand"},
			Mode:    modePtr(PermissionModePlan),
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("want %+v, got %+v", want, got)
		}
	})

	t.Run("undefined parameters", func(t *testing.T) {
		got := BuildPermissionOverrides(nil, nil, nil, nil)
		if got.Allow != nil || got.Ask != nil || got.Exclude != nil || got.Mode != nil {
			t.Fatalf("want all nil, got %+v", got)
		}
	})

	t.Run("partial parameters", func(t *testing.T) {
		got := BuildPermissionOverrides([]string{"readFile"}, nil, []string{"Write"}, nil)
		if !reflect.DeepEqual(got.Allow, []string{"readFile"}) || got.Ask != nil ||
			!reflect.DeepEqual(got.Exclude, []string{"Write"}) || got.Mode != nil {
			t.Fatalf("unexpected overrides: %+v", got)
		}
	})
}

func TestProcessCommandFlags(t *testing.T) {
	t.Run("process readonly flag correctly", func(t *testing.T) {
		got, err := ProcessCommandFlags(CommandFlagOptions{
			Readonly: true,
			Allow:    []string{"readFile"},
			Exclude:  []string{"Write"},
			Env:      map[string]string{},
		}, "")
		if err != nil {
			t.Fatal(err)
		}
		assertMode(t, got.Mode, modePtr(PermissionModePlan))
		if !reflect.DeepEqual(got.PermissionOverrides.Allow, []string{"readFile"}) ||
			got.PermissionOverrides.Ask != nil ||
			!reflect.DeepEqual(got.PermissionOverrides.Exclude, []string{"Write"}) {
			t.Fatalf("unexpected overrides: %+v", got.PermissionOverrides)
		}
		assertMode(t, got.PermissionOverrides.Mode, modePtr(PermissionModePlan))
	})

	t.Run("process auto flag correctly", func(t *testing.T) {
		got, err := ProcessCommandFlags(CommandFlagOptions{
			Auto: true,
			Ask:  []string{"writeFile"},
			Env:  map[string]string{},
		}, "")
		if err != nil {
			t.Fatal(err)
		}
		assertMode(t, got.Mode, modePtr(PermissionModeBypassPermissions))
		if got.PermissionOverrides.Allow != nil ||
			!reflect.DeepEqual(got.PermissionOverrides.Ask, []string{"writeFile"}) ||
			got.PermissionOverrides.Exclude != nil {
			t.Fatalf("unexpected overrides: %+v", got.PermissionOverrides)
		}
	})

	t.Run("no mode flags", func(t *testing.T) {
		got, err := ProcessCommandFlags(CommandFlagOptions{
			Allow: []string{"readFile", "searchCode"},
			Env:   map[string]string{},
		}, "")
		if err != nil {
			t.Fatal(err)
		}
		assertMode(t, got.Mode, nil)
		if !reflect.DeepEqual(got.PermissionOverrides.Allow, []string{"readFile", "searchCode"}) ||
			got.PermissionOverrides.Mode != nil {
			t.Fatalf("unexpected overrides: %+v", got.PermissionOverrides)
		}
	})

	t.Run("throws for conflicting flags", func(t *testing.T) {
		_, err := ProcessCommandFlags(CommandFlagOptions{Readonly: true, Auto: true, Env: map[string]string{}}, "")
		if err == nil || err.Error() != i18n.T("cli.readonlyAutoConflict", nil) {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("processes the mode flag", func(t *testing.T) {
		got, err := ProcessCommandFlags(CommandFlagOptions{Mode: "agent", Env: map[string]string{}}, "")
		if err != nil {
			t.Fatal(err)
		}
		assertMode(t, got.Mode, modePtr(PermissionModeDefault))
		assertMode(t, got.PermissionOverrides.Mode, modePtr(PermissionModeDefault))
	})

	t.Run("empty options", func(t *testing.T) {
		got, err := ProcessCommandFlags(CommandFlagOptions{Env: map[string]string{}}, "")
		if err != nil {
			t.Fatal(err)
		}
		assertMode(t, got.Mode, nil)
		if got.PermissionOverrides.Allow != nil || got.PermissionOverrides.Ask != nil ||
			got.PermissionOverrides.Exclude != nil || got.PermissionOverrides.Mode != nil {
			t.Fatalf("unexpected overrides: %+v", got.PermissionOverrides)
		}
	})
}

func TestResolveModeFromEnv(t *testing.T) {
	got, warnings, err := ResolveModeFromFlags(ModeInput{Env: map[string]string{"TNT_PERMISSION_MODE": "plan"}})
	if err != nil {
		t.Fatal(err)
	}
	assertMode(t, got, modePtr(PermissionModePlan))
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
}
