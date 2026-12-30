// `tnt plugin` 的测试：确认门与退出码；完整安装/卸载流程待插件执行器落盘。
//
// 来源：extensions/cli/src/commands/plugin.test.ts
package commands

import (
	"os"
	"strings"
	"testing"
)

func TestPluginCommand(t *testing.T) {
	originalHook := runPluginCommandHook
	t.Cleanup(func() { runPluginCommandHook = originalHook })

	t.Run("refuses to install without confirmation and exits non-zero", func(t *testing.T) {
		runPluginCommandHook = func(args []string, options PluginCommandRunOptions) (PluginCommandOutcome, error) {
			if options.Confirm != nil {
				t.Errorf("confirm = non-nil without a TTY, want nil")
			}
			return PluginCommandOutcome{
				OK: false,
				Output: "Plugin source:\n  formatter@local\n" +
					"Re-run with --yes to install without asking.",
			}, nil
		}
		lines := []string{}
		code := PluginCommand([]string{"install", "formatter"}, PluginCommandIO{
			Print: func(text string) { lines = append(lines, text) },
		})
		if code != 1 {
			t.Errorf("code = %d, want 1", code)
		}
		output := strings.Join(lines, "\n")
		for _, fragment := range []string{"Plugin source:", "--yes"} {
			if !strings.Contains(output, fragment) {
				t.Errorf("output = %q, missing %q", output, fragment)
			}
		}
	})

	t.Run("asks through the confirm callback and honours a no", func(t *testing.T) {
		var seenDisclosure string
		runPluginCommandHook = func(args []string, options PluginCommandRunOptions) (PluginCommandOutcome, error) {
			if options.Confirm == nil {
				t.Fatal("confirm = nil, want the injected callback")
			}
			confirmed, err := options.Confirm("Plugin source:\n  formatter@local")
			if err != nil {
				t.Fatalf("confirm: %v", err)
			}
			if confirmed {
				t.Error("confirmed = true, want false")
			}
			return PluginCommandOutcome{OK: false, Output: "Installation cancelled."}, nil
		}
		lines := []string{}
		code := PluginCommand([]string{"install", "formatter"}, PluginCommandIO{
			Print: func(text string) { lines = append(lines, text) },
			Confirm: func(disclosure string) (bool, error) {
				seenDisclosure = disclosure
				return false, nil
			},
		})
		if code != 1 {
			t.Errorf("code = %d, want 1", code)
		}
		if !strings.Contains(seenDisclosure, "formatter@local") {
			t.Errorf("disclosure = %q, want formatter@local", seenDisclosure)
		}
		if !strings.Contains(strings.Join(lines, "\n"), "cancelled") {
			t.Errorf("output = %q, want cancelled", strings.Join(lines, "\n"))
		}
	})

	t.Run("exits non-zero for an unknown plugin", func(t *testing.T) {
		runPluginCommandHook = func(args []string, options PluginCommandRunOptions) (PluginCommandOutcome, error) {
			return PluginCommandOutcome{OK: false, Output: "error: no plugin named ghost"}, nil
		}
		code := PluginCommand([]string{"disable", "ghost"}, PluginCommandIO{Print: func(string) {}})
		if code != 1 {
			t.Errorf("code = %d, want 1", code)
		}
	})

	t.Run("returns zero when the executor reports success", func(t *testing.T) {
		runPluginCommandHook = func(args []string, options PluginCommandRunOptions) (PluginCommandOutcome, error) {
			return PluginCommandOutcome{OK: true, Output: "Installed formatter@local"}, nil
		}
		lines := []string{}
		code := PluginCommand([]string{"install", "formatter", "--yes"}, PluginCommandIO{
			Print: func(text string) { lines = append(lines, text) },
		})
		if code != 0 {
			t.Errorf("code = %d, want 0", code)
		}
		if !strings.Contains(strings.Join(lines, "\n"), "Installed formatter@local") {
			t.Errorf("output = %q", strings.Join(lines, "\n"))
		}
	})

	t.Run("defaults print to stdout when no Print callback is given", func(t *testing.T) {
		runPluginCommandHook = func(args []string, options PluginCommandRunOptions) (PluginCommandOutcome, error) {
			return PluginCommandOutcome{OK: true, Output: "hello from plugin"}, nil
		}
		output := captureStdout(t, func() {
			if code := PluginCommand([]string{"list"}, PluginCommandIO{}); code != 0 {
				t.Errorf("code = %d, want 0", code)
			}
		})
		if !strings.Contains(output, "hello from plugin") {
			t.Errorf("output = %q", output)
		}
	})

	t.Run("passes every positional argument through for marketplace subcommands", func(t *testing.T) {
		var got []string
		runPluginCommandHook = func(args []string, options PluginCommandRunOptions) (PluginCommandOutcome, error) {
			got = append([]string(nil), args...)
			return PluginCommandOutcome{OK: true, Output: "ok"}, nil
		}
		code := RunPluginCommand([]string{"marketplace", "add", "local", "/tmp/market", "--yes"})
		if code != 0 {
			t.Fatalf("code = %d, want 0", code)
		}
		want := []string{"marketplace", "add", "local", "/tmp/market", "--yes"}
		if strings.Join(got, " ") != strings.Join(want, " ") {
			t.Fatalf("args = %v, want %v", got, want)
		}
	})

	t.Run("maps aliases to canonical actions", func(t *testing.T) {
		var got []string
		runPluginCommandHook = func(args []string, options PluginCommandRunOptions) (PluginCommandOutcome, error) {
			got = append([]string(nil), args...)
			return PluginCommandOutcome{OK: true, Output: "ok"}, nil
		}
		if code := RunPluginCommand([]string{"i", "formatter@" + "local"}); code != 0 {
			t.Fatalf("code = %d, want 0", code)
		}
		if len(got) < 2 || got[0] != "install" || got[1] != "formatter@local" {
			t.Fatalf("args = %v, want install formatter@local", got)
		}
	})

	t.Run("without a handler it reports the error and exits non-zero", func(t *testing.T) {
		runPluginCommandHook = func(args []string, options PluginCommandRunOptions) (PluginCommandOutcome, error) {
			return PluginCommandOutcome{}, os.ErrNotExist
		}
		lines := []string{}
		code := PluginCommand([]string{"list"}, PluginCommandIO{Print: func(text string) { lines = append(lines, text) }})
		if code != 1 {
			t.Errorf("code = %d, want 1", code)
		}
		if len(lines) == 0 || !strings.Contains(lines[0], "file does not exist") {
			t.Errorf("output = %v, want the error message", lines)
		}
	})
}
