# WP1.1 抽出 @tnt/engine（2026-12-16）

分支：`fix/p0-engine-reliability`

## 包结构

- 新建 `packages/engine`（`@tnt/engine`），把引擎实现整体迁入：
  `agent/`、`cache/`、`compaction/`、`config/`、`engine/`、`hooks/`、`i18n/`、
  `loop/`、`lsp/`、`permissions/`、`platform/`、`plugins/`、`protocol/`、
  `realm/`、`retrieval/`、`services/`、`session/`、`stream/`、`subagent/`、
  `team/`、`telemetry/`、`tools/`、`utils/`，以及 `startup/version.ts`
  （移到 `utils/version.ts`）、`startup/trustPrompt.ts`
  （移到 `services/trustPrompt.ts`）、`commands/BaseCommandOptions.ts`
  （移到 `services/BaseCommandOptions.ts`）。
- 三个依赖 UI/React 的宿主适配留在 CLI：拆出 `ui/hooks/usePromptSuggestion.ts`，
  `session/promptSuggestion.ts` 变为无框架 store（导出 `subscribePromptSuggestion`），
  `ServiceContainerContext.tsx` 与 `tools/ToolCallTitle.tsx` 移回 CLI。
- 控制台安全输出抽到 `packages/engine/src/utils/safeOutput.ts`；
  CLI `startup/init.ts` 只调用 `installHeadlessConsoleOverrides()` 并 re-export。
- 包入口：`@tnt/engine` 导出 `engineServices`、`runWithEngineServices`、
  `EngineServices` 与 `protocol/events.js`；其余模块按
  `@tnt/engine/<relative>.js` 子路径导入；`README.md` 列出公开 API 与边界。
- 构建：`tsconfig.build.json` 输出 `dist/`，`tsconfig.json` 包含测试做类型检查；
  外部依赖、本地 `core`/`@tnt/*`/`@tnt/sdk` 以 `file:` 依赖安装，
  `package-lock.json` 入库。

## 兼容层与宿主

- `extensions/cli/src` 在原路径保留 348 个 re-export shim
  （`export * from "@tnt/engine/<path>.js"`），旧相对导入与 `vi.mock`
  仍指向同一模块实例；`__mocks__` 同步复制到 CLI 供主机测试使用。
- CLI `package.json` 增加 `@tnt/engine: file:../../packages/engine`；
  `build.mjs` 增加别名指向 `packages/engine/dist`；
  `build:local-deps` 在 SDK 之后安装并构建 engine。
- VS Code 把 `extensions/cli/src/...` 导入全部改为 `@tnt/engine/...`，
  增加同版本依赖与 tsconfig paths；esbuild 打包通过。
- CI：`cli-pr-checks` 三个 job 在安装 CLI 前构建 engine；
  `engine-checks` 的 engine 矩阵项先构建 core；`vscode-release` 增加 engine 构建；
  Dependabot 与审计白名单加入 `packages/engine`。

## 测试调整

- 迁入测试保留原断言；跨包契约测试（i18n 扫描、未翻译文案、指纹文档、
  spec 文档、命名账本）改为同时扫描 CLI 与 engine 源码，并在读源文件时
  跟随 shim；命名账本冻结数从 `extensions/cli: 57` 拆为
  `extensions/cli: 18` + `packages/engine: 39`。
- 两份 `ttyLessDoc`/`shellModeDoc`/`onboardingDoc` 等读源码守卫使用 CLI 的
  `test-utils/readSource.ts` 解析 shim 到真实文件。
- 主机测试中 mock 被引擎内部直接导入的模块时，mock 路径改为 `@tnt/engine/...`
  （`serve.helpers.test.ts`、`useChat.stream.maxSteps.test.ts`、
  `onboarding.test.ts`、`brief.test.ts`）。
- `cacheGuard.e2e.test.ts` 依赖 CLI 的 e2e 测试工具，移回 CLI 的 e2e 套件。
- 新增双向边界守卫：engine `src/boundaries.test.ts` 禁止相对导入逃出 engine 或
  引用 CLI；CLI `src/engineImportBoundary.test.ts` 禁止 CLI/VS Code 相对导入
  engine 源码，并要求 package 依赖是 `file:../../packages/engine`。
- React 依赖去重：engine 生产代码不再 import React/Ink，CLI 测试不再出现
  两份 React 实例导致的 `useSyncExternalStore` 崩溃。

## 验证

- `packages/engine`：`npx tsc --noEmit -p tsconfig.json` 通过；
  `npx vitest run` 418 个文件、3,615 个用例通过（1 个跳过）；
  `boundaries.test.ts` 3 个用例通过。
- `extensions/cli`：`npm run lint`（tsc + eslint）通过；
  `npx vitest run` 220 个文件、1,459 个用例通过（3 个跳过）；
  `npm run build` 通过；`npm run test:eval` 6 个用例通过；
  `npm run test:e2e` 39 个文件、133 个用例通过。
- `extensions/vscode`：`npx tsc -p ./ --noEmit` 除既有 core `import.meta`
  配置告警外无新增错误；`npm run esbuild` 通过。
- `npm pack` 生成 `tnt-engine-0.0.5.tgz`，解包到临时宿主
  `node_modules/@tnt/engine` 后可通过 `@tnt/engine` 与子路径导入
  `describeTermination` 并调用成功（宿主需能解析 core 的 TypeScript 源码，
  例如 tsx 或 esbuild，与 CLI/VS Code 的打包方式一致）。

## 未做

- `SessionRuntime` 实例化（WP1.2）尚未开始；当前仍为进程级单例服务。
- 本次改动尚未提交。
