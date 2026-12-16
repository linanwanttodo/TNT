# WP1.2 SessionRuntime 替换进程单例（2026-12-16）

分支：`fix/p0-engine-reliability`

## 实现

- 新增 `packages/engine/src/engine/runtimeContext.ts`：只依赖
  `AsyncLocalStorage` 的运行时作用域，保存 `{ engine, services }`。
- 新增 `packages/engine/src/engine/runtime.ts`：
  - `createRuntime(options)` / `SessionRuntime`，实例字段包含 `sessionId`、
    `cwd`、`modelName`、`permissionMode`、`isHeadless`、`chatHistory`、
    `mcpServers`、`hookHandlers`、`telemetryTags`、`services`、`engineServices()`。
  - `run(fn)` 把实例的 engine services 与完整 services 安装为当前作用域，
    异步等待期间保持，嵌套运行时结束后自动恢复外层作用域。
  - 未传 `chatHistory` 时创建隔离的内存历史（支持 `getHistory`、
    `getHistoryForLLM` 压缩视图、消息与工具结果追加、`setHistory` 与
    generation CAS）；`permissionMode` / `model` 覆盖通过包装
    `toolPermissions` 与 `model.getState()` 生效；`serviceOverrides`、
    `engineOverrides`、`session`、`mcpServers`、`hookHandlers`、
    `telemetryTags` 供宿主注入。
  - 包根入口导出 `createRuntime`、`SessionRuntime`、`SessionRuntimeOptions`。
- 新增 `packages/engine/src/engine/serviceScope.ts`（唯一允许读取进程
  services 的桥）：`currentServices()` 优先返回作用域 services，否则回退
  `services` 单例（保持现有测试 `vi.mock("services/index.js")` 兼容）；
  `getModelState()` / `getMcpState()` 在作用域内读运行时的引擎服务，否则
  走 `serviceContainer.get` 保持懒加载；`createProcessRuntime(sessionId)`
  把当前进程服务与会话包装成运行时。
- 引擎中所有直接读取 `services` 单例的 13 个文件（`permissions/planProfile`、
  `hooks/hookRunner`、`hooks/fireHook`、`config/snapshot`、`subagent/executor`、
  `tools/team`、`tools/registry`、`tools/checkBackgroundJob`、`tools/mcp`、
  `tools/index`、`tools/subagentControls`、`tools/subagent`、`tools/todo`）
  改为通过 `engine/serviceScope.js` 读取；`tools/registry`、`team`、
  `subagent`、`subagentControls` 不再直接调用 `serviceContainer.get`。
- `session/controller.ts` 的 `startAgentTurn`：调用方未安装作用域时用
  `createProcessRuntime(sessionId)` 包装整个回合（不改变 CLI 现有行为，
  但生产路径现在总是运行在显式运行时作用域内）。
- `boundaries.test.ts` 新增守卫：除 `engine/runtime.ts`、
  `engine/serviceScope.ts` 与 `services/**` 外，引擎生产文件不得直接导入
  `services` 单例。

## 测试

- `src/engine/runtime.test.ts`：
  - 同进程两个 runtime（不同 sessionId、cwd、model、权限、headless）
    交错 `Promise.all` 执行，历史互不串、缓存键分别为
    `tnt-session-alpha` / `tnt-session-beta`、模型/权限/cwd/telemetry tags
    各自独立、MCP/hook 容器为不同实例，且作用域内 `currentServices()`
    与 `engineServices()` 指向同一历史。
  - 嵌套 `outer.run(inner.run(...))` 结束后恢复外层作用域，历史不互串。
  - generation CAS 成功/过期失效，历史替换生效。
- `src/boundaries.test.ts` 4 个用例通过。
- 全量验证：engine `npx vitest run` 420 个文件、3,622 个用例通过；
  `tsc --noEmit` 通过；CLI `npx vitest run` 221 个文件、1,462 个用例通过；
  `npm run lint` 通过；`npm run test:eval` 6 个用例通过；
  `npm run test:e2e` 39 个文件、133 个用例通过。

## 未做

- MCP、hooks、telemetry 目前作为运行时字段与覆盖入口存在，尚未把 CLI 的
  MCPService/HookService 工厂完全实例化到每个 runtime（进程运行时仍共享
  底层服务实例）。
- 本次改动尚未提交。
