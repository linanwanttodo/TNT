// /tasks 处理器：打开统一任务板（待办、后台任务与团队任务），而不是只开团队任务列表。
//
// 来源：extensions/cli/src/ui/commands/handlers/taskBoard.ts
package handlers

// HandleTaskBoard 打开统一任务板。
func HandleTaskBoard() SlashCommandResult {
	return SlashCommandResult{OpenTaskBoard: true}
}
