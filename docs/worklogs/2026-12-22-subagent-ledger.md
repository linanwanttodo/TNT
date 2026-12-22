# 子代理运行台帐（2026-12-22）

移植自 `9b2bebcf5`（原提交位于 `packages/engine`，现路径为
`extensions/cli/src/subagent/runtime`）。分支：`lotus/subagent-ledger`。

## 实现

- 新增 `extensions/cli/src/subagent/runtime/ledger.ts`：
  - 通过 `globalDir()` 在全局目录保存 `<global>/subagent-runs.json`，写入使用
    `writeFileAtomically` 并确保目录存在；写入失败只记 warn，不阻断正在运行的
    子代理。
  - 记录可序列化的运行元数据：runId、子/父会话、realm、代理类型、时间、状态、
    待投递消息、teamRunId、结果。
  - `upsertSubagentLedgerEntry` / `updateSubagentLedgerEntry` 由 spawner 的创建
    与更新路径调用；`listSubagentLedger(parentSessionId?)` 按父会话过滤并按
    更新时间倒序。
  - 进程重新打开台帐时，把仍处于 `pending`/`running`/`waiting_input` 的记录
    结算为 `failed`，结果写明进程在运行结算前退出；已完成记录保持不变。
  - `pruneSubagentLedger(keep=500)` 保留最新记录；提供
    `resetSubagentLedgerForTests()`。
- 在 `extensions/cli/src/subagent/runtime/spawner.ts` 接入台帐：创建运行即写入
  记录并裁剪，更新运行同步状态、待投递消息、teamRunId 与结果，原有运行行为
  不变。

## 测试

- 新增 `extensions/cli/src/subagent/runtime/ledger.test.ts` 3 例：运行中记录在
  重开后结算为 failed、已完成的记录不被二次结算、按父会话过滤与保留最新 N 条。
  测试使用临时 `TNT_GLOBAL_DIR` 并在前后重置台帐状态。
- 定向测试 `npx vitest run src/subagent`：26 个文件、178 个用例通过。
- `npx tsc --noEmit`、Prettier 检查与 ESLint（改动文件）均通过。
- 架构与守卫测试（architecture、namingLedger、moduleDocsAccuracy、
  startupGraph）：18 个通过、3 个跳过。

## 未完成

- 台帐尚未接入 `TaskBoard`/`/tasks` UI，也没有按团队聚合的视图。
- 子代理进程崩溃时记录要等下一次打开才结算，缺少运行中的心跳。
- 文件范围仲裁（多个子代理同时改同一文件）、token/步骤预算、递归取消与
  结构化报告尚未实现。
