# WP3.1 上下文预算分配器（2026-12-16，部分完成）

分支：`fix/p0-engine-reliability`

## 实现

- 修正测量口径：`processStreamingResponse` 返回本轮实际发送的历史条数
  `sentHistoryLength`（裁剪之后、转换请求之前），`streamChatResponse` 用它
  记录 provider 的 `promptTokens`。旧实现记录的是调用方数组长度，历史在回合
  中途增长时会低估或高估窗口占用。
- 新增 `compaction/resultBudget.ts`：
  - 五类结果：`read`、`command`、`search`、`image`、`other`，默认占窗口
    `0.2 / 0.12 / 0.1 / 0.05 / 0.08`。
  - `TNT_RESULT_BUDGET_<CLASS>` 可按类覆盖，解析失败回退默认，值夹在
    `0.01..0.5`。
  - `classifyResult` 按工具名分类；`resultBudgetForTool` 返回该类在给定窗口
    下的 token 上限。
  - 目前只提供预算计算，不改变任何裁剪行为；下一步由语义剪枝消费。
- 测试 `compaction/resultBudget.test.ts` 4 例：分类、各类默认值、覆盖与夹取、
  非法窗口与极小窗口的安全值。

## 测试

- engine 全量：430 个文件、3,681 个用例通过；`tsc --noEmit` 通过。

## 未完成

- 语义剪枝尚未实现：`resultBudget` 还没有接入 `compactToolResults`、
  `microCompact`、`toolOutputEviction` 或 `toolResultStorage`。
- 没有 200 轮长会话与工具结果洪泛的基线对比，压缩次数与 token 成本尚未测量。
- 压缩摘要的来源标记（哪段来自工具结果、哪段来自用户）尚未加入。
