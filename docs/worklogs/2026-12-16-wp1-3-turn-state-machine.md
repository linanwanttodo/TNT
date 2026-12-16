# WP1.3 回合状态机与事件日志（2026-12-16）

分支：`fix/p0-engine-reliability`

## 实现

- 新增 `packages/engine/src/loop/turnStateMachine.ts`：
  - 显式阶段：`created`、`preparing`、`requesting`、`streaming`、
    `executing_tools`、`awaiting_permission`、`awaiting_answer`、`compacting`、
    `settling` 与终态 `completed` / `interrupted` / `failed`。
  - 表驱动迁移；非法迁移抛出 `IllegalTurnTransitionError` 且状态不变；
    终态没有出边。
  - `TurnEventLog` 为每个回合写 append-only JSONL 到
    `<session-root>/turns/<turnId>.jsonl`，记录 `seq`、`timestamp`、`from`、
    `to`、`trigger`；默认路径由 `getSessionRoot(sessionId)` 派生，测试可传
    `logFile`。
  - `replayTurnLogFile` 返回最后已提交状态与记录；尾部半行标记 `truncated`
    并在下一次打开日志时清理，非终态日志通过 `recover()` 以
    `crash_recovery` 迁移到 `failed`，终态日志保持不变。
- 事件契约：`core/protocol/agentEvents.ts` 的 `AgentEvent` 增加
  `turn.state`（`from`、`to`、`trigger`）。
- `session/controller.ts` 在 `startTurnInScope` 中创建状态机；
  `emit` 观测语义事件驱动迁移（首个 delta -> `first_chunk`、
  `tool.started` -> `tool_batch_started`、`permission.requested` /
  `question.*` / `compaction.*` 对应迁移），每次迁移通过 `events.publish`
  发送 `turn.state`；完成前补齐 `response_complete` 再 `turn_completed`，
  中断与失败分别发送 `turn_interrupted` / `turn_failed`。乱序迁移记录 debug
  日志但不打断回合；日志打不开也不影响回合。
- 文档：`extensions/cli/spec/turn-state-machine.md` 写入状态、迁移表、日志与
  恢复规则，并加入 `spec/index.md`。

## 测试

- 新增 `src/loop/turnStateMachine.test.ts` 6 个用例：完整回合迁移与事件序列、
  非法迁移拒绝且状态不变、权限/问题等待迁移、日志重放得到同一终态、尾部撕裂
  崩溃恢复为 `failed`、终态日志不重复恢复。
- `src/session/controller.test.ts` 更新事件断言过滤 `turn.state`，并新增
  状态事件发射用例。
- 验证：engine `npx vitest run` 421 个文件、3,629 个用例通过；
  `tsc --noEmit` 通过；CLI `npx vitest run` 221 个文件、1,462 个用例通过；
  `npm run lint` 与 `lint:any`（126/41）通过；`npm run test:eval` 6 个用例通过；
  `npm run test:e2e` 39 个文件、133 个用例通过。

## 未完成

- `streamChatResponse` 内部的 `while (true)` 尚未改造成由状态机驱动的显式
  循环；当前状态机由 controller 观测事件推进并持久化迁移，非法迁移在
  controller 侧记录 debug 而不阻断流循环。下一步应把每轮迭代与工具批次
  本身变成状态机迁移。
- 本次改动尚未提交。
