# 工具中断声明与中止处理（2026-12-22）

移植并适配自 `596460368`。

## 实现

- `Tool` 契约新增必填 `interruptible: "signal" | "self" | "never"`：
  - `signal`：协作响应 `context.signal`，在昂贵工作前与批处理之间检查中止；
  - `self`：自己管理取消（如用户回答、客户端超时）；
  - `never`：没有取消窗口。
- 新增 `tools/abort.ts`：`ToolAbortError`、`throwIfAborted`、`combineAbortSignals`。
- 为所有内置工具、MCP 工具、动态构造工具（subagent/team/peer/task/workflow 等）
  补全声明；`fetch` 在请求前后检查中止并原样抛出中止错误，`globFiles`、
  `listFiles`、`searchCode`、`webSearch`、`astSearch`、`codebaseSearch`、`readFile`
  在开始工作前检查中止，`runTerminalCommand` 在启动进程前直接返回中止提示。
- 新增 `tools/interruptibility.test.ts`，并同步更新测试夹具。

## 测试

- 定向工具测试 7 个文件 100 例通过；`src/subagent` 与 `src/permissions` 共
  55 个文件 536 例通过（子代理执行）。
- 全量 `src/tools` 最终 80/81 文件、702/703 例通过，`codeMode.test.ts` 的
  一次时序失败单独重跑 8/8 通过。
- Prettier 与 ESLint 对改动文件通过；本地 worktree `tsc` 除 6 个未改动文件的
  既有隐式 any 外无报错（改动文件无类型错误）。
