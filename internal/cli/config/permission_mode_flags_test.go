// 权限模式解析的验收测试：所有声明值可解析、bypass 需要显式确认、
// 旧别名仍可用，且 TNT 环境变量优先于 Claude 兼容变量。
//
// 来源：extensions/cli/src/config/permissionModeFlags.test.ts
package config

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestPermissionModeParsingAndGating(t *testing.T) {
	t.Run("parses every declared value", func(t *testing.T) {
		if len(PermissionModes) != 5 {
			t.Fatalf("expected 5 permission modes, got %d", len(PermissionModes))
		}
		for _, value := range PermissionModes {
			resolved, _, err := ResolveModeFromFlags(ModeInput{
				PermissionMode:             string(value),
				DangerouslySkipPermissions: value == PermissionModeBypassPermissions,
				Env:                        map[string]string{},
			})
			if err != nil {
				t.Fatalf("mode %q failed: %v", value, err)
			}
			assertMode(t, resolved, modePtr(value))
		}
	})

	t.Run("accepts ask and yolo aliases", func(t *testing.T) {
		resolved, _, err := ResolveModeFromFlags(ModeInput{PermissionMode: "ask", Env: map[string]string{}})
		if err != nil {
			t.Fatal(err)
		}
		assertMode(t, resolved, modePtr(PermissionModeDefault))

		resolved, _, err = ResolveModeFromFlags(ModeInput{
			PermissionMode:             "yolo",
			DangerouslySkipPermissions: true,
			Env:                        map[string]string{},
		})
		if err != nil {
			t.Fatal(err)
		}
		assertMode(t, resolved, modePtr(PermissionModeBypassPermissions))
	})

	t.Run("refuses bypass without an explicit opt-in", func(t *testing.T) {
		_, _, err := ResolveModeFromFlags(ModeInput{PermissionMode: "bypassPermissions", Env: map[string]string{}})
		want := stripPrefix(i18n.T("cli.bypassModeRequiresFlag", nil))
		if err == nil || err.Error() != want {
			t.Fatalf("want %q, got %v", want, err)
		}

		resolved, _, err := ResolveModeFromFlags(ModeInput{
			PermissionMode:             "bypassPermissions",
			DangerouslySkipPermissions: true,
			Env:                        map[string]string{},
		})
		if err != nil {
			t.Fatal(err)
		}
		assertMode(t, resolved, modePtr(PermissionModeBypassPermissions))

		resolved, _, err = ResolveModeFromFlags(ModeInput{
			PermissionMode: "bypassPermissions",
			Env:            map[string]string{"TNT_PERMISSION_MODE": "bypassPermissions"},
		})
		if err != nil {
			t.Fatal(err)
		}
		assertMode(t, resolved, modePtr(PermissionModeBypassPermissions))
	})

	t.Run("maps the legacy aliases and reports the substitution", func(t *testing.T) {
		agent, warnings, err := ResolveModeFromFlags(ModeInput{Mode: "agent", Env: map[string]string{}})
		if err != nil {
			t.Fatal(err)
		}
		assertMode(t, agent, modePtr(PermissionModeDefault))
		if len(warnings) == 0 || warnings[0] != i18n.T("cli.deprecatedModeAlias", map[string]any{"from": "--mode agent", "to": "default"}) {
			t.Fatalf("unexpected warnings: %v", warnings)
		}
		if i18n.GetLocale() == i18n.LocaleEn && !strings.Contains(warnings[0], "deprecated") {
			t.Fatalf("warning should mention deprecation: %q", warnings[0])
		}

		auto, _, err := ResolveModeFromFlags(ModeInput{Auto: true, Env: map[string]string{}})
		if err != nil {
			t.Fatal(err)
		}
		assertMode(t, auto, modePtr(PermissionModeBypassPermissions))

		readonly, _, err := ResolveModeFromFlags(ModeInput{Readonly: true, Env: map[string]string{}})
		if err != nil {
			t.Fatal(err)
		}
		assertMode(t, readonly, modePtr(PermissionModePlan))
	})

	t.Run("prefers TNT_PERMISSION_MODE over the Claude variable", func(t *testing.T) {
		resolved, _, err := ResolveModeFromFlags(ModeInput{Env: map[string]string{
			"TNT_PERMISSION_MODE":         "plan",
			"CLAUDE_CODE_PERMISSION_MODE": "auto",
		}})
		if err != nil {
			t.Fatal(err)
		}
		assertMode(t, resolved, modePtr(PermissionModePlan))

		resolved, _, err = ResolveModeFromFlags(ModeInput{Env: map[string]string{
			"CLAUDE_CODE_PERMISSION_MODE": "auto",
		}})
		if err != nil {
			t.Fatal(err)
		}
		assertMode(t, resolved, modePtr(PermissionModeAuto))
	})

	t.Run("refuses conflicts and unknown values", func(t *testing.T) {
		_, _, err := ResolveModeFromFlags(ModeInput{PermissionMode: "plan", Readonly: true, Env: map[string]string{}})
		if err == nil || err.Error() != stripPrefix(i18n.T("cli.permissionModeConflicts", nil)) {
			t.Fatalf("unexpected conflict error: %v", err)
		}

		_, _, err = ResolveModeFromFlags(ModeInput{PermissionMode: "nope", Env: map[string]string{}})
		if err == nil || err.Error() != stripPrefix(i18n.T("cli.invalidPermissionMode", map[string]any{"value": "nope"})) {
			t.Fatalf("unexpected invalid mode error: %v", err)
		}

		_, _, err = ResolveModeFromFlags(ModeInput{DangerouslySkipPermissions: true, Mode: "plan", Env: map[string]string{}})
		if err == nil || err.Error() != stripPrefix(i18n.T("cli.permissionModeConflicts", nil)) {
			t.Fatalf("unexpected conflict error: %v", err)
		}
	})
}

