# P0 引擎缺陷修复（2026-12-16）

分支：`fix/p0-engine-reliability`
依据：`docs/research/2026-12-16-architecture-review.md` 的 P0 清单。

## 1. 超限剪枝改为删除最旧回合（E2）

**做了什么：** `requestPreparation.ts` 的 `pruneHistoryToContextLimit` 不再调用 `pruneLastMessage`，改用已有的 `dropOldestHistoryTurn`；新增"最新真实用户提示词必保留"守卫，并按对象身份扣减 token。删除尾部删除用的 `pruneLastMessage` 及其 265 行测试。新增 `isImageObservationContent`，避免把工具后的图片观察误认成新一轮用户提示。

**为什么：** 原实现从尾部 `slice`，上下文超限时先丢当前请求或最新工具结果，且可能留下无主的图片观察消息。

**验证：** 新增"删除最旧回合并保留最新请求"与"图片观察后不丢当前提示"两条测试，旧实现上前者得到 4 条而非 3 条，后者会返回只剩观察消息的历史。`src/stream/requestPreparation.prune.test.ts` 4 项全绿。

## 2. 压缩摘要不再写入实时历史（E1）

**做了什么：** `handleToolCalls` 新增 `isCompacting`，压缩运行在无工具调用时既不写 ChatHistoryService 也不改本地历史；`streamChatResponse` 的两处调用（正常轮与中止轮）都透传该标志。

**为什么：** 摘要被写进实时历史会使 `historyGeneration` 前进，`replaceEngineHistoryIfGeneration` 随后失败，压缩被放弃但摘要轮留在 transcript。

**验证：** `handleToolCalls.test.ts` 新增"压缩时不持久化摘要"；`streamChatResponse.overflow.test.ts` 新增"压缩轮把 isCompacting 透传给 handleToolCalls"。

## 3. 重试预算合一且等待可中断（E4）

**做了什么：** `chatCompletionStreamWithBackoff` 默认只尝试一次，由外层 `withExponentialBackoff` 独占预算；重试等待改为可被 AbortSignal 中断；外层补上 `Retry-After`；预算耗尽时在错误上标记 `retryBudgetExhausted`，`streamChatResponse` 据此不再叠加轮级重试。移除了无意义的定时器 `unref`。

**为什么：** 两层各 10 次、循环再 3 次，单次故障最多可放大到上百次尝试；普通 `setTimeout` 让 Ctrl+C 与 headless 超时也要等满退避时间。

**验证：** `withExponentialBackoff.test.ts` 新增组合预算测试（旧实现 33 次，新实现 3 次）与中止等待测试；`retryAfter.test.ts` 保持通过。

## 4. 工具批次可中断（E3）

**做了什么：** `toolDispatch` 把 signal 传入 `ExecutionGate.run`，并用可中止的 race 包住工具执行；中断记录为 `canceled`，不计工具失败、不触发 PostToolUseFailure。`toolExecution` 在权限阶段发现已中止时，不再提示、不再启动后续调用，并为每个调用补一条 canceled 结果。

**为什么：** 原实现顺序检查权限、无条件等待全部调用，忽略 signal 的工具会把整个批次挂住；未启动的调用在中断后仍可能弹权限框。

**验证：** 新增 `toolDispatch.media.test.ts` 的"工具忽略 signal 时中止仍以 canceled 结束"，以及 `toolExecution.abort.test.ts` 的"中止后不启动、不提示任何调用"。

## 验证记录

- `npx vitest run`（extensions/cli）：634 个文件通过、3 个跳过；5,038 个用例通过、4 个跳过。
- `npx tsc --noEmit`：零错误。
- `npx prettier --check`：全部改动文件通过。
- `git diff --check`：无空白错误。

## 未做

- E5（OS 沙箱）与 E6（agent 质量评估）是工作包，不在本次修复范围。
- 独立复核代理在本环境卡住未返回结论，已停止；现有证据是全量测试、类型检查、格式检查与针对图片观察边界的自检。未提交。
