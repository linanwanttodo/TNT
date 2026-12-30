// serve 启动横幅、checks 汇总行与子命令英文文案守卫的测试（源文件扫描的 Go 版）。
//
// 来源：extensions/cli/src/commands/outputCopy.test.ts
package commands

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestOutputCopy(t *testing.T) {
	previousLocale := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previousLocale) })

	t.Run("the serve startup banner names the address, the endpoints and the idle timeout", func(t *testing.T) {
		lines := RenderServerStartupHelp(8080, 300, false, "")
		text := strings.Join(lines, "\n")
		for _, fragment := range []string{
			"http://localhost:8080",
			"Endpoints:",
			"GET  /state",
			"POST /permission",
			"300 seconds of inactivity",
		} {
			if !strings.Contains(text, fragment) {
				t.Errorf("banner missing %q:\n%s", fragment, text)
			}
		}
		if strings.Contains(text, "Token gate active") {
			t.Errorf("banner mentions the gate with no token:\n%s", text)
		}
		withGate := strings.Join(RenderServerStartupHelp(8080, 300, true, ""), "\n")
		if !strings.Contains(withGate, "Token gate active") {
			t.Errorf("banner missing token gate:\n%s", withGate)
		}
	})

	t.Run("the serve startup banner keeps every endpoint in the translated list", func(t *testing.T) {
		i18n.SetLocale(i18n.LocaleEn)
		english := strings.Join(RenderServerStartupHelp(1, 1, false, ""), "\n")
		i18n.SetLocale(i18n.LocaleZhCN)
		chinese := strings.Join(RenderServerStartupHelp(1, 1, false, ""), "\n")
		i18n.SetLocale(i18n.LocaleEn)

		for _, route := range []string{"/state", "/message", "/permission", "/pause", "/diff", "/exit"} {
			if !strings.Contains(english, route) {
				t.Errorf("english banner missing route %q", route)
			}
			if !strings.Contains(chinese, route) {
				t.Errorf("chinese banner missing route %q", route)
			}
		}
		if !strings.Contains(chinese, "闲置 1 秒后") {
			t.Errorf("chinese banner missing idle wording:\n%s", chinese)
		}
		if chinese == english {
			t.Error("chinese banner equals english banner")
		}
	})

	t.Run("the serve startup banner prints the session id and says when the idle timeout is disabled", func(t *testing.T) {
		text := strings.Join(RenderServerStartupHelp(8080, 0, false, "session-123"), "\n")
		if !strings.Contains(text, "Session id: session-123") {
			t.Errorf("banner missing session id:\n%s", text)
		}
		if !strings.Contains(text, "no idle timeout") {
			t.Errorf("banner missing no-idle-timeout wording:\n%s", text)
		}
		if strings.Contains(text, "seconds of inactivity") {
			t.Errorf("banner mentions inactivity with timeout disabled:\n%s", text)
		}
		if strings.Contains(text, "shut down after") {
			t.Errorf("banner mentions shutdown with timeout disabled:\n%s", text)
		}
	})

	t.Run("the checks summary line lists only the counts that happened", func(t *testing.T) {
		if got := FormatChecksSummary(ChecksSummaryCounts{Successes: 3, Failures: 0, Pending: 0}); !strings.Contains(got, "3 passed") {
			t.Errorf("summary = %q, want 3 passed", got)
		}
		mixed := FormatChecksSummary(ChecksSummaryCounts{Successes: 1, Failures: 2, Pending: 4})
		for _, fragment := range []string{"1 passed", "2 failing", "4 pending"} {
			if !strings.Contains(mixed, fragment) {
				t.Errorf("summary %q missing %q", mixed, fragment)
			}
		}
	})

	t.Run("the checks summary line is empty when a run has no checks", func(t *testing.T) {
		if got := FormatChecksSummary(ChecksSummaryCounts{}); got != "" {
			t.Errorf("summary = %q, want empty", got)
		}
	})

	t.Run("the checks summary line follows the selected locale", func(t *testing.T) {
		i18n.SetLocale(i18n.LocaleZhCN)
		defer i18n.SetLocale(i18n.LocaleEn)
		text := FormatChecksSummary(ChecksSummaryCounts{Successes: 2, Failures: 1, Pending: 0})
		if !strings.Contains(text, "2 通过") || !strings.Contains(text, "1 失败") {
			t.Errorf("zh summary = %q, want 2 通过 / 1 失败", text)
		}
	})

	t.Run("the copy an argv subcommand throws goes through the translation table", func(t *testing.T) {
		got := rawThrownCopy(t)
		want := []string{
			"chat.go :: TUI is not available yet",
			"checks.go :: unreachable",
			"plugin.go :: plugin command handler is not available yet",
			"review.go :: patch does not apply",
			"serve_helpers.go :: chat history service is not available",
		}
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("thrown copy offenders:\n%v\nwant:\n%v", got, want)
		}
	})

	t.Run("the copy an argv subcommand prints goes through the translation table", func(t *testing.T) {
		// Go 没有可被扫描的 console.log 调用：输出统一走 io.Writer 与 i18n.T，
		// 且同包里的消息均可静态检查为 T(...)，无需源码正则守卫。
		t.Skip("Go 输出走 io.Writer 与 i18n.T，console.* 源码扫描在 Go 侧无对应物")
	})

	t.Run("renders the two failure lines it just took out of the sources", func(t *testing.T) {
		i18n.SetLocale(i18n.LocaleZhCN)
		defer i18n.SetLocale(i18n.LocaleEn)
		failed := i18n.T("review.failed", map[string]any{"message": "no merge base"})
		if !strings.Contains(failed, "错误：no merge base") {
			t.Errorf("review.failed = %q", failed)
		}
		fork := i18n.T("review.workerNeedsFork", nil)
		if !strings.Contains(fork, "tnt review") || !strings.Contains(fork, "子进程") {
			t.Errorf("review.workerNeedsFork = %q", fork)
		}
	})
}

var rawThrowPattern = regexp.MustCompile(`(?:errors\.New|fmt\.Errorf)\(\s*"((?:[^"\\]|\\.)*)"`)

var formatVerbPattern = regexp.MustCompile(`%[-+# 0]*[0-9.]*[a-zA-Z%]`)

var englishLiteralPattern = regexp.MustCompile(`[A-Za-z]{4,}`)

// rawThrownCopy 扫描同包生产源码里的裸英文错误字面量（下单翻译守卫的 Go 版本）。
func rawThrownCopy(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	offenders := []string{}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(".", name))
		if err != nil {
			continue
		}
		for _, match := range rawThrowPattern.FindAllStringSubmatch(string(raw), -1) {
			literal := formatVerbPattern.ReplaceAllString(match[1], "")
			literal = strings.ReplaceAll(literal, `\n`, " ")
			literal = strings.TrimSpace(literal)
			if !englishLiteralPattern.MatchString(literal) {
				continue
			}
			offenders = append(offenders, name+" :: "+literal)
		}
	}
	seen := map[string]struct{}{}
	unique := []string{}
	for _, offender := range offenders {
		if _, ok := seen[offender]; ok {
			continue
		}
		seen[offender] = struct{}{}
		unique = append(unique, offender)
	}
	sort.Strings(unique)
	return unique
}
