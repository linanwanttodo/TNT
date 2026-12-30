// `tnt uninstall` 命令测试：保留数据、非 TTY 拒绝、purge 二次确认、--yes 与 JSON 输出。
//
// 来源：extensions/cli/src/commands/uninstall.test.ts
package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/storage"
)

type uninstallSeed struct {
	root       string
	home       string
	installDir string
	binLink    string
}

func seedUninstall(t *testing.T, tmp string) uninstallSeed {
	t.Helper()
	root := filepath.Join(tmp, ".tnt")
	home := filepath.Join(tmp, "home")
	installDir := filepath.Join(root, "cli", "package")
	binLink := filepath.Join(home, ".local", "bin", "tnt")
	if err := os.MkdirAll(filepath.Join(installDir, "dist"), 0o755); err != nil {
		t.Fatalf("mkdir install: %v", err)
	}
	if err := os.WriteFile(filepath.Join(installDir, "dist", "tnt.js"), []byte("//"), 0o644); err != nil {
		t.Fatalf("write tnt.js: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(binLink), 0o755); err != nil {
		t.Fatalf("mkdir bin: %v", err)
	}
	if err := os.WriteFile(binLink, []byte("#!/usr/bin/env node"), 0o755); err != nil {
		t.Fatalf("write bin link: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "sessions"), 0o755); err != nil {
		t.Fatalf("mkdir sessions: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "sessions", "s.jsonl"), []byte("chat"), 0o644); err != nil {
		t.Fatalf("write session: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "settings.json"), []byte("{}"), 0o644); err != nil {
		t.Fatalf("write settings: %v", err)
	}
	return uninstallSeed{root: root, home: home, installDir: installDir, binLink: binLink}
}

func uninstallOptions(seed uninstallSeed, write func(string)) UninstallCommandOptions {
	return UninstallCommandOptions{
		UninstallOptions: storage.UninstallOptions{
			Root:     seed.root,
			Home:     seed.home,
			Platform: "linux",
			Env:      map[string]string{},
		},
		Write: write,
	}
}

func TestUninstallCommandKeepsDataByDefaultWhenConfirmed(t *testing.T) {
	tmp := t.TempDir()
	seed := seedUninstall(t, tmp)
	var output []string
	options := uninstallOptions(seed, func(text string) { output = append(output, text) })
	options.IsTTY = boolPointer(true)
	options.Confirm = func(string) (string, error) { return "y", nil }
	outcome, err := UninstallCommand(options)
	if err != nil {
		t.Fatalf("UninstallCommand: %v", err)
	}
	if !outcome.Executed {
		t.Fatal("expected executed")
	}
	if _, err := os.Stat(seed.installDir); !os.IsNotExist(err) {
		t.Fatalf("install dir should be removed: %v", err)
	}
	if _, err := os.Stat(seed.binLink); !os.IsNotExist(err) {
		t.Fatalf("bin link should be removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(seed.root, "sessions", "s.jsonl")); err != nil {
		t.Fatalf("session should remain: %v", err)
	}
	if _, err := os.Stat(filepath.Join(seed.root, "settings.json")); err != nil {
		t.Fatalf("settings should remain: %v", err)
	}
	if !strings.Contains(strings.Join(output, "\n"), "Kept local data") {
		t.Fatalf("output = %v", output)
	}
}

func TestUninstallCommandRefusesWithoutConfirmationWhenNotTTY(t *testing.T) {
	tmp := t.TempDir()
	seed := seedUninstall(t, tmp)
	var output []string
	options := uninstallOptions(seed, func(text string) { output = append(output, text) })
	options.IsTTY = boolPointer(false)
	outcome, err := UninstallCommand(options)
	if err != nil {
		t.Fatalf("UninstallCommand: %v", err)
	}
	if !outcome.NeedsConfirmation || outcome.Executed {
		t.Fatalf("outcome = %+v", outcome)
	}
	if _, err := os.Stat(seed.installDir); err != nil {
		t.Fatalf("install dir should remain: %v", err)
	}
}

func TestUninstallCommandPurgesOnlyAfterSecondConfirmation(t *testing.T) {
	tmp := t.TempDir()
	seed := seedUninstall(t, tmp)
	answers := []string{"y", "nope"}
	var output []string
	options := uninstallOptions(seed, func(text string) { output = append(output, text) })
	options.Purge = true
	options.IsTTY = boolPointer(true)
	options.Confirm = func(string) (string, error) {
		if len(answers) == 0 {
			return "", nil
		}
		answer := answers[0]
		answers = answers[1:]
		return answer, nil
	}
	outcome, err := UninstallCommand(options)
	if err != nil {
		t.Fatalf("UninstallCommand: %v", err)
	}
	if outcome.Executed || !outcome.NeedsConfirmation {
		t.Fatalf("outcome = %+v", outcome)
	}
	if _, err := os.Stat(seed.root); err != nil {
		t.Fatalf("root should remain: %v", err)
	}

	answers2 := []string{"y", "delete"}
	options.All = true
	options.Purge = false
	options.Confirm = func(string) (string, error) {
		if len(answers2) == 0 {
			return "", nil
		}
		answer := answers2[0]
		answers2 = answers2[1:]
		return answer, nil
	}
	second, err := UninstallCommand(options)
	if err != nil {
		t.Fatalf("second UninstallCommand: %v", err)
	}
	if !second.Executed {
		t.Fatal("second run should execute")
	}
	if _, err := os.Stat(seed.root); !os.IsNotExist(err) {
		t.Fatalf("root should be removed: %v", err)
	}
}

func TestUninstallCommandSkipsPromptsWithYesAndRemovesStateDir(t *testing.T) {
	tmp := t.TempDir()
	seed := seedUninstall(t, tmp)
	var output []string
	options := uninstallOptions(seed, func(text string) { output = append(output, text) })
	options.Purge = true
	options.Yes = true
	outcome, err := UninstallCommand(options)
	if err != nil {
		t.Fatalf("UninstallCommand: %v", err)
	}
	if !outcome.Executed {
		t.Fatal("expected executed")
	}
	if _, err := os.Stat(seed.root); !os.IsNotExist(err) {
		t.Fatalf("root should be removed: %v", err)
	}
	if !strings.Contains(strings.Join(output, "\n"), "Purged all local data") {
		t.Fatalf("output = %v", output)
	}
}

func TestUninstallCommandPrintsJSONPlanAndResult(t *testing.T) {
	tmp := t.TempDir()
	seed := seedUninstall(t, tmp)
	var output []string
	options := uninstallOptions(seed, func(text string) { output = append(output, text) })
	options.Yes = true
	options.JSON = true
	if _, err := UninstallCommand(options); err != nil {
		t.Fatalf("UninstallCommand: %v", err)
	}
	var parsed struct {
		Plan struct {
			Root string `json:"root"`
		} `json:"plan"`
		Result struct {
			Removed []storage.UninstallRemoved `json:"removed"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(strings.Join(output, "\n")), &parsed); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if parsed.Plan.Root != seed.root {
		t.Fatalf("plan root = %q, want %q", parsed.Plan.Root, seed.root)
	}
	if len(parsed.Result.Removed) == 0 {
		t.Fatal("expected removed entries")
	}
}
