// CommandInputPrompt 测试：显示命令提示、Enter 提交、密码遮蔽、Backspace、Esc 取消。
//
// 来源：extensions/cli/src/ui/components/CommandInputPrompt.test.tsx
package components

import (
	"strings"
	"testing"

	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

type commandPromptCapture struct {
	answeredID    string
	answeredValue string
	cancelledID   string
}

func renderCommandPrompt(t *testing.T, request coreservices.CommandInputRequest) (*CommandInputPrompt, *commandPromptCapture) {
	t.Helper()
	capture := &commandPromptCapture{}
	prompt := NewCommandInputPrompt(CommandInputPromptProps{
		Request: request,
		OnAnswer: func(requestID, value string) {
			capture.answeredID = requestID
			capture.answeredValue = value
		},
		OnCancel: func(requestID string) { capture.cancelledID = requestID },
	})
	return prompt, capture
}

func TestCommandInputPrompt(t *testing.T) {
	t191SetLocaleEn(t)

	defaultRequest := func() coreservices.CommandInputRequest {
		return coreservices.CommandInputRequest{
			RequestID: "input-1",
			Prompt:    "Proceed? [Y/n]",
			Masked:    false,
			Command:   "apt upgrade",
		}
	}

	t.Run("shows the command's prompt and sends the typed line on Enter", func(t *testing.T) {
		prompt, capture := renderCommandPrompt(t, defaultRequest())
		frame := prompt.Render()
		if !strings.Contains(frame, "Proceed? [Y/n]") || !strings.Contains(frame, "apt upgrade") {
			t.Fatalf("frame missing prompt/command: %q", frame)
		}
		prompt.HandleKey("y", Key{})
		if !strings.Contains(prompt.Render(), "y") {
			t.Fatalf("frame missing typed value: %q", prompt.Render())
		}
		prompt.HandleKey("", Key{Return: true})
		if capture.answeredID != "input-1" || capture.answeredValue != "y" {
			t.Fatalf("answer = %q / %q, want input-1 / y", capture.answeredID, capture.answeredValue)
		}
	})

	t.Run("masks a secret prompt without showing the typed characters", func(t *testing.T) {
		request := coreservices.CommandInputRequest{
			RequestID: "input-2",
			Prompt:    "[sudo] password for lin:",
			Masked:    true,
		}
		prompt, capture := renderCommandPrompt(t, request)
		prompt.HandleKey("hunter2", Key{})
		frame := prompt.Render()
		if strings.Contains(frame, "hunter2") {
			t.Fatalf("masked prompt leaked typed characters: %q", frame)
		}
		if !strings.Contains(frame, "•••••••") {
			t.Fatalf("masked prompt missing bullets: %q", frame)
		}
		if !strings.Contains(frame, "never shown to the agent") {
			t.Fatalf("masked prompt missing hint: %q", frame)
		}
		prompt.HandleKey("", Key{Return: true})
		if capture.answeredID != "input-2" || capture.answeredValue != "hunter2" {
			t.Fatalf("answer = %q / %q, want input-2 / hunter2", capture.answeredID, capture.answeredValue)
		}
	})

	t.Run("deletes the last character with Backspace", func(t *testing.T) {
		prompt, capture := renderCommandPrompt(t, defaultRequest())
		prompt.HandleKey("yes", Key{})
		prompt.HandleKey("", Key{Backspace: true})
		prompt.HandleKey("", Key{Return: true})
		if capture.answeredValue != "ye" {
			t.Fatalf("value = %q, want ye", capture.answeredValue)
		}
	})

	t.Run("cancels with Esc instead of sending an answer", func(t *testing.T) {
		prompt, capture := renderCommandPrompt(t, defaultRequest())
		prompt.HandleKey("partial", Key{})
		prompt.HandleKey("", Key{Escape: true})
		if capture.cancelledID != "input-1" {
			t.Fatalf("cancel id = %q, want input-1", capture.cancelledID)
		}
		if capture.answeredID != "" {
			t.Fatalf("answer should not be called, got request %q", capture.answeredID)
		}
	})

	t.Run("submits an empty line for a prompt that offers a default", func(t *testing.T) {
		prompt, capture := renderCommandPrompt(t, defaultRequest())
		prompt.HandleKey("", Key{Return: true})
		if capture.answeredID != "input-1" || capture.answeredValue != "" {
			t.Fatalf("answer = %q / %q, want input-1 / empty", capture.answeredID, capture.answeredValue)
		}
	})
}
