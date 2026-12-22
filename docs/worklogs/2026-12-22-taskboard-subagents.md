# 任务面板接入子代理运行台帐（2026-12-22）

`/tasks` 面板此前只聚合待办、后台作业与团队任务；子代理运行台帐尚未出现在统一视图。这一轮把当前会话的委托运行作为第四种来源接入投影、TUI 与文案。

## 实现

- `extensions/cli/src/services/taskBoard.ts`：
  - `BoardSource` 增加 `"subagent"`；`BoardInput` 接受 `subagents`（runId、agentType、status 的投影输入）。
  - 状态映射：`pending`/`waiting_input` -> `pending`，`running` -> `active`，`done` -> `done`，`failed`/`cancelled` -> `failed`；条目 id 为 `subagent-<runId>`，标题为 agentType，暂不可在面板内取消。
  - `buildTaskBoard` 通过 `listSubagentLedger(getCurrentSessionId())` 读取当前会话最近的 20 条台帐记录；读取失败按空列表处理。
  - `formatTaskBoard` 的来源列宽从 4 调整为 8，容纳 `subagent`。
- `extensions/cli/src/ui/TaskBoardSelector.tsx`：来源列宽同步到 8，避免子代理行挤压标题列。
- 文案与文档：`cmd.tasks` 英文/中文说明与 `docs/cli/slash-commands.mdx`、`docs/zh/cli/slash-commands.mdx` 的 `/tasks` 行更新为包含委托运行。
- 测试：
  - `services/taskBoard.test.ts` 新增委托运行状态映射与格式化用例；
  - 新增 `services/taskBoard.ledger.test.ts`：mock 当前会话 id，向真实台帐写入本会话与另一会话记录，断言 `buildTaskBoard()` 只投影当前会话的委托运行；
  - `ui/TaskBoardSelector.test.tsx` 的 mock 面板增加 subagent 行并断言渲染出 `subagent` 与 `reviewer`。

## 测试与验证

- 定向测试 `taskBoard.test.ts`、`taskBoard.ledger.test.ts`、`TaskBoardSelector.test.tsx`、`taskBoard` handler 共 7 例通过。
- CLI 全量测试（`TNT_DISABLE_RTK=1 npx vitest run`）：713 个文件通过、3 个跳过；5645 个用例通过、5 个跳过。
- `npx tsc --noEmit`、改动文件 ESLint 与 Prettier 检查均通过。

## 边界

- 面板只读取持久化台帐（每个父会话最近 20 条），不直接查询进程内 live run；`x` 仍然只取消运行中的后台 shell 作业。
- 状态映射把 `waiting_input` 展示为 `pending`，没有单独的等待输入徽标。
- 团队任务与子代理台帐的聚合仍按当前会话过滤，不展示其他父会话的运行。
