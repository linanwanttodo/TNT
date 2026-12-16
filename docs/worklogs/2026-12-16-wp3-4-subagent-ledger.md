# WP3.4 子代理运行台帐（2026-12-16，部分完成）

分支：`fix/p0-engine-reliability`

## 实现

- 新增 `subagent/runtime/ledger.ts`：
  - `<global>/subagent-runs.json` 保存可序列化的运行记录：runId、子/父会话、
    realm、代理类型、时间、状态、待投递消息、teamRunId、结果。
  - `upsertSubagentLedgerEntry` / `updateSubagentLedgerEntry` 由 spawner 的创建
    与更新路径调用；`listSubagentLedger(parentSessionId?)` 按父会话过滤并按
    更新时间倒序。
  - 打开文件时把仍处于 `pending`/`running`/`waiting_input` 的记录结算为
    `failed`，结果写明“进程在运行结算前退出”，因为已经没有执行器能完成它。
  - `pruneSubagentLedger(keep=500)` 限制文件大小；写失败只记 warn，不阻断
    正在运行的子代理。
- 内存中的 `SubagentRun`（含 AbortController、模型客户端）保持原样，台帐只
  持久化可恢复的元数据，不试图复活一个已死进程的运行。

## 测试

- 新增 `subagent/runtime/ledger.test.ts` 3 例：运行中记录在重开后结算为
  failed、已完成的记录不被二次结算、按父会话过滤与保留最新 N 条。
- subagent 全量：23 个文件、148 个用例通过；engine 全量：433 个文件、
  3,694 个用例通过；`tsc --noEmit` 通过。

## 未完成

- 文件范围仲裁（多个子代理同时改同一文件）、token/步骤预算、递归取消与
  结构化报告尚未实现；当前取消仍依赖父 AbortController 与既有 executor 逻辑。
- 台帐没有接入 `TaskBoard`/`/tasks` UI，也没有按团队聚合的视图。
- 子代理进程崩溃时台帐记录要等下一次打开才结算，缺少运行中的心跳。
