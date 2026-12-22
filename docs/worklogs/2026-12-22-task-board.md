# 统一任务面板入口（2026-12-22）

来源 `22dafc853` 的 `taskBoard` 纯投影已经存在于 `services/taskBoard.ts`，但此前只有测试覆盖，没有用户入口；`/tasks` 仍是 `/team tasks` 的团队任务专用列表。这一轮把三种来源接到同一个面板和斜杠命令。

## 实现

- 新增 `extensions/cli/src/ui/TaskBoardSelector.tsx`：
  - 每秒刷新 `buildTaskBoard()`，显示 todo、后台作业、团队任务的状态、来源、标题和 id；
  - 方向键移动，Esc 关闭；`x` 只取消当前选中的可取消后台作业，调用 `backgroundJobService.cancelJob(id)`，非后台作业给出明确提示。
- 新增 `extensions/cli/src/ui/commands/handlers/taskBoard.ts`，注册顶层 `/tasks` 命令返回 `openTaskBoard`。
- 导航层新增 `taskBoard` 屏幕并在 `screens/registry.tsx` 注册；`useChat` 的斜杠结果处理增加 `onShowTaskBoard` 回调并接上 `processSlashCommandResult`。
- `core/commands/registry/builtins.ts` 声明 `/tasks`，CLI i18n 中英分别增加 `cmd.tasks`；`/team tasks` 保留原有团队任务视图，不破坏现有入口。
- 新增 `TaskBoardSelector.test.tsx` 与 `taskBoard.test.ts`，验证三种来源同屏显示及 `/tasks` 打开统一面板。

## 测试与验证

- 针对性测试：`taskBoard.test.ts`、`TaskBoardSelector.test.tsx`、`team.test.ts`、`handlerCoverage.test.ts`、`namingLedger.test.ts` 全部通过。
- `npx tsc --noEmit`、改动文件的 ESLint 与 Prettier 检查通过。
- 真实 TUI（`dist/tnt.js`，pexpect 驱动）：`/tasks` 出现在斜杠命令建议中（49 条命令），提交后打开 `Task Board (0)` 面板显示 `No tasks or jobs.`；`x cancel job - Esc close - arrows navigate` 提示可见。
- 英文与中文 slash command 文档都补上 `/tasks`，`slashCommandsDoc.test.ts` 通过。
- 本地全量与 VS Code 检查将在推送前补跑并记录。

## 边界

- 团队任务的认领/完成仍在专门的 `TeamTasksSelector` 中；统一面板只显示，不重复实现团队任务更新逻辑。
- Todo 没有取消语义，后台作业以外的条目不提供 `x` 操作。
