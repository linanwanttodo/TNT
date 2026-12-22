# 旧工具结果摘录接入类别预算（2026-12-22）

工具结果预算此前只限制了落盘阈值，旧结果压缩仍统一按 5120 字符摘录。这一轮把同一个按工具类别的窗口预算接到 `compactToolCallOutputs`，让小窗口下不同类别的旧结果得到不同的保留量。

## 实现

- `core/util/toolResultCompaction.ts`：
  - `compactToolCallOutputs` 增加第三个参数 `ToolHistoryCompactionOptions`，其中 `maxExcerptCharsForTool(toolName)` 可为每种工具指定旧结果摘录预算。
  - `truncateToolResultContent` 接收并校验预算；缺失、非有限或小于 1 的值回退到 `DEFAULT_TOOL_RESULT_EXCERPT_CHARS`（5120）。
  - 已有的摘录内容、protected 工具（skill / artifact recovery）、`keepRecent`、缓存前缀稳定性行为不变。
- 新增 `extensions/cli/src/compaction/resultExcerptBudget.ts`：`compactedResultExcerptCharsForTool(toolName, contextWindow)` 取类别预算（`resultBudgetForTool`）与 5120 字符上限的较小值；没有有效窗口时返回 `undefined`，由核心默认值接管。大窗口保持原有 5120 字符行为，小窗口下 Read 保留多于 Bash/Search。
- 两个 CLI 调用点传入模型窗口：
  - `stream/streamChatResponse.autoCompaction.ts` 的 `handleAutoCompaction` 在同步压缩前调用 `getModelContextLimit(model)` 并传入预算回调；
  - `compaction/index.ts` 的 `compactChatHistory` 同样基于模型窗口构造回调。
- 测试：
  - 核心 `toolResultCompaction.vitest.ts` 新增 `compactToolCallOutputs budgets`（2 例）：按工具预算摘录、非法预算回退默认值；
  - 新增 `compaction/resultExcerptBudget.test.ts`（4 例）：宽窗口维持 5120、小窗口按类别递减、无有效窗口返回 `undefined`、极小窗口不为 0；
  - `compaction/index.test.ts` 新增小窗口下 Search 旧结果摘录短于 Read 的集成用例；
  - 三个 mock `utils/tokenizer.js` 的流式压缩测试补齐 `getModelContextLimit`。

## 测试与验证

- 核心测试 `npx vitest run util/toolResultCompaction.vitest.ts`：13 例通过。
- `extensions/cli` 针对性测试：`resultExcerptBudget`、`compaction/index`、`resultBudget` 共 51 例通过；随后三个流式压缩测试文件 19 例通过。
- CLI 全量测试（`TNT_DISABLE_RTK=1 npx vitest run`）：710 个文件通过、3 个跳过；5627 个用例通过、5 个跳过。
- `npx tsc --noEmit`、改动文件 ESLint 与 Prettier 检查均通过（`core/dist` 在本 worktree 重新构建）。

## 边界

- `microCompact` 的整条清空和 `toolOutputEviction` 的占位符替换仍保持原策略；这一轮只改变旧结果的摘录预算。
- `compactToolResults`（`ChatMessage[]` 路径）尚未接收类别回调，CLI 历史压缩走的是 `compactToolCallOutputs`。
- 200 轮长会话与语义剪枝的 token/缓存基线仍未建立。
