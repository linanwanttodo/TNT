// 旧版内置斜杠命令：生成 shell 命令。
//
// 来源：core/commands/slash/built-in-legacy/cmd.ts
package built_in_legacy

import (
	"context"
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func commandIsPotentiallyDangerous(command string) bool {
	return strings.Contains(command, "rm -rf") ||
		strings.Contains(command, "sudo") ||
		strings.Contains(command, "cd / ")
}

// GenerateTerminalCommand 根据用户描述生成 shell 命令。
var GenerateTerminalCommand = core.SlashCommand{
	SlashCommandDescription: core.SlashCommandDescription{
		Name:        "cmd",
		Description: "Generate a shell command",
	},
	Run: func(ctx context.Context, sdk core.TntSDK) (<-chan *string, error) {
		out := make(chan *string, 32)
		go func() {
			defer close(out)
			yield := func(text string) bool {
				value := text
				select {
				case out <- &value:
					return true
				case <-ctx.Done():
					return false
				}
			}
			input := sdk.Input
			if strings.TrimSpace(input) == "" {
				yield("Please provide a description of the shell command you want to generate. For example, '/cmd List all files in the current directory'.")
				return
			}

			prompt := "The user has made a request to run a shell command. Their description of what it should do is:\n\n\"" + input + "\"\n\nPlease write a shell command that will do what the user requested. Your output should consist of only the command itself, without any explanation or example output. Do not use any newlines. Only output the command that when inserted into the terminal will do precisely what was requested. Here is the command:"

			cmd := ""
			buffer := ""
			done := false
			handleLine := func(line string) bool {
				if strings.HasPrefix(line, "```") && strings.HasSuffix(line, "```") {
					parts := strings.Split(line, " ")
					if len(parts) > 1 {
						cmd = strings.Join(parts[1:], " ")
						if len(cmd) >= 3 {
							cmd = cmd[:len(cmd)-3]
						}
					}
					return false
				}
				if strings.HasPrefix(line, ">") ||
					strings.HasPrefix(line, "``") ||
					strings.HasPrefix(line, "\\begin{") ||
					strings.TrimSpace(line) == "" {
					return true
				}
				cmd = util.RemoveQuotesAndEscapes(strings.TrimSpace(line))
				return false
			}
			if sdk.LLM != nil {
				_, _ = sdk.LLM.StreamComplete(ctx, prompt, &core.LLMFullCompletionOptions{}, func(chunk string) error {
					if done {
						return nil
					}
					buffer += chunk
					lines := strings.Split(buffer, "\n")
					buffer = lines[len(lines)-1]
					for _, line := range lines[:len(lines)-1] {
						fmt.Println(line)
						if !handleLine(line) {
							done = true
							return nil
						}
					}
					return nil
				})
			}
			if !done && buffer != "" {
				handleLine(buffer)
			}

			yield("Generated shell command: " + cmd)
			if commandIsPotentiallyDangerous(cmd) {
				yield("\n\nWarning: This command may be potentially dangerous. Please double-check before pasting it in your terminal.")
			} else if sdk.IDE != nil {
				_ = sdk.IDE.RunCommand(ctx, cmd, nil)
			}
		}()
		return out, nil
	},
}
