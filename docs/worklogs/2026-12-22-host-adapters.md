# 宿主适配统一：prepareTurn 与标题生成（2026-12-22）

移植并适配自 `6e3053649`（`feat(engine): converge host turn preparation and titles`），
按当前 main 的 `extensions/cli/src` 布局与更新后的 API 落地。

## 实现

- 新增 `extensions/cli/src/session/prepareTurn.ts`：
  - `prepareTurn` 统一打开/创建会话、按需生成并前置系统消息、初始化
    ChatHistoryService，并返回 `{ session, systemMessage, history, resumed }`。
    在 CLI 中改用 `engineServices().chatHistory`，服务拒绝初始化时不影响本轮。
  - `requestHistory` 去掉历史头部的 system 项（流循环每轮自行注入），没有
    system 项时原样返回同一数组，避免复制与身份变化。
  - `leadingSystemMessage` 供宿主读取系统提示文本。
  - 生成系统消息与校验 stored profile 通过动态导入 `agent/systemMessage.ts`
    和 `agent/promptProfiles.ts` 完成，避免新增 `session <-> agent` 静态环。
- 新增 `extensions/cli/src/session/title.ts`：`generateSessionTitle`、
  `titleSessionIfUntitled`、`firstUserText`。保留 main 的标题角色路由：
  动态导入 `services/modelRouting.ts`，调用 `resolveRoleModel("title", ...)`
  后交给 `ChatDescriber.describeWithBaseLlmApi`，避免新增 `session <-> services`
  静态环；describer 失败或为空时回退到首条用户提示（剥离 hook notes，跳过
  hidden 项，单行截断至 60 字符）。
- 四个 surface 与 VS Code 的请求历史统一经过 `requestHistory`：
  - TUI：`useChat.stream.helpers.ts` 的两条 `runAgentTurn` 路径。
  - headless：`commands/chat.ts` 的 `getStreamingResponse`。
  - serve：`commands/serve.helpers.ts` 的 `streamServeResponse`，并以
    `titleServeSessionIfUntitled` 薄包装统一标题逻辑。
  - ACP：`acp/worker.ts` 的 `startAgentTurn`。
  - VS Code：`VsCodeEngineHost.ts` 在 `startVsCodeEngineTurn` 中处理
    `servedHistory(...)`；为保持 `hostBoundary.test.ts` 的 CLI 导入冻结账本，
    `requestHistory` 由 `session/controller.ts` 重新导出，未新增 CLI 模块导入。
- 标题生成统一：删除 `useChat.helpers.ts` 中重复的 `generateSessionTitle` 与
  `commands/serve.helpers.ts` 中重复的 `firstUserText`；TUI、headless、serve、ACP
  均调用 `titleSessionIfUntitled`。
- ACP 生命周期 hook 补齐：打开会话时 `prepareTurn({ session,
initializeChatHistory: true })` 并发 `SessionStart`（`startup`/`resume`，模型
  未配置时省略 model 字段），prompt 前发 `UserPromptSubmit`（被阻断时以
  `refusal` 结束），正常结束发 `Stop`，关闭会话发 `SessionEnd`；会话笔记与
  prompt 上下文通过 `composeServedPrompt` 前置到文本内容，同时保留附件与 mention
  展开。
- `commands/serve.ts` 改用 `prepareTurn` 构造/恢复会话并注入系统消息与初始化
  ChatHistoryService；`resumedSession` 取 `prepared.resumed`。
- 文档：新增 `extensions/cli/spec/host-adapters.md`，更新 `spec/index.md` 索引。

## 测试与验证

- 新增 `src/session/prepareTurn.test.ts`（5 例）：系统消息只生成一次且不进入请求
  历史、恢复会话的 resumed/旧系统消息、压缩后的请求历史、无 system 项时同一数组、
  无会话时创建。
- 新增 `src/session/title.test.ts`（5 例）：describer 命名、保留已有标题、失败
  回退首条提示（去 hook notes）、`firstUserText` 跳过 hidden 项、单行截断。
- 验证通过：
  - `npx vitest run src/session/prepareTurn.test.ts src/session/title.test.ts
src/commands/serve.helpers.test.ts src/commands/serve.initialPrompt.test.ts
src/commands/serveSurface.test.ts src/ui/hooks/useChat.stream.maxSteps.test.ts
src/acp src/architecture.test.ts`：12 个文件、75 例通过。
  - 文档与守卫：`moduleDocsAccuracy`、`branding`、`headlessBoundScope`、
    `onboardingDoc` 共 4 个文件、23 例通过。
  - `npx tsc --noEmit`、Prettier、ESLint 对改动文件通过。
  - CLI 全量 `npx vitest run`：`TNT_DISABLE_RTK=1` 下除需先构建
    `dist/tnt.js` 的 eval 外全部通过；执行 `npm run build` 后 eval 7 例通过。
    （未禁用 RTK 时 `systemMessage.*` 3 个文件会因本机 PATH 中的 rtk 注入
    `userRules:rtk-guidance` 而失败，属于既有本地环境差异，改动不涉及这些文件。）
  - VS Code 全量 `npx vitest run`：21 个文件、258 例通过（含
    `hostBoundary.test.ts` 与 `VsCodeEngineHost.test.ts`）。
    临时 `extensions/vscode/node_modules` 符号链接未提交。
- 修复服务历史重载导致的重复 system：`ChatHistoryService.getHistory()`
  会在每轮把会话头部预置的 system 项带回，使 `requestHistory` 在 surface 的
  去重失效并让请求带两个 system 消息。现在 `streamChatResponse` 计算
  retained-history 时跳过头部 system 项，`processStreamingResponse` 在裁剪/
  拼装前同样去掉它，`composeRequestMessages` 也忽略头部 system 项作为兜底；
  新增 `streamChatResponse.seededSystem.test.ts` 与
  `requestMessages.test.ts` 用例覆盖实际请求消息。

## 未完成

- 没有新增 ACP worker 的端到端 hook 用例：worker 入口在导入时即连接 stdio，
  单测需要先拆出可注入的会话端口；现有 ACP 单元测试通过。
- “同一输入在四个 surface 产生相同工具序列”的跨 surface e2e 尚未写成一条同断言
  用例。
