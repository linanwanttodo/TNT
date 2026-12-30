// ChatScreenContent 测试：命令输入提示替换正常输入框，回答与取消回到调用方。
//
// 来源：extensions/cli/src/ui/components/ChatScreenContent.commandInput.test.tsx
package components

import (
	"strings"
	"testing"
)

func TestChatScreenContentCommandInput(t *testing.T) {
	t191SetLocaleEn(t)

	t.Run("replaces the normal composer with the waiting command's prompt", func(t *testing.T) {
		var answeredRequest, answeredValue string
		content := NewChatScreenContent(ChatScreenContentProps{
			ActiveCommandInput: &ActiveCommandInput{
				RequestID: "input-1",
				Prompt:    "Proceed? [Y/n]",
			},
			HandleCommandInputAnswer: func(requestID, value string) {
				answeredRequest = requestID
				answeredValue = value
			},
			RenderUserInput: func() string { return "NORMAL_INPUT" },
		})
		frame := content.Render()
		if !strings.Contains(frame, "Proceed? [Y/n]") {
			t.Fatalf("frame missing command prompt: %q", frame)
		}
		if strings.Contains(frame, "NORMAL_INPUT") {
			t.Fatalf("frame should replace the normal input: %q", frame)
		}
		content.HandleKey("y", Key{})
		content.HandleKey("", Key{Return: true})
		if answeredRequest != "input-1" || answeredValue != "y" {
			t.Fatalf("answer = (%q, %q), want (input-1, y)", answeredRequest, answeredValue)
		}
	})

	t.Run("returns to the normal composer once no prompt is waiting", func(t *testing.T) {
		content := NewChatScreenContent(ChatScreenContentProps{
			RenderUserInput: func() string { return "NORMAL_INPUT" },
		})
		if !strings.Contains(content.Render(), "NORMAL_INPUT") {
			t.Fatalf("frame missing normal input: %q", content.Render())
		}
	})
}
