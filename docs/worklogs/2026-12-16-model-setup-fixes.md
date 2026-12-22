# 模型配置流程修复（2026-12-16，2026-12-22 移植）

来源分支：`fix/p0-engine-reliability`（`82bc1def2`）
移植分支：`lotus/model-setup`（2026-12-22，基于 main；保留原始分析与修复说明）
触发：更新 CLI 后，`/model` 里添加模型不保存、界面无反馈、无法搜索模型；无模型时底部空白且更新后不再出现引导。

## 症状与根因

| 症状                               | 根因                                                                                                                                                                                                                                                                                                                      |
| ---------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 向导走完"啥也没有保存，啥也看不到" | 默认启动时 `ConfigService.currentState.configPath` 为 `undefined`（loader 明明读了 `~/.tnt/config.yaml`）。`reloadConfiguredModels()` 调用 `config.reload()` 直接抛 `noConfigPathForReload`，被吞成一条 warn，MODEL 服务从未重载。模型其实写进了文件，当前进程的列表仍是旧的，`applyProviderSetup` 找不到它也就没有切换。 |
| 添加已存在的模型直接失败           | `addDeclaredModel` 对重名抛错；`/model` 的 `addModel` 屏幕把错误 log 后关闭，用户只看到界面闪一下。                                                                                                                                                                                                                       |
| 保存失败没有任何提示               | `registry.tsx` 的 `onComplete` 不返回 Promise，`ProviderSetupScreen` 调完立即卸载并关闭，错误只进日志。                                                                                                                                                                                                                   |
| 更新后没有引导，底部空白           | `initializeWithOnboarding` 只看 `.onboarding_complete` 标志，不看配置里是否还有可用模型。聊天页脚在无模型时直接不渲染模型区。                                                                                                                                                                                             |
| 不能搜索模型                       | `Selector` 只有上下键，没有输入筛选。                                                                                                                                                                                                                                                                                     |
| Base URL 末尾的 `/` 是否必须       | 不必须。列表请求已去掉尾部斜杠，但界面没有说明，也没有测试锁定。                                                                                                                                                                                                                                                          |

## 修复

### 1. 配置服务记住实际加载的文件（`ConfigService.ts`）

`loadConfig` 在 `source.type === "local-config-yaml"` 时把 `configPath` 记为 `defaultConfigPath()`。这样启动时无 `--config` 的进程也能在后续 `reload` 中重新读取同一个文件。

`reload` 另外加了兜底：启动时文件还不存在、之后由向导写出的场景，只要默认文件此刻存在就用它。

### 2. 重载失败不再静默关闭（`modelCatalog.ts`、`registry.tsx`）

- `applyProviderSetup` 重名时改为更新已有条目（修正 provider、URL、key、API 类型），不再抛 `nameExists`；模型 ID 去重。更新时保留原有其他角色并补上 `chat`，也不覆盖用户手写的 `contextLength`。
- 写入并重载后仍找不到新模型时，抛出 `models.reloadFailed`，明确告知"已写入但当前进程未载入，请重启"。
- `registry.tsx` 的 `onComplete` 返回 Promise：成功后关闭屏幕并在 transcript 写"已添加并切换到模型：x"；失败时把错误抛回向导。
- `ScreenContentProps`、`ComposerProps` 新增 `showSystemMessage`，由 `TUIChat` 接到 `setChatHistory`。

### 3. 向导保存有状态、有错误（`ProviderSetupScreen.tsx`）

- `onComplete` 可以是 `Promise`；保存期间显示"正在保存..."并屏蔽按键。
- 失败时向导保持打开，显示"保存模型失败：原因"，不再闪退。
- 模型步骤支持输入筛选：列表跟随输入缩小，方向键在匹配项中移动；输入非精确 ID 且有匹配项时，回车选中高亮项；无匹配时提示"按回车使用输入的名称"。
- 模型列表的"正在获取模型…/其余模型..."等中文硬编码换成 i18n 键，英文界面不再出现中文。

### 4. 无模型时重新引导并给出可见入口

- `initializeWithOnboarding`：非首次安装也会检查配置文件是否声明了可用模型（`checkHasAcceptableModel` 改为解析 YAML，注释里的示例不算），没有就重新走配置向导。
- `checkHasAcceptableModel` 只认带非空 `provider` 的 `models` 条目。
- 聊天页脚（`UserInput.tsx` 的 `ComposerFooter`）在无模型时显示"无模型 · /model"；`BottomStatusBar`（非聊天屏）同样显示。
- `IntroMessage` 在 MODEL 服务报错或无模型时显示"尚未配置对话模型。输入 /model 添加模型后再发送消息。"

### 5. 模型选择可搜索（`Selector.tsx`、`ModelSelector.tsx`）

- `Selector` 新增可选 `searchable`：输入即筛选（名称、ID、provider 后缀），Backspace 删除查询，Ctrl+U 清空，↑/↓ 在匹配项中移动，回车选中高亮项，无匹配给出提示。
- `ModelSelector` 启用搜索，并在模型名后显示 provider。
- 提示文案全部走 i18n（中英各一份）。
- `useModelSelector` 的"Switched to model / Failed to switch model"改为中文键。

### 6. Base URL 末尾斜杠

`setup.baseUrlPrompt` 明确"末尾斜杠可有可无"；`fetchModelIds` 新增带尾部斜杠的回归断言，确保请求仍是 `/v1/models` 而不是 `/v1//models`。

## 验证

单元与组件测试：

- 新增 `modelCatalog.applySetup.test.ts`：新建/更新/去重/未载入四种路径。
- `ConfigService.test.ts`：记录默认路径、启动后才出现默认文件时的 reload。
- `ProviderSetupScreen.test.tsx`：保存失败时向导不关闭并显示原因。
- `Selector.test.tsx`：筛选、匹配项选择、无匹配、退格恢复、Esc。
- `onboarding.test.ts`：已有 `onboarding_complete` 但配置无模型时重新引导；有模型时不动。
- `providerSetup.test.ts`：`checkHasAcceptableModel` 的注释/缺 provider/正常四例，以及尾部斜杠列表请求。

本轮在 main 上复验（2026-12-22）：

- 针对性测试：`providerSetup`、`ConfigService`、`modelCatalog.applySetup`、`modelConfigStore`、`ProviderSetupScreen`、`onboarding`、`Selector`、`ModelSelector` 共 8 个文件、85 例通过；`ProviderSetupScreen` 的按键处理抽成 `handleProtocolKey` 后通过 ESLint 复杂度上限。
- 全量 CLI：`TNT_DISABLE_RTK=1 npx vitest run`，先 `npm run build:bundle` 生成 `dist/tnt.js` 后，705 个文件通过、3 个跳过；5602 个用例通过、5 个跳过。`npx tsc --noEmit`、改动文件 ESLint 与 Prettier 全部通过。
- 真实 TUI（`dist/tnt.js`，pexpect 驱动，中文 locale）：
  1. 全新目录启动出现模型配置向导；依次选择 `1`（OpenAI Chat Completions）、回车接受默认 Base URL、输入 `sk-local`、输入 `gpt-4o` 后，`~/.tnt/config.yaml` 写入该模型，进入聊天界面且页脚显示 `gpt-4o`，不再显示"无模型"。
  2. 全新目录在向导按 Esc 跳过，聊天页脚显示"无模型 · /model"。

## 未做

- `build-meta.json` 仍被跟踪（架构报告 Q7）；构建会改写它，本次已还原，未纳入改动。
- `/model` 内二次添加模型和搜索的路径由组件/服务测试覆盖，未在 pexpect 中重复走一遍。
