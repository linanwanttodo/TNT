// 基础命令端到端测试：--version/--help、非法 flag、参数校验错误文案与超时提示。
// 来源：extensions/cli/e2e/basic-commands.test.ts
package e2e

import (
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/version"
)

func TestBasicCommandsVersion(t *testing.T) {
	ctx := createTestContext(t)
	result := runCLI(t, ctx, CLIRunOptions{Args: []string{"--version"}})

	if result.ExitCode != 0 {
		t.Fatalf("exit code = %d, want 0; stderr=%q", result.ExitCode, result.Stderr)
	}
	if result.Stdout != version.Version {
		t.Errorf("stdout = %q, want %q", result.Stdout, version.Version)
	}
	if result.Stderr != "" {
		t.Errorf("stderr = %q, want empty", result.Stderr)
	}
}

func TestBasicCommandsHelp(t *testing.T) {
	ctx := createTestContext(t)
	result := runCLI(t, ctx, CLIRunOptions{Args: []string{"--help"}})
	if result.ExitCode != 0 {
		t.Fatalf("exit code = %d, want 0", result.ExitCode)
	}
	for _, needle := range []string{
		"TNT",
		"AI-powered development assistant",
		"Options:",
		"-p, --print",
		"--config <path>",
		"--resume",
		"--readonly",
		"--auto",
		"--rule <rule>",
		"--prompt <prompt>",
	} {
		if !strings.Contains(result.Stdout, needle) {
			t.Errorf("--help stdout missing %q", needle)
		}
	}
}

func TestBasicCommandsHelpShowsCommands(t *testing.T) {
	ctx := createTestContext(t)
	result := runCLI(t, ctx, CLIRunOptions{Args: []string{"--help"}})
	if !strings.Contains(result.Stdout, "Commands:") {
		t.Errorf("--help stdout missing %q", "Commands:")
	}
}

func TestBasicCommandsInvalidFlag(t *testing.T) {
	ctx := createTestContext(t)
	result := runCLI(t, ctx, CLIRunOptions{
		Args:        []string{"--invalid-flag"},
		ExpectError: true,
	})
	if result.ExitCode == 0 {
		t.Fatalf("exit code = 0, want non-zero")
	}
	if !strings.Contains(result.Stderr+result.Stdout, "error") {
		t.Errorf("output missing \"error\": stdout=%q stderr=%q", result.Stdout, result.Stderr)
	}
}

func TestBasicCommandsRejectedMaxSteps(t *testing.T) {
	// 过去在 commander 的类型转换里直接抛错，终端什么都没打印；现在必须给出可读错误。
	ctx := createTestContext(t)
	result := runCLI(t, ctx, CLIRunOptions{
		Args:        []string{"-p", "--max-steps", "0", "hi"},
		ExpectError: true,
	})
	if result.ExitCode == 0 {
		t.Fatalf("exit code = 0, want non-zero")
	}
	if !strings.Contains(result.Stdout+"\n"+result.Stderr, "--max-steps expects a whole number") {
		t.Errorf("output missing --max-steps error: stdout=%q stderr=%q", result.Stdout, result.Stderr)
	}
}

func TestBasicCommandsRejectedServePort(t *testing.T) {
	ctx := createTestContext(t)
	result := runCLI(t, ctx, CLIRunOptions{
		Args:        []string{"serve", "--port", "abc"},
		ExpectError: true,
	})
	if result.ExitCode == 0 {
		t.Fatalf("exit code = 0, want non-zero")
	}
	output := result.Stdout + "\n" + result.Stderr
	if !strings.Contains(output, "--port expects a whole number") {
		t.Errorf("output missing --port error: %q", output)
	}
	if !strings.Contains(output, `"abc"`) {
		t.Errorf("output missing rejected value: %q", output)
	}
}

func TestBasicCommandsRejectedReviewFormat(t *testing.T) {
	ctx := createTestContext(t)
	result := runCLI(t, ctx, CLIRunOptions{
		Args:        []string{"review", "--format", "bogus"},
		ExpectError: true,
	})
	if result.ExitCode == 0 {
		t.Fatalf("exit code = 0, want non-zero")
	}
	if !strings.Contains(result.Stdout+"\n"+result.Stderr, `Unsupported --format "bogus" for tnt review`) {
		t.Errorf("output missing unsupported --format error: stdout=%q stderr=%q", result.Stdout, result.Stderr)
	}
}

func TestBasicCommandsTimeoutMessage(t *testing.T) {
	// 被超时杀掉的 CLI 不能伪装成一次空输出的成功运行。
	ctx := createTestContext(t)
	_, err := runCLIWithError(ctx, CLIRunOptions{
		Args:        []string{"--version"},
		Timeout:     time.Millisecond,
		ExpectError: true,
	})
	if err == nil {
		t.Fatal("expected timeout error, got nil")
	}
	if !strings.Contains(err.Error(), "timed out after 1ms") {
		t.Errorf("error = %q, want it to contain \"timed out after 1ms\"", err.Error())
	}
}
