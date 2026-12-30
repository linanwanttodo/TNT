// .prompt 文件转斜杠命令。
//
// 来源：core/commands/slash/promptFileSlashCommand.ts
package slash

import (
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/promptfiles"
)

// SlashCommandFromPromptFile 解析 prompt 文件并构造斜杠命令；
// 解析失败时返回 nil（TS 的 null / 抛错路径）。
func SlashCommandFromPromptFile(path, content string) *core.SlashCommandWithSource {
	parsed, err := promptfiles.ParsePromptFile(path, content)
	if err != nil {
		return nil
	}
	source := "prompt-file-v2"
	if versionIsOne(parsed.Version) {
		source = "prompt-file-v1"
	}
	return &core.SlashCommandWithSource{
		SlashCommandDescription: core.SlashCommandDescription{
			Name:        parsed.Name,
			Description: parsed.Description,
			Prompt:      parsed.Prompt,
		},
		Source:                source,
		SourceFile:            path,
		OverrideSystemMessage: parsed.SystemMessage,
	}
}

func versionIsOne(version any) bool {
	switch value := version.(type) {
	case int:
		return value == 1
	case int64:
		return value == 1
	case float64:
		return value == 1
	case uint64:
		return value == 1
	}
	return false
}
