// 识别命令输出末尾停在标准输入提示符上的交互式提示：密码/口令类必须由键盘前的人回答，
// 确认或普通取值提示也可以由工具输入参数预先回答。这里只是模型可见的文本，UI 本地化自己的标签。
//
// 来源：core/tools/interactivePrompt.ts
package tools

import (
	"regexp"
	"strings"
)

// PromptDebounceMs 是判定输出末尾为提示符前需要静默的时长：
// 打印 "Password:" 后继续干活的程序不是等待，停在那里才是。
const PromptDebounceMs = 150

// InteractivePromptKind 是交互提示类型。
type InteractivePromptKind string

const (
	InteractivePromptPassword     InteractivePromptKind = "password"
	InteractivePromptConfirmation InteractivePromptKind = "confirmation"
	InteractivePromptInput        InteractivePromptKind = "input"
)

// InteractivePrompt 是一次识别出的交互提示。
type InteractivePrompt struct {
	Kind InteractivePromptKind
	// Masked 为真表示答案是必须隐藏、绝不回显或记录的秘密。
	Masked bool
	// Prompt 是命令自己的提示文本，取自输出最后一行。
	Prompt string
}

// ansiEscapePattern 匹配 CSI、OSC 与两字节转义序列；提示符常带颜色，
// 行里残留的裸 ESC 会让所有模式失配。
var ansiEscapePattern = regexp.MustCompile("\x1b\\[[0-?]*[ -/]*[@-~]|\x1b\\][^\x07]*(?:\x07|\x1b\\\\)|\x1b[@-_]")

var passwordPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\bpassword(?:\s+for\s+[^:]*)?\s*:\s*$`),
	regexp.MustCompile(`(?i)\bpassphrase(?:\s+for\s+[^:]*)?\s*:\s*$`),
	regexp.MustCompile(`(?i)\bpasscode(?:\s+for\s+[^:]*)?\s*:\s*$`),
	regexp.MustCompile(`(?i)\b(?:enter\s+)?pin(?:\s+for\s+[^:]*)?\s*:\s*$`),
	regexp.MustCompile(`(?:请输入|输入)?(?:密码|口令|验证码)\s*[：:]\s*$`),
}

var confirmationPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)[\[(]\s*(?:y\s*/\s*n|yes\s*/\s*no|j\s*/\s*n|是\s*/\s*否)\s*[\])]\s*[:?？]?\s*$`),
	regexp.MustCompile(`(?i)(?:are you sure|do you want to continue|do you want to proceed|continue\?|proceed\?|overwrite\?|replace\?|confirm\?|ok to proceed)\b[^\n]*$`),
	regexp.MustCompile(`(?:是否继续|是否覆盖|是否替换|要继续吗|请确认)\s*[?？]?\s*$`),
}

var inputEndingPattern = regexp.MustCompile(`[:?？]\s*$`)

var carriageReturnPattern = regexp.MustCompile(`\r\n?`)

func stripAnsi(text string) string {
	return ansiEscapePattern.ReplaceAllString(text, "")
}

func lastNonEmptyLine(text string) string {
	lines := strings.Split(text, "\n")
	for index := len(lines) - 1; index >= 0; index-- {
		line := strings.TrimSpace(lines[index])
		if len(line) > 0 {
			return line
		}
	}
	return ""
}

// DetectInteractivePrompt 查看命令输出末尾是否在等待输入；没有返回 nil
// （对应 TS 的 undefined）。
//
// 强提示（密码或确认）只要出现在最后一行任意位置即识别；普通取值提示只在输出停在
// 行中（没有换行结尾）时才算，因为以 ':' 结尾再换行的行通常是普通输出。
func DetectInteractivePrompt(output string) *InteractivePrompt {
	if output == "" {
		return nil
	}
	clean := carriageReturnPattern.ReplaceAllString(stripAnsi(output), "\n")
	prompt := lastNonEmptyLine(clean)
	if prompt == "" {
		return nil
	}

	// 光标仍停在提示符那一行：后面没有换行。
	midLine := !strings.HasSuffix(clean, "\n")
	for _, pattern := range passwordPatterns {
		if pattern.MatchString(prompt) {
			return &InteractivePrompt{Kind: InteractivePromptPassword, Masked: true, Prompt: prompt}
		}
	}
	if midLine {
		for _, pattern := range confirmationPatterns {
			if pattern.MatchString(prompt) {
				return &InteractivePrompt{Kind: InteractivePromptConfirmation, Masked: false, Prompt: prompt}
			}
		}
		if inputEndingPattern.MatchString(prompt) {
			return &InteractivePrompt{Kind: InteractivePromptInput, Masked: false, Prompt: prompt}
		}
	}
	return nil
}
