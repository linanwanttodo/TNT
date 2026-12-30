// 子串与参数误报回归测试：确认 grep -rf 不被当作递归删除，
// 子串命中的命令不被误判为 od/echo/printf，ANSI-C 转义隐藏的删除仍被禁用。
//
// 来源：packages/terminal-security/test/terminalCommandSecurity.falsePositives.test.ts
package test

import (
	"testing"

	sec "github.com/linanwanttodo/TNT/internal/packages/terminal_security"
)

func evaluateFalsePositive(command string) sec.ToolPolicy {
	return sec.EvaluateTerminalCommandSecurity(sec.ToolPolicyAllowedWithoutPermission, command)
}

func TestSubstringAndFlagFalsePositives(t *testing.T) {
	t.Run("does not treat grep -rf as a recursive delete", func(t *testing.T) {
		if got := evaluateFalsePositive("grep -rf /etc/foo ."); got != sec.ToolPolicyAllowedWithoutPermission {
			t.Errorf("grep -rf /etc/foo . = %q, want allowedWithoutPermission", got)
		}
		if got := evaluateFalsePositive("rm -rf /etc/foo"); got != sec.ToolPolicyDisabled {
			t.Errorf("rm -rf /etc/foo = %q, want disabled", got)
		}
		if got := evaluateFalsePositive("${RM} -rf /"); got != sec.ToolPolicyDisabled {
			t.Errorf("${RM} -rf / = %q, want disabled", got)
		}
	})

	t.Run("does not report od, echo or printf inside other words", func(t *testing.T) {
		cases := []struct {
			command string
			want    sec.ToolPolicy
		}{
			{"node script.js -x", sec.ToolPolicyAllowedWithPermission},
			{"code -x file.txt", sec.ToolPolicyAllowedWithPermission},
			{"sudo ls", sec.ToolPolicyDisabled},
			{"echo -e hi", sec.ToolPolicyAllowedWithoutPermission},
			{"od -x file", sec.ToolPolicyAllowedWithPermission},
		}
		for _, tc := range cases {
			if got := evaluateFalsePositive(tc.command); got != tc.want {
				t.Errorf("%q = %q, want %q", tc.command, got, tc.want)
			}
		}
	})

	t.Run("still disables a delete hidden behind ANSI-C escapes", func(t *testing.T) {
		if got := evaluateFalsePositive(`echo $'\x72\x6d' -rf /`); got != sec.ToolPolicyDisabled {
			t.Errorf("escaped rm = %q, want disabled", got)
		}
	})
}
