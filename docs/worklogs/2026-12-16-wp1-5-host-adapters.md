# WP1.5 宿主适配统一（2026-12-16）

分支：`fix/p0-engine-reliability`

## 实现

- 新增 `packages/engine/src/session/prepareTurn.ts`：
  - `prepareTurn` 统一打开/创建会话、按需生成并前置系统消息、初始化
    ChatHistoryService，并返回 `{ session, systemMessage, history, resumed }`。
  - `requestHistory` 去掉历史头部的 system 项（流循环每轮自行注入），没有
    system 项时原样返回同一数组，避免复制与身份变化。
  - `leadingSystemMessage` 供宿主读取系统提示文本。
  - `tnt serve` 不再自己拼系统消息再手动 slice，改用同一入口：`/state` 快照与
    请求头不会漂移。
- 新增 `packages/engine/src/session/title.ts`：`generateSessionTitle`、
  `titleSessionIfUntitled`、`firstUserText`。describer 失败时回退到首条用户
  提示（剥离 hook notes，单行截断）。TUI、headless、serve、ACP 全部改为调用
  这一份实现，删除三处重复的 ChatDescriber 调用。
- 四个 surface 与 VS Code 的请求历史统一经过 `requestHistory`：TUI/headless
  在 `runAgentTurn` 前处理，serve 在 `streamServeResponse` 里处理，ACP 与
  VS Code 处理 `getHistoryForLLM()`。
- ACP 生命周期 hook 补齐：打开会话时发 `SessionStart`（`startup`/`resume`，
  模型未配置时省略 model 字段），prompt 前发 `UserPromptSubmit`（被阻断时以
  `refusal` 结束），正常结束发 `Stop`，关闭会话发 `SessionEnd`；会话笔记与
  prompt 上下文通过 `composeServedPrompt` 前置到文本内容。
- 文档：`extensions/cli/spec/host-adapters.md` 记录契约、各 surface 用法、
  标题与 hook 规则，并加入 `spec/index.md`。

## 测试

- 新增 `src/session/prepareTurn.test.ts` 5 个用例：系统消息只生成一次且不进入
  请求历史、恢复会话的 resumed/旧系统消息、压缩后的请求历史、无 system 项时
  同一数组、无会话时创建。
- 新增 `src/session/title.test.ts` 4 个用例：describer 命名、保留已有标题、
  失败回退首条提示（去 hook notes）、`firstUserText`。
- 验证：engine 全量 `npx vitest run` 423 个文件、3,645 个用例通过；
  `tsc --noEmit` 通过。CLI 221 个文件、1,462 个用例通过；`tsc --noEmit`、
  eslint（改动文件）通过；`lint:any` 基线由 126 降到 124（41 文件）。
  VS Code `esbuild` 打包通过（`tsc:check` 在 core 的 `import.meta` 上仍有既有
  报错，与本次改动无关，CI 使用 esbuild）。

## 未完成

- 没有新增 ACP worker 的端到端 hook 用例：worker 入口在导入时就连接 stdio，
  单测需要先拆出可注入的会话端口。当前以代码路径与四个 surface 的统一入口
  覆盖。
- “同一输入在四个 surface 产生相同工具序列”的跨 surface e2e 尚未写成一条
  同断言用例；现有 e2e 各自覆盖各自 surface。
