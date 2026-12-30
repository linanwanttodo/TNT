// 重启参数重建：入口校验、固定形状、白名单 flag、危险值丢弃与操作数分隔。
// 来源：extensions/cli/src/services/UpdateService.restart.test.ts
package services

import (
	"reflect"
	"testing"

	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

const restartEntry = "/usr/local/bin/tnt"

func strPtr(v string) *string { return &v }

func TestBuildRestartArgs(t *testing.T) {
	t.Run("entry point validation: null and flag-shaped entry points are refused", func(t *testing.T) {
		if got := coreservices.BuildRestartArgs(nil, nil); got != nil {
			t.Fatalf("expected nil, got %v", got)
		}
		if got := coreservices.BuildRestartArgs(strPtr("--inspect"), nil); got != nil {
			t.Fatalf("expected nil for flag-shaped entry, got %v", got)
		}
		if got := coreservices.BuildRestartArgs(strPtr("-e"), nil); got != nil {
			t.Fatalf("expected nil for -e entry, got %v", got)
		}
		if got := coreservices.BuildRestartArgs(strPtr(""), nil); got != nil {
			t.Fatalf("expected nil for empty entry, got %v", got)
		}
	})

	t.Run("a valid bare entry point restarts without any captured spec", func(t *testing.T) {
		got := coreservices.BuildRestartArgs(strPtr(restartEntry), nil)
		want := []string{restartEntry}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("expected %v, got %v", want, got)
		}
	})

	t.Run("shape is fixed: entry point, subcommand, flag pairs, then -- operands", func(t *testing.T) {
		// flag 按 RESTART_FLAGS 表顺序输出，而非 options key 顺序——测试固定该形状。
		spec := &coreservices.CliLaunchSpec{
			Command: nil,
			Options: map[string]any{
				"print":  true,
				"resume": true,
				"model":  []string{"gpt-4"},
				"prompt": []string{"fix the bug"},
			},
			DeclaredOptions: []string{"print", "resume", "model", "prompt"},
			Operands:        []string{"hello world"},
		}
		got := coreservices.BuildRestartArgs(strPtr(restartEntry), spec)
		want := []string{
			restartEntry,
			"--model", "gpt-4",
			"--prompt", "fix the bug",
			"--print",
			"--resume",
			"--",
			"hello world",
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("expected %v, got %v", want, got)
		}
	})

	t.Run("subcommands are re-emitted before the flags", func(t *testing.T) {
		spec := &coreservices.CliLaunchSpec{
			Command:         strPtr("review"),
			Options:         map[string]any{"format": "json"},
			DeclaredOptions: []string{"format"},
			Operands:        []string{},
		}
		got := coreservices.BuildRestartArgs(strPtr(restartEntry), spec)
		want := []string{restartEntry, "review", "--format", "json"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("expected %v, got %v", want, got)
		}
	})

	t.Run("unknown or undeclared flags are dropped", func(t *testing.T) {
		spec := &coreservices.CliLaunchSpec{
			Command: nil,
			Options: map[string]any{
				"totallyUnknown": true,
				"print":          true,
				"model":          []string{"gpt-4"},
			},
			DeclaredOptions: []string{"print", "model"},
			Operands:        []string{},
		}
		got := coreservices.BuildRestartArgs(strPtr(restartEntry), spec)
		want := []string{restartEntry, "--model", "gpt-4", "--print"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("expected %v, got %v", want, got)
		}
	})

	t.Run("values that start with - are refused even when declared", func(t *testing.T) {
		spec := &coreservices.CliLaunchSpec{
			Command: nil,
			Options: map[string]any{
				"model":  []string{"--debug-flag"},
				"config": "/path/to/config.yaml",
				"format": "json",
			},
			DeclaredOptions: []string{"model", "config", "format"},
			Operands:        []string{},
		}
		got := coreservices.BuildRestartArgs(strPtr(restartEntry), spec)
		want := []string{restartEntry, "--config", "/path/to/config.yaml", "--format", "json"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("expected %v, got %v", want, got)
		}
	})

	t.Run("empty-string and non-string values are refused", func(t *testing.T) {
		spec := &coreservices.CliLaunchSpec{
			Command: nil,
			Options: map[string]any{
				"config":   "",
				"model":    []string{"valid-model"},
				"maxSteps": 42,
			},
			DeclaredOptions: []string{"config", "model", "maxSteps"},
			Operands:        []string{},
		}
		got := coreservices.BuildRestartArgs(strPtr(restartEntry), spec)
		want := []string{restartEntry, "--model", "valid-model", "--max-steps", "42"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("expected %v, got %v", want, got)
		}
	})

	t.Run("repeatable list options emit one pair per element", func(t *testing.T) {
		spec := &coreservices.CliLaunchSpec{
			Command: nil,
			Options: map[string]any{
				"allow":   []string{"Bash", "Read"},
				"exclude": []string{"Write", "--hacked"},
			},
			DeclaredOptions: []string{"allow", "exclude"},
			Operands:        []string{},
		}
		got := coreservices.BuildRestartArgs(strPtr(restartEntry), spec)
		want := []string{
			restartEntry,
			"--allow", "Bash",
			"--allow", "Read",
			"--exclude", "Write",
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("expected %v, got %v", want, got)
		}
	})

	t.Run("operands go behind a -- separator so a dash-leading operand stays positional", func(t *testing.T) {
		spec := &coreservices.CliLaunchSpec{
			Command:         strPtr("checks"),
			Options:         map[string]any{},
			DeclaredOptions: []string{},
			Operands:        []string{"list", "-rf", "--bad-flag"},
		}
		got := coreservices.BuildRestartArgs(strPtr(restartEntry), spec)
		want := []string{restartEntry, "checks", "--", "list", "-rf", "--bad-flag"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("expected %v, got %v", want, got)
		}
	})

	t.Run("an unsafe subcommand is dropped but the rest still restarts", func(t *testing.T) {
		spec := &coreservices.CliLaunchSpec{
			Command:         strPtr("--dangerous-subcommand"),
			Options:         map[string]any{"print": true},
			DeclaredOptions: []string{"print"},
			Operands:        []string{},
		}
		got := coreservices.BuildRestartArgs(strPtr(restartEntry), spec)
		want := []string{restartEntry, "--print"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("expected %v, got %v", want, got)
		}
	})

	t.Run("captureCliLaunchSpec stores and getCapturedCliLaunchSpec returns the spec", func(t *testing.T) {
		spec := coreservices.CliLaunchSpec{
			Options:         map[string]any{},
			DeclaredOptions: []string{},
			Operands:        []string{},
		}
		coreservices.CaptureCliLaunchSpec(spec)
		got := coreservices.GetCapturedCliLaunchSpec()
		if got == nil {
			t.Fatalf("expected captured spec")
		}
		if !reflect.DeepEqual(*got, spec) {
			t.Fatalf("expected %+v, got %+v", spec, *got)
		}
	})
}
