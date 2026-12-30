// voice 子命令的参数解析与入口处理。
//
// 来源：extensions/cli/src/commands/voiceCli.ts
package commands

import "io"

const voiceCommandDescription = "Manage local speech-to-text models (list, download, use, delete)"

// ParseVoiceArgs 解析 `tnt voice [action] [model]` 的位置参数。
func ParseVoiceArgs(args []string) (action string, model string) {
	action = "list"
	if len(args) > 0 && args[0] != "" {
		action = args[0]
	}
	if len(args) > 1 {
		model = args[1]
	}
	return action, model
}

// RunVoiceCLI 是 voice 子命令的入口处理器。
func RunVoiceCLI(args []string, _ io.Writer, stderr io.Writer) int {
	action, model := ParseVoiceArgs(args)
	if err := VoiceCommand(action, model); err != nil {
		_, _ = io.WriteString(stderr, err.Error()+"\n")
		return 1
	}
	return 0
}

// RegisterVoiceCommand 注册 `tnt voice` 子命令。
func RegisterVoiceCommand(register func(name string, handler func(args []string, stdout, stderr io.Writer) int)) {
	register("voice", RunVoiceCLI)
}
