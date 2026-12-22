# 验证回合接线：编辑后的检查关口（2026-12-22）

纯状态模块 `loop/verification.ts` 与 `verification_failed` 终止原因此前已经存在，但没有接入流式回合循环；这一轮补齐工具结果观察、提示注入和失败退出路径。

## 实现

- `extensions/cli/src/loop/verification.ts`：
  - `VerificationState.noteEdit()` 在记录新编辑时清空已有检查结果，避免一次通过结果继续代表编辑后的工作树。
  - `matchProjectChecks()` 识别 `npm run <script>`、`npm test`、`pnpm`/`yarn`/`bun` 常见写法、`&&`/`;`/管道/换行连接的多段命令；只匹配项目声明的顶层脚本（`npm run test:unit` 不会冒充 `test`）。
  - `bashOutputFailed()` 识别持久 shell 的 `Exit code N` 非零前缀；`checkOutputExcerpt()` 保留失败输出尾部并限制长度。
- 新增 `extensions/cli/src/loop/projectChecks.ts`：`loadProjectChecks(root)` 从项目根 `package.json` 读取脚本；缺失或损坏的 manifest 视为没有检查项。
- 新增 `extensions/cli/src/stream/verificationPhase.ts`：每个非压缩回合一个 `VerificationPhase`。
  - 观察成功的编辑工具调用（`Edit`、`MultiEdit`、`Write`、`ApplyPatch`、`NotebookEdit`、`Delete`），懒加载项目检查并记录编辑。
  - 观察 `Bash` 结果，把命中的项目检查记为通过或失败；与编辑处于同一工具批次的检查结果直接忽略，因为该命令可能在编辑落盘前已启动。
  - `decide()` 在模型停止调用工具时返回 `done`、`prompt` 或 `failed`；`MAX_VERIFICATION_ROUNDS = 2`，耗尽后结束为 `verification_failed`。
- 工具结果通道增加 `ToolOutcomeDetails`（`arguments` 与原始 `output`）：
  - `stream/toolDispatch.ts` 在成功与失败路径都带上参数和原始结果/错误文本；
  - `stream/toolExecution.ts`、`stream/handleToolCalls.ts`、`stream/streamChatResponse.types.ts` 逐层传递新的回调类型。
- `extensions/cli/src/stream/streamChatResponse.ts` 接入：
  - 非压缩回合创建 `VerificationPhase`，在 `onToolOutcome` 中先观察工具结果，再记录连续失败提示；
  - 每轮工具批次带递增批次号；
  - 当 `!shouldContinue && !shouldAutoContinue` 时询问验证阶段：需要重试则以 `<system-reminder>` 包裹的隐藏 user 项注入检查提示并 `continue`，并保留 `onRoundBoundary`；重试耗尽则 `finish("verification_failed")`。
- `extensions/cli/src/tools/runTerminalCommand.ts`：一次性 shell 路径在非零退出且无 stderr（此前会正常 resolve 且丢失退出码）时，也在截断后加上 `Exit code N` 前缀，与持久 shell 路径一致，并保证长输出的退出状态不被截掉。
- 文档与基准：`extensions/cli/eval/agent/EVAL.md` 新增两条验证契约说明与任务行；`tasks.ts` 新增 `verify-after-edit` 和 `verify-failure-exits-nonzero`。

## 测试与验证

- 纯逻辑与控制器测试：
  - `src/loop/verification.test.ts`（10 例）：脚本识别、编辑工具判定、待检查/失败提示、无编辑不验证、后续编辑令旧结果失效、命令匹配、非零前缀、输出截断。
  - `src/loop/projectChecks.test.ts`（2 例）：读取脚本、缺失/损坏 manifest。
  - `src/loop/termination.test.ts`：补上 `verification_failed` 的退出码 1 契约。
  - `src/stream/verificationPhase.test.ts`（4 例）：同批次检查忽略、持久 shell 非零退出计为失败、无关命令不计、重试预算耗尽。
- 流式与分发测试：
  - `src/stream/streamChatResponse.verification.test.ts`（5 例）：未验证编辑触发提示并接受通过检查；失败输出回灌并重跑；预算耗尽以 `verification_failed` 结束；无检查项目不干扰；通过后再次编辑重新要求检查。
  - `src/stream/toolDispatch.outcome.test.ts`（2 例）：成功与失败路径向观察者传参和原始输出。
  - `src/tools/runTerminalCommand.test.ts` 19 例通过。
- `npx tsc --noEmit`、改动文件 ESLint 与 Prettier 检查均通过。
- CLI 全量测试（`TNT_DISABLE_RTK=1 npx vitest run`）：707 个文件通过、3 个跳过；5604 个用例通过、5 个跳过。
- 最终改动后 `npm run build` 并运行 `TNT_DISABLE_RTK=1 npx vitest run eval/agent`：7 个脚本任务 / 9 个用例全部通过；`verify-after-edit` 走通 8 轮、5 次工具调用的“编辑 → 未验证被拒 → 失败检查 → 修复重跑 → 通过”，`verify-failure-exits-nonzero` 走通重试耗尽后退出码 1 与 stderr 未验证提示。
- VS Code 扩展测试：21 个文件、258 个用例通过；本地把 `node_modules` 的工作区链接指向当前 worktree 后 `npm run tsc:check` 通过。

## 边界

- 检查来源仍然只有项目根 `package.json` 的 `typecheck`/`lint`/`test`/`build` 脚本；Makefile、justfile、Cargo、Gradle 等尚无检查来源。
- 同一批命令中若多个项目检查由 `&&` 串联且其中一个失败，该批命中的检查都会记为失败，下一轮会要求重跑整组；同一编辑批次内的检查结果一律忽略，宁可多跑一轮也不把并行启动的旧结果当作验证通过。
- 项目检查在每个回合首次编辑时读取一次；回合中途新建或改写 `package.json` 不会重新规划本回合的检查列表。
