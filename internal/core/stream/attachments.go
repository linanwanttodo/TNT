// 每轮附件收集：把文件外部改动、plan 模式停留轮数、agent/skill 列表快照交给
// loop.AttachmentsEngine，生成一段尾部提醒文本。
package stream

import (
	"github.com/linanwanttodo/TNT/internal/core/loop"
	"github.com/linanwanttodo/TNT/internal/core/subagent"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

func collectAttachments(state *TurnState, mode string, isCompacting bool) string {
	if isCompacting || state == nil || state.Attachments == nil {
		return ""
	}
	changedFiles := tools.ChangedFilesSinceSeen()
	changes := make([]loop.FileChange, 0, len(changedFiles))
	for _, file := range changedFiles {
		changes = append(changes, loop.FileChange{Path: file.Path, Deleted: file.Deleted})
	}
	skillResult := utils.LoadMarkdownSkills()
	skills := make([]string, 0, len(skillResult.Skills))
	for _, skill := range skillResult.Skills {
		if skill.Enabled == nil || *skill.Enabled {
			skills = append(skills, skill.Name)
		}
	}
	attachments := state.Attachments.Next(loop.AttachmentInput{
		PlanMode:     mode == "plan",
		ChangedFiles: changes,
		Agents:       subagent.GetAgentNames(nil),
		Skills:       skills,
	})
	return loop.FormatAttachments(attachments)
}
