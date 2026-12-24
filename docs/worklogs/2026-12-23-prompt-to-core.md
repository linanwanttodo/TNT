# 共享提示词组装迁入 core（2026-12-23）

## 问题

CLI 与 VS Code 扩展共用提示词组装，但 `buildSystemMessageSections`、`RULES_PREAMBLE`、段落注册表及纯规则加载器都住在 `extensions/cli/src/agent/`。VS Code 宿主通过三条跨边界 import 读取 CLI 内部模块（`hostBoundary.test.ts` 的棘轮台账中登记为 `agent/systemMessage`、`agent/systemMessageSections`），VS Code 路径上的规则加载与 CLI 也不完全一致（缺少记忆层等 CLI 输入，属于平台端口）。

## 根因

这些模块中大部分是无平台依赖的纯函数，却因为历史原因留在 CLI 包内；平台输入（记忆、服务容器规则、插件输出风格、RTK）与纯组装混在同一个文件里。

## 实现

- 新增 `core/prompt/` 共享层：
  - `systemMessage.ts`：纯组装器（段落注册表、`RULES_PREAMBLE`、`basePromptText`、`buildEnvironmentSection`、`defaultEnvironmentSection`、`buildOutputStyleSection`、`buildSystemMessageSections`、`constructSystemMessage`）。
  - `ruleSources.ts`：`collectSharedRuleSources`，按 `RULES_PREAMBLE` 声明的顺序收集规则；记忆层、服务容器规则、插件输出风格、RTK 通过端口传入。
  - 从 CLI 迁入 `promptProfiles.ts`、`instructionIncludes.ts`、`externalRules.ts`、`projectDocs.ts`、`systemMessageSections.ts`；去掉对 CLI `workspaceScope` 的依赖，改为显式 `cwd` 参数。
- `extensions/cli/src/agent/systemMessage.ts` 改为薄适配层：保留 CLI 的 git 状态快照、记忆层、插件输出风格、RTK 端口与全部既有导出，调用 core 组装器。
- `extensions/vscode/src/engine/VsCodeEngineHost.ts` 直接调用 `core/prompt` 以 `workspaceRoot` 组装，不再跨边界导入 CLI 的 `agent/systemMessage*`；`hostBoundary.test.ts` 台账删掉这两条。
- 测试迁移：`core/prompt/*.vitest.ts` 保留纯函数测试，CLI 侧保留 `promptProfiles.test.ts` 的 i18n 键覆盖；`unusedKeys.test.ts` 的扫描目录加入 `core/prompt`，`docsAccuracy` 的架构文档路径同步。

## 测试与验证

- core：`npm run tsc:check` 通过；`npm run build` 通过；全量 vitest 240 文件 3672 例通过。
- CLI：`npx vitest run` 全量运行，除 `eval/agent/agentEval.test.ts`（需要先构建 CLI 产物，环境性失败）外全部通过；`src/agent/` 22 文件 179 例通过。
- VS Code：`tsc:check` 通过（仅剩主仓库已有的 `MCPService.ts` 隐式 any 报错）；全量 vitest 21 文件 265 例通过，`hostBoundary.test.ts` 通过且台账少了 2 条跨边界边。
- Prettier 检查通过。

## 边界

- `defaultEnvironmentSection` 在 core 中按 `cwd` 缓存 git 状态快照，日期在进程内冻结；CLI 与 VS Code 共享同一实现。
- 宿主边界台账从 80+ 条边缩减 2 条（`agent/systemMessage`、`agent/systemMessageSections`）；其余 CLI 内部依赖仍由后续 A1 分层继续迁移。
