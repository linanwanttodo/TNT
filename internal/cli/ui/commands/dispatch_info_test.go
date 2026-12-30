// /info 斜杠命令测试：版本与工作目录、配置与模型信息、最坏情况降级。
//
// 来源：extensions/cli/src/ui/commands/dispatch.info.test.ts
package commands

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli/startup"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func infoTestAssistant() map[string]any {
	return map[string]any{"prompts": []any{}}
}

func TestDispatchInfoIncludesVersionAndWorkingDirectory(t *testing.T) {
	// 版本号由 package.json 决定，测试只断言前缀；目录与模型名可精确断言。
	startup.SetInfoHooks(
		func() (startup.InfoConfigState, bool) {
			return startup.InfoConfigState{
				Config:     &startup.InfoConfigInfo{Name: "test-config"},
				ConfigPath: "/test/config.yaml",
			}, true
		},
		func() (startup.InfoModelInfo, bool, error) {
			return startup.InfoModelInfo{Name: "gpt-4"}, true, nil
		},
		func() (startup.InfoSession, error) {
			return startup.InfoSession{}, errors.New("Session not available")
		},
		func() string { return "/test/session.json" },
		nil,
	)
	wd, _ := os.Getwd()
	_ = wd
	assistant := infoTestAssistant()
	result := HandleSlashCommands("/info", assistant)
	if result == nil {
		t.Fatal("expected result")
	}
	for _, want := range []string{
		"CLI Information:",
		"Version: ",
		"Configuration:",
		"gpt-4",
		"Session:",
		"Session not available",
	} {
		if !strings.Contains(result.Output, want) {
			t.Fatalf("output missing %q: %q", want, result.Output)
		}
	}
	if !strings.Contains(result.Output, "Working Directory:") || !strings.Contains(result.Output, wd) {
		t.Fatalf("output missing working directory: %q", result.Output)
	}
	if result.Exit {
		t.Fatal("expected exit false")
	}
}

func TestDispatchInfoMissingModelInfo(t *testing.T) {
	startup.SetInfoHooks(
		func() (startup.InfoConfigState, bool) {
			return startup.InfoConfigState{
				Config:     &startup.InfoConfigInfo{Name: "test-config"},
				ConfigPath: "/test/config.yaml",
			}, true
		},
		func() (startup.InfoModelInfo, bool, error) {
			return startup.InfoModelInfo{}, false, nil
		},
		func() (startup.InfoSession, error) {
			return startup.InfoSession{}, errors.New("Session not available")
		},
		func() string { return "/test/session.json" },
		nil,
	)
	result := HandleSlashCommands("/info", infoTestAssistant())
	if result == nil || !strings.Contains(result.Output, "Not available") {
		t.Fatalf("unexpected result: %+v", result)
	}
}

func TestDispatchInfoConfigUnavailable(t *testing.T) {
	startup.SetInfoHooks(
		func() (startup.InfoConfigState, bool) { return startup.InfoConfigState{}, false },
		func() (startup.InfoModelInfo, bool, error) { return startup.InfoModelInfo{}, false, nil },
		func() (startup.InfoSession, error) {
			return startup.InfoSession{}, errors.New("Session not available")
		},
		func() string { return "" },
		nil,
	)
	result := HandleSlashCommands("/info", infoTestAssistant())
	if result == nil || !strings.Contains(result.Output, "Configuration service not available") {
		t.Fatalf("unexpected result: %+v", result)
	}
}

func TestDispatchInfoSessionTitleAndLocale(t *testing.T) {
	originalLocale := i18n.GetLocale()
	t.Cleanup(func() { i18n.SetLocale(originalLocale) })
	startup.SetInfoHooks(
		func() (startup.InfoConfigState, bool) {
			return startup.InfoConfigState{ConfigPath: ""}, true
		},
		func() (startup.InfoModelInfo, bool, error) { return startup.InfoModelInfo{}, false, nil },
		func() (startup.InfoSession, error) {
			return startup.InfoSession{Title: "Test Session", SessionID: "test-123"}, nil
		},
		func() string { return "/test-home/.tnt/cli-sessions/continue-cli-test-123.json" },
		nil,
	)
	result := HandleSlashCommands("/info", infoTestAssistant())
	if result == nil {
		t.Fatal("expected result")
	}
	for _, want := range []string{"Session:", "Test Session", "/test-home/.tnt/cli-sessions/", ".json"} {
		if !strings.Contains(result.Output, want) {
			t.Fatalf("output missing %q: %q", want, result.Output)
		}
	}
}
