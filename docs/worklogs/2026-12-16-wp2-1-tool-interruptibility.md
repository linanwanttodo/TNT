# WP2.1 工具可中断契约（2026-12-16）

分支：`fix/p0-engine-reliability`

## 实现

- `Tool` 接口新增必填 `interruptible: "signal" | "self" | "never"`：
  - `signal`：配合 `context.signal` 提前返回；
  - `self`：自己拥有取消/超时（用户回答、客户端超时、子代理执行器）；
  - `never`：没有可取消的窗口。
    新增工具漏写声明会直接编译失败。
- 50 个内建工具字面量全部声明；MCP 动态工具声明为 `self`（SDK 调用自己
  管理超时）。子代理/团队工具声明为 `self`，取消由 executor 的
  `abortController` 负责。
- 新增 `tools/abort.ts`：`ToolAbortError`、`throwIfAborted`、
  `combineAbortSignals`。声明为 `signal` 的工具在入口检查运行信号：
  `readFile`、`listFiles`、`globFiles`、`searchCode`、`codebaseSearch`、
  `astSearch`、`fetch`（请求前后）、`webSearch`、`runTerminalCommand`。
- `runTerminalCommand` 的编辑器 runner 分支改为把 `context.signal` 传给
  `TerminalRunner.run`（接口本来就接收第二个参数，旧代码没有传）；运行前
  已中止时直接返回 `[Command not started: the run reached its time limit.]`，
  不再启动进程。
- 契约测试 `src/tools/interruptibility.test.ts`：
  - 每个内建工具都有合法声明；
  - 源码中每个 `isBuiltIn: true` 都有对应 `interruptible` 声明（静态扫描）；
  - 每个声明 `signal` 的文件确实使用 `throwIfAborted` 或 `.signal`；
  - 预先中止的 `sleep 30` 在 1 秒内返回。

## 测试

- engine 全量：424 个文件、3,650 个用例通过；`tsc --noEmit` 通过。
- CLI 全量：221 个文件、1,462 个用例通过；`tsc --noEmit` 通过。
- VS Code `esbuild` 打包通过。

## 未完成

- 只做了入口/请求前后的中止检查；`searchCode`、`codebaseSearch`、
  `astSearch` 的长循环内部还未逐批检查信号，后续可以按迭代插入。
- MCP SDK 的 `callTool` 是否接受 `AbortSignal` 尚未验证，因此 MCP 仍声明
  `self`；验证后再决定是否升级为 `signal`。
- 工具在循环内抛出 `ToolAbortError` 时，执行层目前按普通失败记录；是否改成
  “cancelled”状态需要与事件契约一起调整。
