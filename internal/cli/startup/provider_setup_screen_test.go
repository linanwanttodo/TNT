// 首次配置向导的模型测试：按键状态机、协议选择、错误提示、免费层与设备码登录。
// TS 版通过 ink-testing-library 驱动渲染帧；Go 版直接向 Bubble Tea 模型送入按键并检查 View 与回调。
//
// 来源：extensions/cli/src/startup/ProviderSetupScreen.test.tsx
package startup

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/linanwanttodo/TNT/internal/core/auth"
	"github.com/linanwanttodo/TNT/internal/core/i18n"

	cliconfig "github.com/linanwanttodo/TNT/internal/cli/config"
)

type screenHarness struct {
	t               *testing.T
	screen          *ProviderSetupScreen
	onCompleteCalls int
	onCancelCalls   int
	completed       []cliconfig.ProviderSetup
}

func newScreenHarness(t *testing.T, completeErr error) *screenHarness {
	t.Helper()
	previousLocale := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previousLocale) })

	h := &screenHarness{t: t}
	h.screen = NewProviderSetupScreen(ProviderSetupScreenOptions{
		Embedded: true,
		OnComplete: func(setup cliconfig.ProviderSetup) error {
			h.onCompleteCalls++
			if completeErr != nil {
				return completeErr
			}
			h.completed = append(h.completed, setup)
			return nil
		},
		OnCancel: func() { h.onCancelCalls++ },
	})

	prevFetch := providerFetchModelIDs
	providerFetchModelIDs = func(context.Context, string, string, string) ([]string, error) {
		return nil, nil
	}
	t.Cleanup(func() { providerFetchModelIDs = prevFetch })
	return h
}

func (h *screenHarness) typeText(text string) {
	h.screen.Update(tea.KeyPressMsg{Text: text})
}

func (h *screenHarness) press(msg tea.KeyPressMsg) tea.Cmd {
	_, cmd := h.screen.Update(msg)
	return cmd
}

func (h *screenHarness) key(cmd tea.Cmd) {
	if cmd == nil {
		h.t.Fatal("expected a command from the screen")
	}
	msg := cmd()
	if msg == nil {
		return
	}
	h.screen.Update(msg)
}

func (h *screenHarness) frame() string {
	return h.screen.View().Content
}

func (h *screenHarness) expectContains(fragment string) string {
	h.t.Helper()
	frame := h.frame()
	if !strings.Contains(frame, fragment) {
		h.t.Fatalf("frame does not contain %q:\n%s", fragment, frame)
	}
	return frame
}