func TestSettingsDefaultModeFallback(t *testing.T) {
	t.Run("selects the mode when no flag or env names one", func(t *testing.T) {
		resolved, _, err := ResolveModeFromFlags(ModeInput{SettingsDefaultMode: "plan", Env: map[string]string{}})
		if err != nil {
			t.Fatal(err)
		}
		assertMode(t, resolved, modePtr(PermissionModePlan))
	})

	t.Run("keeps the flag and the environment above settings", func(t *testing.T) {
		resolved, _, err := ResolveModeFromFlags(ModeInput{
			PermissionMode:      "default",
			SettingsDefaultMode: "plan",
			Env:                 map[string]string{},
		})
		if err != nil {
			t.Fatal(err)
		}
		assertMode(t, resolved, modePtr(PermissionModeDefault))

		resolved, _, err = ResolveModeFromFlags(ModeInput{
			SettingsDefaultMode: "plan",
			Env:                 map[string]string{"TNT_PERMISSION_MODE": "auto"},
		})
		if err != nil {
			t.Fatal(err)
		}
		assertMode(t, resolved, modePtr(PermissionModeAuto))
	})

	t.Run("accepts auto from settings like any other mode", func(t *testing.T) {
		resolved, _, err := ResolveModeFromFlags(ModeInput{SettingsDefaultMode: "auto", Env: map[string]string{}})
		if err != nil {
			t.Fatal(err)
		}
		assertMode(t, resolved, modePtr(PermissionModeAuto))
	})

	t.Run("accepts yolo alias and refuses an unknown value", func(t *testing.T) {
		resolved, _, err := ResolveModeFromFlags(ModeInput{SettingsDefaultMode: "yolo", Env: map[string]string{}})
		if err != nil {
			t.Fatal(err)
		}
		assertMode(t, resolved, modePtr(PermissionModeBypassPermissions))

		_, _, err = ResolveModeFromFlags(ModeInput{SettingsDefaultMode: "bogus", Env: map[string]string{}})
		if err == nil || err.Error() != stripPrefix(i18n.T("settings.invalidDefaultMode", map[string]any{"value": "bogus"})) {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("counts a persisted bypassPermissions as the explicit setting", func(t *testing.T) {
		resolved, _, err := ResolveModeFromFlags(ModeInput{
			SettingsDefaultMode: "bypassPermissions",
			Env:                 map[string]string{},
		})
		if err != nil {
			t.Fatal(err)
		}
		assertMode(t, resolved, modePtr(PermissionModeBypassPermissions))
	})
}
