# 已配置审阅模型无法初始化时的回退文案（2026-12-23）

## 问题

配置了 advisor 角色模型（或 `advisor.model` 指定了模型、主代理指定了模型），但该模型的 provider 不受支持、`createLlmApi` 返回 null 时，工具会回退到会话模型，结果文案却写成“未配置第二模型 / 未配置顾问模型”，与事实不符。用户看到的是“没有配置”，实际是配置了但客户端建不起来。

## 根因

`extensions/cli/src/tools/advisor.ts` 的 `resolveAdvisorReviewer` 在 `failedToBuild` 分支丢掉了回退原因与请求的模型名（`source: "session"`，无 `fallback` / `requested` / `available`），`fallbackNotice` 无匹配分支，最终落到 `selfReviewNotice` 的默认“未配置”文案。

## 实现

- `extensions/cli/src/tools/advisor.ts`：新增 `AdvisorReviewerFallback`，包含 `reviewer-unavailable`；`failedToBuild` 时带上 `fallback: "reviewer-unavailable"`、`requested`（模型 name，无名时用 model id）与 `available`（已配置模型名）；`fallbackNotice` 新增该分支文案。
- `docs/cli/advisor.mdx`、`docs/zh/cli/advisor.mdx`：补充“已配置审阅模型无法初始化客户端时同样回退并说明”。
- `docs/worklogs/2026-12-23-advisor-reviewer-unavailable.md`：本日志。

## 测试与验证

- `extensions/cli/src/tools/advisor.test.ts`：扩展 “falls back to the session model when the advisor model cannot build a client” 断言（`fallback`、`requested`、`source`），新增默认角色路径与 `model` 模式路径的工具级用例（不得出现“No second model was configured”，需包含 “could not be initialized” 与已配置模型列表）。先跑失败 3 例，实现后 32/32 通过。
- 工具守卫（`toolPrefixFingerprint`、`toolRegistry`、`builtInToolNames`、`documentedSurface`）与 prettier 检查通过；工具定义未改动，前缀指纹保持 `d34351025cd2a165`/51378。

## 边界

- `reviewer-unavailable` 的 `requested` 取模型 name，无 name 时取 model id；不改变 `selectAdvisorModel` 的选择逻辑。