func TestProviderSetupScreen(t *testing.T) {
	t.Run("collects protocol, base URL, key and model in one box", func(t *testing.T) {
		h := newScreenHarness(t, nil)

		h.typeText("6")
		h.expectContains("❯ 6)")
		h.press(tea.KeyPressMsg{Code: tea.KeyEnter})
		h.expectContains("Base URL")
		// 预设协议预填默认 URL，读者可直接回车接受或输入替换。
		h.expectContains("http://localhost:11434/v1/")

		h.press(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
		h.typeText("http://127.0.0.1:8080/v1")
		h.press(tea.KeyPressMsg{Code: tea.KeyEnter})
		h.expectContains("API key")

		h.typeText("sk-local-key")
		h.expectContains(strings.Repeat("*", len("sk-local-key")))
		if strings.Contains(h.frame(), "sk-local-key") {
			t.Fatal("plaintext API key leaked into the frame")
		}
		h.press(tea.KeyPressMsg{Code: tea.KeyEnter})
		h.expectContains("Model name")

		h.typeText("qwen2.5-coder")
		h.press(tea.KeyPressMsg{Code: tea.KeyEnter})

		if h.onCompleteCalls != 1 {
			t.Fatalf("onComplete called %d times, want 1", h.onCompleteCalls)
		}
		got := h.completed[0]
		want := cliconfig.ProviderSetup{
			Protocol: "openai-compatible",
			APIBase:  "http://127.0.0.1:8080/v1",
			APIKey:   "sk-local-key",
			Model:    "qwen2.5-coder",
		}
		if got != want {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("requires an explicit protocol choice", func(t *testing.T) {
		h := newScreenHarness(t, nil)
		h.press(tea.KeyPressMsg{Code: tea.KeyEnter})
		h.expectContains("Choose a protocol before continuing")
	})

	t.Run("selects a protocol with the arrow keys", func(t *testing.T) {
		h := newScreenHarness(t, nil)
		h.press(tea.KeyPressMsg{Code: tea.KeyDown})
		h.expectContains("❯ 1)")
		h.press(tea.KeyPressMsg{Code: tea.KeyDown})
		h.expectContains("❯ 2)")
		h.press(tea.KeyPressMsg{Code: tea.KeyEnter})
		frame := h.expectContains("Base URL")
		if strings.Contains(frame, "Choose a protocol before continuing") {
			t.Fatal("arrow-selected protocol was not accepted")
		}
	})

	t.Run("keeps the key step open when the key is empty", func(t *testing.T) {
		h := newScreenHarness(t, nil)

		h.typeText("2")
		h.expectContains("❯ 2)")
		h.press(tea.KeyPressMsg{Code: tea.KeyEnter})
		h.expectContains("Base URL")
		h.press(tea.KeyPressMsg{Code: tea.KeyEnter})
		h.expectContains("API key")
		h.press(tea.KeyPressMsg{Code: tea.KeyEnter})
		h.expectContains("API key is required")
		if h.onCompleteCalls != 0 {
			t.Fatal("onComplete should not be called yet")
		}

		h.typeText("sk-test")
		h.expectContains(strings.Repeat("*", len("sk-test")))
		h.press(tea.KeyPressMsg{Code: tea.KeyEnter})
		h.expectContains("Model name")
		h.press(tea.KeyPressMsg{Code: tea.KeyEnter})

		if h.onCompleteCalls != 1 {
			t.Fatalf("onComplete called %d times, want 1", h.onCompleteCalls)
		}
		got := h.completed[0]
		if got.APIKey != "sk-test" || got.Model != "gpt-4.1" {
			t.Fatalf("got %+v, want apiKey=sk-test model=gpt-4.1", got)
		}
	})

	t.Run("cancels on Escape", func(t *testing.T) {
		h := newScreenHarness(t, nil)
		h.press(tea.KeyPressMsg{Code: tea.KeyEsc})
		if h.onCancelCalls != 1 || h.onCompleteCalls != 0 {
			t.Fatalf("cancel calls %d complete calls %d", h.onCancelCalls, h.onCompleteCalls)
		}
	})

	t.Run("cancels on Escape from the API-key step", func(t *testing.T) {
		h := newScreenHarness(t, nil)
		h.typeText("2")
		h.press(tea.KeyPressMsg{Code: tea.KeyEnter})
		h.expectContains("Base URL")
		h.press(tea.KeyPressMsg{Code: tea.KeyEnter})
		h.expectContains("API key")

		h.press(tea.KeyPressMsg{Code: tea.KeyEsc})
		if h.onCancelCalls != 1 || h.onCompleteCalls != 0 {
			t.Fatalf("cancel calls %d complete calls %d", h.onCancelCalls, h.onCompleteCalls)
		}
	})

	t.Run("takes typed text and Enter delivered in one read", func(t *testing.T) {
		h := newScreenHarness(t, nil)
		h.typeText("2")
		h.press(tea.KeyPressMsg{Code: tea.KeyEnter})
		h.expectContains("Base URL")

		// Bubble Tea 会把 "文本 + Enter" 拆成按键事件；先文本再回车等价于同一次读入。
		h.typeText("http://127.0.0.1:9000/v1")
		h.press(tea.KeyPressMsg{Code: tea.KeyEnter})
		h.expectContains("API key")
	})

	t.Run("keeps the box open and shows why saving failed", func(t *testing.T) {
		h := newScreenHarness(t, errProviderRejected)

		h.typeText("6")
		h.press(tea.KeyPressMsg{Code: tea.KeyEnter})
		h.expectContains("Base URL")
		h.press(tea.KeyPressMsg{Code: tea.KeyEnter})
		h.expectContains("API key")
		h.typeText("sk-test")
		h.press(tea.KeyPressMsg{Code: tea.KeyEnter})
		h.expectContains("Model name")
		h.typeText("qwen2.5-coder")
		h.press(tea.KeyPressMsg{Code: tea.KeyEnter})

		frame := h.frame()
		if !strings.Contains(frame, "Saving the model failed") {
			t.Fatalf("frame missing failure text:\n%s", frame)
		}
		if !strings.Contains(frame, "provider rejected the key") {
			t.Fatalf("frame missing failure reason:\n%s", frame)
		}
		if h.onCompleteCalls != 1 {
			t.Fatalf("onComplete called %d times, want 1", h.onCompleteCalls)
		}
	})

	t.Run("skips the API key step for the OpenCode Zen free tier", func(t *testing.T) {
		h := newScreenHarness(t, nil)

		h.typeText("9")
		h.expectContains("❯ 9)")
		for i := 0; i < 8; i++ {
			h.press(tea.KeyPressMsg{Code: tea.KeyDown})
		}
		h.expectContains("❯ 17)")
		h.press(tea.KeyPressMsg{Code: tea.KeyEnter})
		h.expectContains("Base URL")
		h.press(tea.KeyPressMsg{Code: tea.KeyEnter})
		h.expectContains("Model name")

		h.typeText("big-pickle")
		h.press(tea.KeyPressMsg{Code: tea.KeyEnter})

		if h.onCompleteCalls != 1 {
			t.Fatalf("onComplete called %d times, want 1", h.onCompleteCalls)
		}
		got := h.completed[0]
		want := cliconfig.ProviderSetup{
			Protocol: "opencode-zen-preset",
			APIBase:  "https://opencode.ai/zen/v1",
			APIKey:   "",
			Model:    "big-pickle",
		}
		if got != want {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("starts the OpenCode Go device login on an empty key", func(t *testing.T) {
		h := newScreenHarness(t, nil)

		loginCalls := 0
		prevLogin := providerLoginOpenCode
		providerLoginOpenCode = func(ctx context.Context, options auth.LoginOptions) (auth.OpenCodeLoginSession, error) {
			loginCalls++
			if options.OnDeviceCode != nil {
				options.OnDeviceCode(auth.DeviceCodeInfo{
					UserCode:        "CODE-1",
					VerificationURL: "https://opencode.ai/console/device",
				})
			}
			return auth.OpenCodeLoginSession{
				AccessToken:  "token-1",
				RefreshToken: "refresh-1",
				ExpiresAt:    1_900_000_000_000,
				Server:       "https://opencode.ai/console",
			}, nil
		}
		t.Cleanup(func() { providerLoginOpenCode = prevLogin })

		h.typeText("9")
		for i := 0; i < 9; i++ {
			h.press(tea.KeyPressMsg{Code: tea.KeyDown})
		}
		h.expectContains("❯ 18)")
		h.press(tea.KeyPressMsg{Code: tea.KeyEnter})
		h.expectContains("Base URL")
		h.press(tea.KeyPressMsg{Code: tea.KeyEnter})
		h.expectContains("sign in with OpenCode Go")

		cmd := h.press(tea.KeyPressMsg{Code: tea.KeyEnter})
		h.key(cmd)
		h.expectContains("Model name")

		h.typeText("kimi-k3")
		h.press(tea.KeyPressMsg{Code: tea.KeyEnter})

		if loginCalls != 1 {
			t.Fatalf("login called %d times, want 1", loginCalls)
		}
		if h.onCompleteCalls != 1 {
			t.Fatalf("onComplete called %d times, want 1", h.onCompleteCalls)
		}
		got := h.completed[0]
		if got.Protocol != "opencode-go-preset" || got.APIKey != "token-1" || got.Model != "kimi-k3" {
			t.Fatalf("got %+v", got)
		}
	})

	t.Run("takes a bare newline as Enter", func(t *testing.T) {
		h := newScreenHarness(t, nil)
		h.typeText("2")
		h.press(tea.KeyPressMsg{Code: 'j', Mod: tea.ModCtrl})
		h.expectContains("Base URL")
	})
}

type providerRejectedError struct{}

func (providerRejectedError) Error() string { return "provider rejected the key" }

var errProviderRejected = providerRejectedError{}
