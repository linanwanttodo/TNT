// agent 环境检测、非交互判定与 --format 覆盖的单元测试。
package startup

import (
	"os"
	"testing"
)

var allAgentEnvKeys = []string{
	"CLAUDECODE", "claude_code", "CLAUDE_CODE", "CLAUDE_CODE_ENTRYPOINT",
	"CODEX_SANDBOX", "CODEX_SANDBOX_NETWORK_DISABLED", "CODEX_SESSION_ID",
	"CURSOR_TRACE_ID", "CURSOR_SESSION_ID", "CURSOR_AGENT",
	"GEMINI_CLI", "GEMINI_CLI_SESSION_ID", "GEMINI_CODE",
	"PI_AGENT", "PI_CODING_AGENT", "PI_SESSION_ID",
	"AI_AGENT", "ai_agent", "FORCE_NO_TTY",
}

func clearAgentEnv(t *testing.T) {
	t.Helper()
	for _, key := range allAgentEnvKeys {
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

func TestDetectAgentEnv(t *testing.T) {
	cases := []struct {
		name     string
		env      map[string]string
		wantName string
		wantIs   bool
	}{
		{name: "no agent env"},
		{name: "CLAUDECODE present", env: map[string]string{"CLAUDECODE": "1"}, wantName: "claude-code", wantIs: true},
		{name: "lowercase env name", env: map[string]string{"claude_code": "1"}, wantName: "claude-code", wantIs: true},
		{name: "claude code entrypoint", env: map[string]string{"CLAUDE_CODE_ENTRYPOINT": "cli"}, wantName: "claude-code", wantIs: true},
		{name: "CODEX_SANDBOX", env: map[string]string{"CODEX_SANDBOX": "seatbelt"}, wantName: "codex", wantIs: true},
		{name: "cursor trace id", env: map[string]string{"CURSOR_TRACE_ID": "trace"}, wantName: "cursor", wantIs: true},
		{name: "cursor agent lowercase", env: map[string]string{"cursor_agent": "1"}, wantName: "cursor", wantIs: true},
		{name: "gemini cli", env: map[string]string{"GEMINI_CLI": "1"}, wantName: "gemini", wantIs: true},
		{name: "pi session", env: map[string]string{"PI_SESSION_ID": "s"}, wantName: "pi", wantIs: true},
		{name: "AI_AGENT case-insensitive value", env: map[string]string{"AI_AGENT": "CoDeX"}, wantName: "codex", wantIs: true},
		{name: "AI_AGENT custom name", env: map[string]string{"AI_AGENT": "My Agent"}, wantName: "my-agent", wantIs: true},
		{name: "AI_AGENT truthy flag", env: map[string]string{"AI_AGENT": "1"}, wantName: "agent", wantIs: true},
		{name: "AI_AGENT false is ignored", env: map[string]string{"AI_AGENT": "false"}},
		{name: "empty marker is ignored", env: map[string]string{"CLAUDECODE": ""}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearAgentEnv(t)
			for key, value := range tc.env {
				t.Setenv(key, value)
			}
			got := DetectAgentEnv()
			if got.IsAgent != tc.wantIs || got.AgentName != tc.wantName {
				t.Fatalf("DetectAgentEnv() = %+v, want name=%q isAgent=%v", got, tc.wantName, tc.wantIs)
			}
			if IsAgent() != tc.wantIs || AgentName() != tc.wantName {
				t.Fatalf("IsAgent()=%v AgentName()=%q, want %v/%q", IsAgent(), AgentName(), tc.wantIs, tc.wantName)
			}
		})
	}
}

func TestResolveFormatOverride(t *testing.T) {
	agent := AgentEnvironment{AgentName: "claude-code", IsAgent: true}
	if got := ResolveFormat("json", agent); got != "json" {
		t.Fatalf("explicit --format must override agent default, got %q", got)
	}
	if got := ResolveFormat("", agent); got != "agent" {
		t.Fatalf("agent host without --format = %q, want agent", got)
	}
	if got := ResolveFormat("", AgentEnvironment{}); got != "" {
		t.Fatalf("human environment without --format = %q, want empty", got)
	}
}

func TestNonInteractive(t *testing.T) {
	origIn, origOut := stdinIsTerminal, stdoutIsTerminal
	defer func() {
		stdinIsTerminal, stdoutIsTerminal = origIn, origOut
	}()

	t.Run("agent env forces non-interactive even on a TTY", func(t *testing.T) {
		clearAgentEnv(t)
		t.Setenv("CLAUDECODE", "1")
		stdinIsTerminal = func() bool { return true }
		stdoutIsTerminal = func() bool { return true }
		if !NonInteractive() {
			t.Fatal("NonInteractive() = false in agent env")
		}
	})

	t.Run("non-TTY stdin or stdout is non-interactive", func(t *testing.T) {
		clearAgentEnv(t)
		stdinIsTerminal = func() bool { return false }
		stdoutIsTerminal = func() bool { return true }
		if !NonInteractive() {
			t.Fatal("NonInteractive() = false when stdin is not a TTY")
		}
		stdinIsTerminal = func() bool { return true }
		stdoutIsTerminal = func() bool { return false }
		if !NonInteractive() {
			t.Fatal("NonInteractive() = false when stdout is not a TTY")
		}
	})

	t.Run("interactive TTY without agent env", func(t *testing.T) {
		clearAgentEnv(t)
		stdinIsTerminal = func() bool { return true }
		stdoutIsTerminal = func() bool { return true }
		if NonInteractive() {
			t.Fatal("NonInteractive() = true on an interactive TTY")
		}
	})

	t.Run("FORCE_NO_TTY is non-interactive", func(t *testing.T) {
		clearAgentEnv(t)
		t.Setenv("FORCE_NO_TTY", "true")
		stdinIsTerminal = func() bool { return true }
		stdoutIsTerminal = func() bool { return true }
		if !NonInteractive() {
			t.Fatal("NonInteractive() = false with FORCE_NO_TTY")
		}
	})
}

func TestAgentPrefix(t *testing.T) {
	clearAgentEnv(t)
	if got := AgentPrefix(); got != "" {
		t.Fatalf("AgentPrefix() = %q outside agent env, want empty", got)
	}
	t.Setenv("GEMINI_CLI", "1")
	if got := AgentPrefix(); got != "[agent:gemini] " {
		t.Fatalf("AgentPrefix() = %q, want gemini prefix", got)
	}
}
