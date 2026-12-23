# 未知审阅模型时列出已配置模型（2026-12-23）

## 问题

在 `agent` 模式下，主代理调用 `Advisor` 时若传入一个未配置的模型名，工具回退到会话模型，但结果只说这个名字没配置，不告诉主代理有哪些已配置模型可选。`model` 参数说明也只说“在设置的 advisor 区列出”，而 CLI 主代理读不到设置界面，无法枚举可用模型。

## 根因

- `selectAdvisorModel` 在回退时只带 `requested`，`extensions/cli/src/tools/advisor.ts` 的 `fallbackNotice` 没有已配置模型列表可写。
- `Advisor` 的 `model` 参数说明指向设置 UI，没有任何可枚举的机制。

## 实现

- `core/advisor/advisorSelection.ts`：新增 `configuredReviewerNames(models)`，按配置顺序去重列出模型名，无名条目回退到 model id。
- `extensions/cli/src/tools/advisor.ts`：解析发生 fallback 时把 `available` 附在 `AdvisorReviewer` 上；`fallbackNotice` 在文案末尾追加 `Configured models: ...` 或 `No models are configured.`；`model` 参数说明改为说明未知名字会回退到会话模型且结果列出已配置模型。
- `docs/cli/advisor.mdx`、`docs/zh/cli/advisor.mdx`：补充未知名字回退与列出已配置模型的说明。
- `extensions/cli/src/tools/toolPrefixFingerprint.test.ts`、`extensions/cli/ARCHITECTURE-tnt.md`：工具前缀指纹从 `ced27ea3d85df86b`/51376 更新到 `d34351025cd2a165`/51378。
- `docs/worklogs/2026-12-23-advisor-model-list.md`：本日志。

## 测试与验证

- core `core/advisor/advisorSelection.vitest.ts`：新增 `configuredReviewerNames` 2 例（去重与 model id 回退、空列表）；先跑失败 2 例，实现后 19/19 通过。
- CLI `extensions/cli/src/tools/advisor.test.ts`：新增/扩展 4 处断言（agent 未知模型列出已配置、空列表提示、model 模式未知模型列出已配置、原有 fallback 断言）；先跑失败 4 例，实现后 30/30 通过。
- 工具守卫：`toolPrefixFingerprint`、`toolRegistry`、`builtInToolNames`、`documentedSurface` 等 5 个测试文件 49 例通过。
- Prettier 检查通过；core `tsc --noEmit` 通过；CLI `npx tsc --noEmit` 仍报主仓库已有的 6 个与本改动无关的隐式 any 错误（`MCPService`、`ui/commands`，主仓库同样复现）。

## 边界

- 只有在发生回退时结果里才附带已配置模型列表（成功时不刷屏）。
- 文案为英文，与工具输出的既有语言一致。
