# 工具结果预算接入（2026-12-22）

来源 `8a9d4c5c1` 的 `compaction/resultBudget.ts` 已经在 main 上，但此前只提供纯计算，没有接入任何裁剪路径；环境变量名还带着 `TNT_` 前缀，而仓库的 branding 清单只接受文档化的 `TNT_` 名称。这一轮把它接到工具结果落盘阈值，并收敛命名。

## 实现

- `extensions/cli/src/compaction/resultBudget.ts`：per-class 覆盖变量改为 `RESULT_BUDGET_<CLASS>`（无 `TNT_` 前缀），与 branding 环境接口保持一致；数值仍是窗口比例，缺省与夹取规则不变。
- `extensions/cli/src/stream/toolResultStorage.ts` 新增 `inlineLimitForTool(toolName, contextWindow)`：
  - 取 `maxInlineToolResultChars()` 与 `resultBudgetForTool()` 的较小值；
  - 用户提供较小的 `TNT_MAX_TOOL_RESULT_CHARS` 时仍可进一步收紧；
  - `spillOversizedToolResult` 使用按工具类别计算的限额，因此 Read/Command/Search/Image/Other 在长会话中不会无限占用同一窗口。
- 测试：`toolResultStorage.test.ts` 新增类别预算与显式小覆盖用例；`resultBudget.test.ts` 改用新环境变量名；`branding.test.ts` 保持环境接口零漂移。

## 测试与验证

- 针对性测试：`toolResultStorage`、`resultBudget`、`branding`、`namingLedger` 共 23 例通过。
- `npm run build:bundle` 后 `TNT_DISABLE_RTK=1 npx vitest run`：707 个文件通过、3 个跳过；5606 个用例通过、5 个跳过。
- `npx tsc --noEmit` 通过；改动文件 Prettier/ESLint 检查通过。
- VS Code 检查将在推送前补跑并记录。

## 边界

- 这一轮只把预算接到工具结果落盘阈值（第一道、最直接的裁剪点）；`compactToolCallOutputs`、`microCompact` 与 `toolOutputEviction` 仍使用各自的固定策略。语义剪枝和 200 轮长会话 token/缓存基线尚未实现。
- 环境变量名改动只影响此前未文档化、未接入的预算覆盖变量；正式环境接口仍以 `branding.test.ts` 为准。
