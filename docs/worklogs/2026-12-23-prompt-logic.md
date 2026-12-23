# 提示词冲突优先级与记忆条款逻辑修复（2026-12-23）

## 问题

对比 `core/llm/defaultSystemMessages.ts`、`extensions/cli/src/agent/systemMessage.ts` 与参考实现后，发现三处提示词逻辑与代码实际行为不一致：

1. `RULES_PREAMBLE` 声称规则“按项目根到工作目录排列，越靠近项目/文件越优先”，但 `collectRuleMaterial` 实际把 `.tntrules`、`AGENTS.local.md`、`--rule` 参数、`config.yaml` 规则和 `.tnt/rules/` 排在最后，声明与加载顺序冲突。
2. `# When rules conflict` 的优先级链缺少系统提示词/宿主规则与用户规则文件层级，且把“用户最新指令”放在“请求范围”之前却没有说明与规则文件的相对关系。
3. `# Memory` 条款只指示写入项目记忆 `.tnt/TNT.md`，但启动时会同时加载全局 `~/.tnt/TNT.md`；跨项目偏好没有写入目标，且未要求去重，与 `# Escalation` 中“工作区外持久化写入需审批”的规定相抵触。

## 根因

提示词文本在多次拼接演化后与 `collectRuleMaterial` 的实际加载顺序、`memoryLayers` 的双层读取脱节；原有测试只冻结了字节，没有验证声明与实现的一致性。

## 实现

- `extensions/cli/src/agent/systemMessage.ts`：`RULES_PREAMBLE` 改为如实描述加载顺序（记忆文件 → 全局规则 → 根到工作目录的项目规则 → `.tntrules` / `AGENTS.local.md` / `--rule` / `config.yaml` / `.tnt/rules/`），后者优先。
- `core/llm/defaultSystemMessages.ts`：`# When rules conflict` 明确系统提示词与宿主规则高于用户规则文件、用户最新指令高于规则文件；`# Memory` 补充去重检查、跨项目偏好写入全局记忆、以及项目记忆启用期间写这两个文件不需额外审批。
- `extensions/cli/src/agent/promptLogic.test.ts`：新增三条不变量测试，用真实临时规则文件验证声明顺序与 `buildSystemMessageSections` 的实际输出顺序一致，并验证冲突优先级与记忆条款。
- 更新 `systemMessage.characterization.test.ts`、`systemMessage.behaviourClauses.test.ts` 的冻结文案；`systemPrefixFingerprint.test.ts` 与 `extensions/cli/ARCHITECTURE-tnt.md` 同步新前缀指纹 `e4d621069b73705d`/15826（TUI）等四个形态（共 +487 字符，每会话一次冷启动）。

## 测试与验证

- `promptLogic.test.ts` 3 例先红后绿；`src/agent/` 全部 22 个文件 179 例通过。
- `extensions/vscode/src/engine/VsCodeEngineHost.test.ts` 39 例通过（共享提示词由 VS Code 宿主复用）。
- core `tsc --noEmit` 通过；Prettier 检查通过。

## 边界

- 本次只修提示词逻辑与顺序声明；共享提示词组装仍位于 `extensions/cli/src/agent/systemMessage.ts` 并由 VS Code 宿主跨边界导入，后续按 A1 分层迁往 `core/`。
