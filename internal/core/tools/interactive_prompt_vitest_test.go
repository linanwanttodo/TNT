// DetectInteractivePrompt 的识别测试。
//
// 来源：core/tools/interactivePrompt.vitest.ts
package tools

import "testing"

func TestDetectInteractivePrompt(t *testing.T) {
	t.Run("recognises sudo and plain password prompts as masked secrets", func(t *testing.T) {
		sudo := DetectInteractivePrompt("Reading package lists...\n[sudo] password for lin: ")
		if sudo == nil || sudo.Kind != InteractivePromptPassword || !sudo.Masked || sudo.Prompt != "[sudo] password for lin:" {
			t.Fatalf("sudo: unexpected %+v", sudo)
		}

		if plain := DetectInteractivePrompt("Password: "); plain == nil || plain.Kind != InteractivePromptPassword || !plain.Masked {
			t.Fatalf("plain: unexpected %+v", plain)
		}

		if ssh := DetectInteractivePrompt("lin@box's password: "); ssh == nil || !ssh.Masked {
			t.Fatalf("ssh: unexpected %+v", ssh)
		}

		if passphrase := DetectInteractivePrompt("Enter passphrase for key '/home/lin/.ssh/id_ed25519': "); passphrase == nil || !passphrase.Masked {
			t.Fatalf("passphrase: unexpected %+v", passphrase)
		}

		if chinese := DetectInteractivePrompt("请输入密码："); chinese == nil || chinese.Kind != InteractivePromptPassword || !chinese.Masked {
			t.Fatalf("chinese: unexpected %+v", chinese)
		}
	})

	t.Run("recognises y/n confirmations as non-masked answers", func(t *testing.T) {
		for _, line := range []string{
			"Proceed? [Y/n] ",
			"Overwrite file? (y/N) ",
			"Are you sure you want to remove the package? [y/N]",
			"Do you want to continue? ",
			"是否继续？[y/N]",
		} {
			detected := DetectInteractivePrompt("Some output\n" + line)
			if detected == nil {
				t.Errorf("%q: expected confirmation", line)
				continue
			}
			if detected.Kind != InteractivePromptConfirmation || detected.Masked || detected.Prompt != trimSpaces(line) {
				t.Errorf("%q: unexpected %+v", line, detected)
			}
		}
	})

	t.Run("recognises an unfinished value prompt at the end of the output", func(t *testing.T) {
		detected := DetectInteractivePrompt("Choose a branch: ")
		if detected == nil || detected.Kind != InteractivePromptInput || detected.Masked || detected.Prompt != "Choose a branch:" {
			t.Fatalf("unexpected %+v", detected)
		}
	})

	t.Run("does not treat an ordinary line followed by a newline as a prompt", func(t *testing.T) {
		for _, output := range []string{
			"Building project:\n",
			"Done.\n",
			"error: something failed\n",
			"log: Do you want to continue? done\n",
		} {
			if got := DetectInteractivePrompt(output); got != nil {
				t.Errorf("%q: expected nil, got %+v", output, got)
			}
		}
	})

	t.Run("ignores colour escapes and carriage-return redraws", func(t *testing.T) {
		coloured := DetectInteractivePrompt("\x1b[33m[sudo] password for lin:\x1b[0m ")
		if coloured == nil || coloured.Kind != InteractivePromptPassword || coloured.Prompt != "[sudo] password for lin:" {
			t.Fatalf("coloured: unexpected %+v", coloured)
		}

		redrawn := DetectInteractivePrompt("progress 10%\rprogress 50%\rProceed? [Y/n] ")
		if redrawn == nil || redrawn.Kind != InteractivePromptConfirmation || redrawn.Prompt != "Proceed? [Y/n]" {
			t.Fatalf("redrawn: unexpected %+v", redrawn)
		}
	})

	t.Run("returns no prompt for empty output", func(t *testing.T) {
		for _, output := range []string{"", "   \n"} {
			if got := DetectInteractivePrompt(output); got != nil {
				t.Errorf("%q: expected nil, got %+v", output, got)
			}
		}
	})
}

// trimSpaces 等价于 JS 的 String.prototype.trim（去掉首尾空白）。
func trimSpaces(value string) string {
	start := 0
	end := len(value)
	for start < end && isSpaceByte(value[start]) {
		start++
	}
	for end > start && isSpaceByte(value[end-1]) {
		end--
	}
	return value[start:end]
}

func isSpaceByte(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\v' || b == '\f'
}
