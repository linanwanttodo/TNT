// /meeting 处理器：打开由原生子代理成员组成的会议房间；所有状态与语法都在
// internal/cli/meeting 里，这里只是分派接缝。
//
// 来源：extensions/cli/src/ui/commands/handlers/meeting.ts
package handlers

import "github.com/linanwanttodo/TNT/internal/cli/meeting"

// HandleMeeting 处理 /meeting 命令。
func HandleMeeting(args []string) SlashCommandResult {
	output, err := meeting.MeetingHostSingleton.Handle(meeting.ParseMeetingCommand(args))
	if err != nil {
		return SlashCommandResult{Output: err.Error()}
	}
	return SlashCommandResult{Output: output}
}
