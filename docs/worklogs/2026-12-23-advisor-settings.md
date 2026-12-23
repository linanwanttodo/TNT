# 顾问（Advisor）审阅模型的设置化选择（2026-12-23）

## 问题

顾问的审阅模型此前只有一条隐式规则：配置里谁声明了 `roles: [advisor]` 就用谁，否则跟随会话模型。用户在设置界面无法选择审阅方式，也无法“指定某个已配置模型作为审阅者”或“让主代理在调用时自己挑模型”。

## 根因

- 选择逻辑写死在 `extensions/cli/src/tools/advisor.ts` 的 `resolveAdvisorReviewer` 中，只看 `findAdvisorModel` 与会话模型，没有任何设置输入。
- 统一设置的 schema、写策略、合并层里都没有 `advisor` 字段，CLI 与 VS Code 无从读取同一份配置。
- `Advisor` 工具的参数只有 `focus`，主代理无法在调用时给出模型。

## 实现

- `core/advisor/advisorSelection.ts`（新增）：纯函数 `selectAdvisorModel`，输入会话模型、已配置模型表（含角色）、`advisor` 设置与主代理传入的模型名，输出 `{ model, source, separate, fallback?, requested? }`，`source` 为 `session` / `configured-role` / `explicit` / `agent-picked`。规则：未设置 mode 时保持旧行为（角色模型优先，否则会话模型）；`session` 恒用会话模型；`model` 按名（先 name 后 model id）在已配置模型表中查找，找不到回退会话模型并标 `fallback: "model-missing"`；`agent` 用工具参数，参数无效回退并标 `agent-model-missing`，未传时走默认规则。`findConfiguredModel`、`isAdvisorMode` 同文件导出。
- `core/settings/schema.ts`：`TntSettings` 新增 `advisor?: { mode?: "session"|"model"|"agent"; model?: string }`；`validateSettingsLayer` 按字段校验，非法 mode / 非字符串 model 逐项丢弃并报错，未知字段透传。
- `core/settings/writePolicy.ts`：GUI 可写 leaf 加入 `advisor.mode` 与 `advisor.model`（整对象 `advisor` 仍不可写，避免夹带其他字段）；`advisor.mode` 在 GUI 通道校验枚举值。
- `core/settings/merge.ts`：`advisor` 加入 `KEY_MERGE_FIELDS`，跨层按字段覆盖。
- `extensions/cli/src/engine/context.ts`：`EngineServices` 新增可选端口 `advisorSettings?: () => AdvisorSettings | undefined`；CLI 的 `services` 对象补 `advisorSettings: () => loadSettings().advisor`。
- `extensions/cli/src/tools/advisor.ts`：`resolveAdvisorReviewer(state, { settings, agentModel })` 改用 `selectAdvisorModel`；`AdvisorReviewer` 增加 `source` / `fallback` / `requested` / `mode`；`Advisor` 参数增加可选 `model`；结果文案按来源分支：未设置 mode 时保留原有措辞（角色指向会话模型、未配置顾问模型），新模式下说明“跟随会话模型 / 指定模型未配置已回退”等。指定模型缺失与 agent 传入无效模型均为 fail-open 回退并在结果里明确说明。
- `extensions/vscode/src/engine/VsCodeEngineHost.ts`：`VsCodeEngineHostOptions` 新增 `advisorSettings` 选项（缺省时按工作区用 core `SettingsService` 读取），在 `services.advisorSettings` 注入；会议 `nativeRunner` 与 `VsCodeMessenger` 的原生回合都传入该设置。
- `extensions/vscode/src/extension/VsCodeMessenger.ts`：新增 `loadAdvisorSettings()`，在原生子回合与会议 `createNativeMeetingRunner` 中传入。
- `extensions/vscode/gui/src/pages/config/components/AdvisorSettingsBlock.tsx`（新增）：审阅模式选择（默认 / 跟随主模型 / 指定模型 / 由主代理选择），`model` 模式下显示全部已配置模型的下拉（空列表给出提示），经 `settings/update` 写用户层并回写 settingsMirror；`ModelsSection` 挂载该区块，`handleDeleteModel`、`AddModelInlineForm`、`preview.tsx` 的角色清单补上 `advisor`；`i18n/index.ts` 中英同步新增 `models.advisor.*`。
- 守卫：`toolPrefixFingerprint.test.ts` 的指纹从 `f11357b18fde9016`/51111 更新为 `ced27ea3d85df86b`/51376（ Advisor schema 由 197 字符增至 462，描述未变），`ARCHITECTURE-tnt.md` 同步记录。
- 文档：`docs/cli/advisor.mdx`、`docs/zh/cli/advisor.mdx` 补充四种模式表、默认规则、回退说明与 `model` 参数。

## 测试与验证

- `core/advisor/advisorSelection.vitest.ts`（17 例）：三种模式、未设置模式兼容、指定模型缺失回退、同名/按 id 匹配、role 与设置冲突、agent 传参合法/非法/缺省、无会话模型等。`core/settings/settings.vitest.ts` 新增 3 例（字段校验、跨层合并、GUI 写策略）。两处均先验证失败后通过（实现前相关用例不存在，新增后一次通过；反向断言依赖实现行为）。
- `extensions/cli/src/tools/advisor.test.ts` 新增 12 例（「session 模式忽略角色」「model 模式指定模型」「指定缺失回退并说明」「agent 模式传参」「非 agent 模式忽略参数」「agent 无效参数回退」「agent 无参数走默认」等），共 27 例全部通过；`src/config/settings.test.ts` 新增读取 advisor 的用例（19 例通过）。
- `extensions/vscode/src/engine/VsCodeEngineHost.test.ts` 新增 3 例设置驱动（指定模型、session 模式自审、agent 模式选模型），39 例通过；`src/hostBoundary.test.ts`（5 例）与 `VsCodeMessenger.acpTurn.test.ts`（2 例）通过。
- GUI：`AdvisorSettingsBlock.test.tsx`（4 例）通过；`toolPrefixFingerprint.test.ts`（7 例）、`toolRegistry` / `builtInToolNames` / `documentedSurface` / `toolPolicyCoverage` 等守卫测试通过。

## 边界

- 设置里 `mode: "model"` 但 `model` 为空、或指定模型未配置时一律回退会话模型并在结果里说明，不让本轮失败。
- `agent` 模式中主代理传入的模型名先按已配置模型名匹配，再按模型 id 匹配；非 `agent` 模式忽略该参数。
- VS Code 宿主未显式传入 `advisorSettings` 时，按工作区 cwd 读取 `~/.tnt/settings.json` 与项目层设置（与 CLI 同一 `SettingsService`）。
