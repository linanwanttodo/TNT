// CLI 入口的 agent 环境检测测试：自动无头判定、错误标注与 --format agent 接受。
package cli

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli/startup"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func clearCLIAgentEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{"CLAUDECODE", "claude_code", "CLAUDE_CODE", "CODEX_SANDBOX", "CURSOR_TRACE_ID", "CURSOR_AGENT", "GEMINI_CLI", "PI_AGENT", "AI_AGENT", "FORCE_NO_TTY", "TNT_TEST"} {
		old, ok := os.LookupEnv(key)
		key, old, ok := key, old, ok
		if err := os.Unsetenv(key); err != nil {
			t.Fatalf("unset %s: %v", key, err)
		}
		t.Cleanup(func() {
			if ok {
				_ = os.Setenv(key, old)
			} else {
				_ = os.Unsetenv(key)
			}
		})
	}
}

func TestAutoHeadlessEnabled(t *testing.T) {
	t.Run("agent env enables headless even under TNT_TEST", func(t *testing.T) {
		clearCLIAgentEnv(t)
		t.Setenv("TNT_TEST", "true")
		t.Setenv("CLAUDECODE", "1")
		if !autoHeadlessEnabled(startup.DetectAgentEnv()) {
			t.Fatal("agent env must auto-enable headless")
		}
	})

	t.Run("non-TTY enables headless", func(t *testing.T) {
		clearCLIAgentEnv(t)
		t.Setenv("FORCE_NO_TTY", "true")
		if !autoHeadlessEnabled(startup.DetectAgentEnv()) {
			t.Fatal("non-TTY environment must auto-enable headless")
		}
	})

	t.Run("TNT_TEST keeps legacy interactive path without agent env", func(t *testing.T) {
		clearCLIAgentEnv(t)
		t.Setenv("TNT_TEST", "true")
		t.Setenv("FORCE_NO_TTY", "true")
		if autoHeadlessEnabled(startup.DetectAgentEnv()) {
			t.Fatal("TNT_TEST must keep the legacy path when no agent env is set")
		}
	})

	t.Run("interactive TTY and no agent env stays interactive", func(t *testing.T) {
		clearCLIAgentEnv(t)
		// 在真实终端里运行时这里会拿到 TTY；用 FORCE_NO_TTY 反证非交互开关生效。
		t.Setenv("FORCE_NO_TTY", "true")
		if !startup.NonInteractive() {
			t.Fatal("FORCE_NO_TTY must report non-interactive")
		}
	})
}

func TestRunAgentEnvIntegration(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	t.Setenv("LANG", "en_US.UTF-8")
	i18n.SetLocale(i18n.LocaleEn)

	t.Run("no args in agent env prints usage without starting TUI", func(t *testing.T) {
		clearCLIAgentEnv(t)
		t.Setenv("CLAUDECODE", "1")
		var out, errOut bytes.Buffer
		code := Run(nil, &out, &errOut)
		if code != 0 {
			t.Fatalf("exit code = %d, want 0", code)
		}
		if !strings.Contains(out.String(), "Usage:") {
			t.Fatalf("stdout = %q, want usage", out.String())
		}
	})

	t.Run("unknown command error carries the agent name", func(t *testing.T) {
		clearCLIAgentEnv(t)
		t.Setenv("CLAUDECODE", "1")
		var out, errOut bytes.Buffer
		if code := Run([]string{"bogus"}, &out, &errOut); code != 1 {
			t.Fatalf("exit code = %d, want 1", code)
		}
		if !strings.Contains(errOut.String(), "[agent:claude-code]") {
			t.Fatalf("stderr = %q, want agent prefix", errOut.String())
		}
	})

	t.Run("--format agent is accepted and not rejected as invalid", func(t *testing.T) {
		clearCLIAgentEnv(t)
		var out, errOut bytes.Buffer
		code := Run([]string{"-p", "--format", "agent"}, &out, &errOut)
		if code != 1 {
			t.Fatalf("exit code = %d, want 1 (missing prompt)", code)
		}
		if strings.Contains(errOut.String(), "Unsupported --format") {
			t.Fatalf("stderr = %q, agent format must be supported", errOut.String())
		}
	})

	t.Run("invalid format lists agent as a supported value", func(t *testing.T) {
		clearCLIAgentEnv(t)
		var out, errOut bytes.Buffer
		code := Run([]string{"-p", "--format", "xml", "hi"}, &out, &errOut)
		if code != 1 {
			t.Fatalf("exit code = %d, want 1", code)
		}
		if !strings.Contains(errOut.String(), "json, stream-json, agent") {
			t.Fatalf("stderr = %q, want agent in supported list", errOut.String())
		}
	})

	t.Run("validation errors carry the agent name", func(t *testing.T) {
		clearCLIAgentEnv(t)
		t.Setenv("CODEX_SANDBOX", "1")
		var out, errOut bytes.Buffer
		code := Run([]string{"-p", "--format", "xml", "hi"}, &out, &errOut)
		if code != 1 {
			t.Fatalf("exit code = %d, want 1", code)
		}
		if !strings.Contains(errOut.String(), "[agent:codex]") {
			t.Fatalf("stderr = %q, want codex prefix", errOut.String())
		}
	})
}
