# TNT 架构与能力评估报告

日期：2026-12-16
范围：`extensions/cli`、`core`、`packages/*`、`extensions/vscode`
方法：静态走查 + 四个并行子审计（引擎循环、工具与权限、宿主与操作逻辑、质量门禁）+ 实测（测试、类型检查、启动、bundle）

## 一、结论先行

1. 这不是"只有骨架"的项目。非测试源码 275,442 行，测试 183,076 行；CLI 有 629 个测试文件、4,876 个用例，core 有 188 个测试文件、2,191 个用例。实测 `src/stream` 的 60 个文件、318 个用例 13.28 秒全绿；`npx tsc --noEmit` 零错误；内置 `--version` 启动 0.12 秒。
2. 用户所说的"真正实现功能的约 30 万行"基本准确，但构成与直觉不同：`extensions/cli/src` 113k 行（其中 agent 引擎约 55k、终端 UI 约 39k）、`core` 84k 行（CLI 运行时只用到约 5k 行工具函数和类型，其余主要服务 VS Code 与旧能力）、`packages` 41k 行、VS Code 宿主 59k 行。
3. 与 Claude Code 的差距不是行数，而是六个结构性能力：引擎包化、会话级运行时、执行沙箱、agent 质量评估、宿主一致性、可运维性。把这些补齐，代码会自然增长 4 至 6 万行；只堆功能行数不会提升能力。
4. 本次审计发现 12 个可由代码走查定位的引擎缺陷，其中 4 个会直接损害长会话可靠性：压缩摘要污染实时历史、超限剪枝删掉最新消息、工具批次无法被中断、重试预算叠乘到约 33 次。建议先修这些，再做架构迁移。
5. 建议路线：9 个月、5 个阶段。第一阶段只做度量与门禁，不改架构；第二阶段抽出 `packages/engine` 并引入 `SessionRuntime`；第三阶段做工具运行时与沙箱；第四阶段做循环深度与评估驱动优化；第五阶段做操作逻辑与宿主一致性。每个阶段都有可执行的验收命令。

## 二、实测基线

| 指标                | 数值                                             | 来源                                      |
| ------------------- | ------------------------------------------------ | ----------------------------------------- |
| 非测试源码          | 275,442 行                                       | `find` + `wc`，排除 node_modules/dist/out |
| 测试代码            | 183,076 行                                       | 同上                                      |
| CLI 源码 / 测试     | 113,365 / 103,184 行                             | `extensions/cli/src`                      |
| CLI 测试文件 / 用例 | 629 / 4,876                                      | vitest 统计                               |
| core 源码 / 测试    | 84,315 / 42,089 行                               | `core`                                    |
| packages 源码       | 40,591 行                                        | `packages/*`                              |
| VS Code 宿主        | 59,141 行                                        | 18.6k 扩展 + 40.5k GUI                    |
| `src/stream` 测试   | 60 文件 / 318 用例 / 13.28 秒                    | 本次实测，退出码 0                        |
| 检索 eval           | 2 文件 / 12 用例 / 6.62 秒                       | 本次实测，退出码 0                        |
| 类型检查            | `tsc --noEmit` 退出码 0                          | 本次实测                                  |
| CLI 冷启动          | 0.12 秒，RSS 约 69 MB                            | `node dist/tnt.js --version`，三次        |
| 构建产物            | `dist` 141 MB，JS bundle 约 30 MB                | 实测目录                                  |
| 覆盖率门禁          | 语句/行 70，分支/函数 80；基线 72.9/83.0/82.6    | `extensions/cli/vitest.config.ts`         |
| 非测试 `any`        | 约 1,919 处（CLI 480、core 1,135、packages 304） | 子审计 grep                               |
| TODO/FIXME/HACK     | 148 处（CLI + core）                             | 本次实测                                  |

这些数字说明：工程纪律和测试密度已经超过多数开源 agent 项目，问题集中在少数结构点，而不是全面欠账。

## 三、架构现状

### 3.1 已经成立的部分

- 一个回合循环：`session/controller.ts` 是唯一生产入口，`stream/streamChatResponse.ts` 负责 provider 请求、工具轮次与压缩。TUI、headless、serve、ACP 四个 surface 都经 controller 进入。
- 类型化事件契约：`core/protocol/agentEvents.ts` 定义 turn、content、reasoning、tool、permission、question、compaction、subagent、team、model 事件；`eventAdapter.ts` 把回调映射为事件。
- 回合状态集中：`stream/turnState.ts` 把预算、工具失败、终止、todo 提醒、上下文预算、重复调用守卫收进一个对象。
- 前缀稳定性：系统提示分节、更新锚点、缓存断点数量、git 状态快照都有实现和测试守卫。
- 会话存储：`session/store.ts` 使用 append-only transcript + `meta.json` 派生缓存 + 写入租约；删除进回收站，保留 50 个。
- 质量守卫：`architecture.test.ts`、`unreadDeclarations.vitest.ts`、`docsAccuracy.test.ts`、`staticImportBoundary.vitest.ts` 等把架构约束变成了测试。
- VS Code 已接入共享循环：`extensions/vscode/src/engine/VsCodeEngineHost.ts` 通过 `runWithEngineServices` 驱动同一回合，webview 侧旧的 LLM 循环已被架构测试禁止回归。

### 3.2 结构性问题

1. 引擎住在宿主包里。真正的 agent 引擎位于 `extensions/cli/src`，VS Code 宿主用相对路径 `../../../cli/src/engine/context` 跨包导入（`extensions/vscode/src/engine/VsCodeEngineHost.ts:18`）。这直接违反 `docs/CLIENTS.md:165` 的"两个扩展不得互相导入"规则。结果是引擎无法独立版本化、独立发布，也无法成为第三方可嵌入的 SDK。
2. 进程级单例仍是运行时底座。`engineServices()` 在没有宿主注入时回落到进程级 `services` 单例（`extensions/cli/src/engine/context.ts:66`）；生产路径没有任何宿主注入 `session`。因此单进程多会话不可行，ACP 只能用"每会话一个 worker 进程"绕过（`docs/cli/architecture.mdx:62-78`）。引擎内还有 `lastRequestAt`、`evictionShapes`、`seriesStates`、`byPrefix`、`prefixMemory`、`executionGate` 等模块级可变状态，并发的两个回合会互相污染。
3. core 有两副面孔。CLI 对 `core/index.js` 的 126 处导入里 119 处是 `import type`；运行时只用到约 5k 行工具函数。`core/context` 5,390 行没有任何外部引用；`core/llm` 14,139 行与 `packages/openai-adapters` 19,769 行是两套 provider 栈；`core/config` 9,381 行与 `packages/config-yaml` 9,814 行是两套配置栈；`readFile`、`runTerminalCommand`、`viewDiff` 在 core 与 CLI 各有一份实现。
4. 四个 surface 的启动逻辑各写一遍。系统消息与会话初始化（`serve.ts:162-182`、`session/index.ts:154-175`、`acp/worker.ts:319-375`）、提示词组装（`chat.ts:790-806`、`serve.helpers.ts:102-127`）、标题生成、生命周期 hook 各自实现。ACP 不触发 hooks，也没有斜杠命令分发（`acp/worker.ts:628-648`）。
5. 持久化的失败是静默的。`saveSession()` 捕获所有异常只写日志（`session/index.ts:559-561`）；磁盘满、租约冲突、写盘失败在界面上都表现为"保存成功"。transcript 对非前缀修改追加全量历史快照（`store.ts:558-594`），`sizeBytes` 只记录不限制。
6. 上帝文件。`ui/components/text-buffer.ts` 4,284 行、`i18n/index.ts` 2,085 行、`session/index.ts` 1,935 行、`session/store.ts` 1,512 行、`UserInput.tsx` 1,306 行、`useChat.ts` 1,298 行。`useChat` 同时拥有斜杠分发、远程轮询、shell 模式、压缩、流式、权限、队列和回退。

### 3.3 工具系统现状

工具层比"骨架"判断要完整：

- 统一接口：`tools/types.ts:73` 定义 `Tool`（name、description、parameters、preprocess、run、readonly、policy），`validateArgs.ts:242` 在运行时按 schema 校验参数，并给出可修复的错误路径与近似字段名。
- 注册与门控：`tools/registry.ts` 按基础、工作区、搜索、编辑、子代理、团队、headless 分组；能力检查决定是否广告某个工具；`builtInToolNames.ts` 与 `toolGuidance` 维护名称与提示。
- 并发：`tools/specs/concurrency.ts` 把调用分为 shared、exclusive、keyed 三种；只读最多并行 8 个，编辑按文件键并行，危险命令强制独占；`toolExecution.ts:435-482` 先顺序做权限决定，再按计划分组执行。
- 权限：六种模式 + `permissions/defaultPolicies.ts` + 会话批准 + `packages/terminal-security` 的 1,266 行命令静态分析。
- 后台作业：`BackgroundJobService` 最多 5 个并发作业，单作业保留 1,000 行输出。
- 深度工具：LSP（definition、references、hover、documentSymbol、callHierarchy、importGraph、diagnostics）、AST 搜索、glob/ripgrep、浏览器 CDP、计算机控制、图片读取与压缩、notebook 编辑、web 搜索（DuckDuckGo HTML + Exa MCP）。

缺口集中在运行时约束，而不是工具数量：没有持久 shell（每条命令新起登录 shell，cwd 与环境不保持）、没有 OS 沙箱、可中断只是"合作式"（47 个工具实现里只有 4 个读取 `ctx.signal`）、批次等待无条件、工具输出上限分散在各实现里。

## 四、能力矩阵

评级 1 至 5，5 为 Claude Code 同级。

| 维度           | 现状                                                                          | 评级 | 主要缺口                                                                       |
| -------------- | ----------------------------------------------------------------------------- | ---- | ------------------------------------------------------------------------------ |
| 回合循环与终止 | 预算、步数、超时、重复调用、失败追踪齐备                                      | 4    | 工具批次不可中断；状态仍是手写 `while(true)` 加散落标志                        |
| 上下文与缓存   | 实测用量、微压缩、自动压缩、前缀分节与断点治理                                | 4    | 剪枝方向错误；测量长度与实际请求不一致；压缩摘要污染历史                       |
| 工具广度       | 40 余个内建工具 + MCP + 技能 + 子代理工具                                     | 5    | 广度已超 Claude Code，深度参差                                                 |
| 工具深度       | 编辑、补丁、LSP、AST、浏览器、计算机、后台任务都有；Tool 接口与参数校验已统一 | 3.5  | 缺持久 shell；参数截断后以空对象执行；没有"必须可中断"的契约；部分工具实现较薄 |
| 权限模型       | 六种模式、auto 分类器、规则优先级、会话批准                                   | 4.5  | 规则语言较粗；无审计日志                                                       |
| 执行隔离       | 只有命令静态分析（`terminal-security` 1,266 行）                              | 1.5  | 无 OS 级沙箱、无网络策略、无文件系统边界                                       |
| 会话与恢复     | resume、fork、租约、append-only transcript                                    | 3.5  | 无文件快照/回退；保存失败静默；transcript 无上限                               |
| 多代理与团队   | 子代理、团队、worktree、后台控制、任务列表                                    | 4    | 全局状态限制并发；团队与任务两套列表未统一                                     |
| 扩展机制       | hooks、skills、plugins、MCP、自定义命令、输出风格                             | 4.5  | 插件缓存只按目录 mtime 失效；加载冲突只记录                                    |
| 宿主与操作面   | TUI、headless、serve、ACP、VS Code                                            | 3.5  | surface 启动逻辑重复；ACP 无斜杠命令；无桌面/Web/远程控制                      |
| 质量工程       | 三平台矩阵、覆盖率门槛、e2e、架构守卫、文档漂移守卫                           | 4    | 无 agent 质量 eval；发布链路不跑测试；any 未约束                               |
| 可观测与发布   | 本地日志、可选 OTLP 指标、校验和安装脚本                                      | 2.5  | 无 tracing/崩溃上报；发布无签名、SBOM、变更日志自动化                          |

## 五、关键发现清单

证据等级：A 为本次实测，B 为代码走查确认，C 为需要复现测试确认。

### P0（先修，影响正确性或安全）

| ID  | 发现                             | 证据                                                                                                                                                                                                                                         | 影响                                                       | 修复方向                                                              |
| --- | -------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------- | --------------------------------------------------------------------- |
| E1  | 压缩摘要被写进实时历史后又被丢弃 | `summarizeWithEngine.ts:57` 以 `isCompacting=true` 递归调用循环；`handleToolCalls.ts:78-87` 在无工具调用时把摘要写入 ChatHistoryService，使 `historyGeneration` 前进；`streamChatResponse.autoCompaction.ts:476-489` 因代际不一致放弃替换。B | 自动压缩不稳定，transcript 被摘要轮污染                    | 压缩调用使用独立、无服务写入的 history；或在 compact 模式下禁止写服务 |
| E2  | 超限剪枝删除最新消息             | `requestPreparation.ts:324-336` 循环调用 `pruneLastMessage`；`compaction/index.ts:509-518` 用 `slice(0, -1)` / `slice(0, -2)` 从尾部删除。B                                                                                                  | 上下文超限时先丢掉当前用户请求或最新工具结果               | 改为从最旧的可压缩轮次删除；新增"最新用户消息必保留"断言              |
| E3  | 工具批次无法被中断               | `toolDispatch.ts:101` 未把 signal 传给 `executionGate.run`；`toolExecution.ts:476-482` 无条件等待全部调用；47 个工具实现里只有 4 个读取 `ctx.signal`。B                                                                                      | Ctrl+C 与 headless 超时无法约束长时间工具                  | gate 与批次统一接收 signal；所有工具必须实现可中断契约                |
| E4  | 重试预算叠乘                     | `exponentialBackoff.ts:92` 默认 10 次；`chatCompletionStreamWithBackoff` 与 `withExponentialBackoff` 两层包装；循环再对 `stream_stall` 重试 3 次。B                                                                                          | 单次故障最多约 33 次尝试，用户看到长时间无响应             | 合并为一层预算；重试等待可中断；记录每次尝试原因                      |
| E5  | 无执行沙箱                       | 全仓库无 bubblewrap/seatbelt/landlock/seccomp 引用；权限只做策略判断与命令静态分析。A                                                                                                                                                        | 一旦批准命令，工具拥有完整用户权限；无法安全运行不可信仓库 | 增加沙箱后端接口与三档策略：只读、工作区写、完全访问                  |
| E6  | 无 agent 质量评估                | 根 `eval/` 只有 `.gitignore`；唯一基准是检索 eval（12 用例）。A                                                                                                                                                                              | 无法回答"这版比上版强吗"，也无法防长任务回归               | 建立任务级 eval：脚本化模型 + 真实模型夜间跑                          |

### P1（架构与可靠性）

| ID  | 发现                                  | 证据                                                                                                                            | 影响                                           |
| --- | ------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------- |
| A1  | 引擎在 CLI 包内，VS Code 跨包相对导入 | `VsCodeEngineHost.ts:18`；`docs/CLIENTS.md:165`                                                                                 | 无法独立发布/嵌入；边界测试只约束了 `ui/` 方向 |
| A2  | 进程级单例与模块级可变状态            | `engine/context.ts:66`；`microCompact.ts:48`、`requestPreparation.ts:224`、`systemPromptSeries.ts:23`                           | 单进程多会话不可行；并发委托互相污染           |
| A3  | 测量长度与实际发送不一致              | `streamChatResponse.ts:423-429` 在内部剪枝前记录 `chatHistory.length`；`processStreamingResponse.ts:135-144` 之后才剪枝         | 压缩触发点漂移                                 |
| A4  | 微压缩改写前缀但未归因                | `compactionHelpers.ts:104-119` 替换工具内容；只有 `prepared.compacted` 调用 `noteCompaction`（`streamChatResponse.ts:364-367`） | 缓存断点报告不准确                             |
| A5  | 执行使用实时工具表而非冻结表          | `processStreamedToolCalls` 从 `engine.tools` 解析（`toolExecution.ts:90-94`），请求由固定列表构建                               | 回合中途切模式可能执行未广告的工具             |
| A6  | 无服务回退丢失工具结果                | `handleToolCalls.ts:145-155` 本地插入 assistant 工具调用，结果只写服务；返回的条目被忽略                                        | 产生未回答的工具调用请求                       |
| A7  | 截断的工具参数按 `{}` 执行            | `chunkProcessing.ts:163-170` 吞掉解析失败；`processStreamingResponse.ts:344-355` 只校验工具名                                   | 可选参数工具在空输入上运行                     |
| A8  | 流 stall 耗尽时丢弃部分文本           | `processStreamingResponse.ts:326-335` 返回部分内容，但 `streamChatResponse.ts:485-494` 提前返回，未累加                         | 用户丢失最后一截回答                           |
| A9  | 历史写入失败被空 catch 吞掉           | `toolDispatch.ts:183-190,232-235`；`permissionFlow.ts:245-251,321-327,380-386`                                                  | 缺工具结果直到下一次 provider 报错才暴露       |
| A10 | transcript 增长无上限                 | `store.ts:558-594` 非前缀修改追加全量快照；`sizeBytes` 记录但不限制                                                             | 长会话磁盘与加载时间线性增长                   |
| A11 | ACP 行为不与 TUI 对齐                 | `acp/worker.ts:628-648` 无斜杠分发；ACP 不触发 hooks；标题与提示词组装各自实现                                                  | 同一仓库在不同宿主表现不同                     |
| A12 | 命令真值有三份                        | `builtins.ts`、`handlers/index.ts`、文档表；`/skills` 可分发但不在补全表                                                        | 文档漂移与不可发现命令                         |
| A13 | 服务初始化失败被吞掉                  | `services/index.ts:278-292`、`services/ServiceContainer.ts:394-403` 逐服务 warn-and-continue                                    | 坏配置在首次请求时才以"没有模型"出现           |

### P2（工程质量与可运维）

| ID  | 发现                                                  | 证据                                                            | 影响                     |
| --- | ----------------------------------------------------- | --------------------------------------------------------------- | ------------------------ |
| Q1  | 发布工作流不跑 lint/typecheck/test                    | `.github/workflows/cli-release.yml`                             | 可能发布未验证产物       |
| Q2  | core 与 packages 无覆盖率门禁，packages 不跑 tsc/lint | `engine-checks.yml`                                             | 旧引擎与适配层欠账不可见 |
| Q3  | `no-explicit-any` 被后置规则关闭                      | `extensions/cli/eslint.config.js`                               | 约 1,919 处 any 无约束   |
| Q4  | 重试掩盖不稳定测试                                    | CI `retry: 1`，smoke `retry: 2`                                 | 竞态被隐藏               |
| Q5  | 无 tracing、无崩溃上报                                | 仅可选 OTLP 指标与本地日志                                      | 线上问题无法定位         |
| Q6  | 无签名、SBOM、变更日志自动化                          | release 只产出 sha256                                           | 供应链与发布可信度不足   |
| Q7  | `build-meta.json` 6.2 MB 被跟踪                       | `extensions/cli/build-meta.json`                                | 仓库膨胀                 |
| Q8  | core 死代码与双栈                                     | `core/context` 5.4k 行零引用；core/llm 与 openai-adapters 并存  | 认知负担与构建体积       |
| Q9  | 插件缓存失效条件不足                                  | `plugins/loader.ts:124-146` 只按根目录 mtime/size               | 原地修改插件不生效       |
| Q10 | i18n 仍有硬编码文案                                   | `ToolResultSummary.tsx`、`TeamTasksSelector.tsx`、`builtins.ts` | 中文界面不完整           |
| Q11 | 817 行键位表定义了无人分发的命令                      | `ui/key/keyBindings.ts` 与 `ui/keyBindings.ts` 两套契约         | 维护误导与死配置         |

## 六、目标架构

```
packages/
  protocol/        事件、命令、id、错误码。无业务逻辑，无宿主依赖。
  engine/          回合状态机、运行时、上下文、压缩、模型网关、工具契约、权限与沙箱、持久化接口、遥测接口。
  engine-tools/    内建工具实现（文件、shell、搜索、LSP、浏览器、MCP 适配）。
hosts/
  cli/             TUI、headless、serve、ACP 四个 surface，只做展示与传输。
  vscode/          扩展宿主与 webview，只做 IDE 能力适配。
```

依赖方向：`protocol <- engine <- engine-tools <- host`。反向导入由 CI 守卫拒绝。

### 6.1 运行时 API

```ts
const runtime = createRuntime({
  cwd,
  config,
  approval: approvalHandler,
  events: eventSink,
});
const turn = runtime.startTurn({ input, mode });
turn.interrupt();
runtime.fork(sessionId);
await runtime.checkpoint();
```

- `SessionRuntime` 持有 chat history、权限、模型、工具、MCP、hooks、遥测，不再有进程单例。
- `TurnState` 升级为显式状态机：`idle -> preparing -> requesting -> streaming -> awaiting_permission -> executing_tools -> compacting -> completed|failed|interrupted`。每次迁移写入事件日志，崩溃后可重放。
- 工具结果、压缩标记、权限决定都进入同一份 append-only 事件日志；transcript 是它的投影。
- 宿主只实现端口：文件读写、终端、审批、事件接收。端口缺失时以显式错误失败，不再回落到全局。

### 6.2 工具契约

现有 `Tool` 接口（`tools/types.ts:73`）与 `validateToolCallArgs`（`tools/validateArgs.ts:242`）方向正确，不需要推倒重来。需要补的是三件事：

- 可中断契约：`ToolRunContext.signal` 已存在，但没有强制所有工具响应；批次与执行门也没有统一接收 signal。把"必须可中断"变成接口约束与 CI 检查。
- schema 单源：当前 `ParameterSchema` 是手写的 JSON Schema 子集，生成请求 schema 与运行时校验各写一遍；改为一份 schema 同时生成两者。
- 结果契约：统一文本、图片、溢出文件的返回形状与大小上限；MCP 结果通过同一个适配器进入。
- 一个注册表：CLI 与 VS Code 共用同一份工具目录，能力差异只由宿主端口决定。

### 6.3 安全模型

- 三档沙箱：`read-only`、`workspace-write`、`danger-full-access`。Linux 用 bubblewrap/landlock，macOS 用 seatbelt，Windows 先做进程与路径约束，缺后端时显式降级并提示。
- 网络策略独立于文件策略；默认工作区写模式禁止外联，除非规则放行。
- 所有批准与拒绝写入审计日志，包含工具、参数摘要、规则命中、模式与时间。
- 静态命令分析保留为第一层，不再被当作隔离手段。

### 6.4 评估体系

- `eval/agent/`：任务夹具 + 脚本化模型 + 真实模型两种模式。
- 每个任务断言：最终文件状态、必需工具调用、禁止工具调用、退出码、token 与耗时上限。
- 夜间跑真实模型；PR 跑脚本化模型；结果写 JSON 并在 CI 比较基线。

## 七、路线图

每个阶段默认 2 周一个迭代，单人节奏按 18 个迭代估算，约 9 个月。

### 阶段 0：度量与门禁（3 周）

交付：

- `eval/agent/` 最小可用：5 个任务、脚本化模型、基线 JSON。
- 发布工作流加入 lint、typecheck、单测与"解包后运行 `tnt --version`"冒烟。
- `engine-checks.yml` 为 core 与 packages 加 tsc、lint、覆盖率下限。
- 删除 `build-meta.json` 跟踪；加 npm 生态 Dependabot 与 `npm audit`。
- 失败测试报告：CI 输出 junit，连续失败的用例单独标记。
- `no-explicit-any` 改为 error + 现有热点文件白名单。

验收：故意引入一个失败任务，eval 与 CI 都能红；发布工作流在测试失败时拒绝上传。

规模：新增约 2,000 行（eval + 脚本），删除约 6 MB 跟踪产物。

### 阶段 1：引擎包化与会话运行时（6 周）

交付：

- 新建 `packages/engine`，先以 re-export 兼容层迁移 `stream/`、`loop/`、`compaction/`、`permissions/`、`tools/`、`subagent/`、`session/controller.ts`。
- 定义公开 API 与端口接口；CLI 与 VS Code 改为依赖包，不再相对导入。
- `SessionRuntime` 对象图替换进程单例；`runWithEngineServices` 从"可选注入"改为"必须注入"。
- 并发两会话测试：同一进程内两个 cwd、两套模型、两套权限互不影响。
- 回合状态机与事件日志；崩溃后可从最后一条事件恢复。
- 持久化：保存失败上报到界面；transcript 快照改为增量 + 保留策略。

验收：架构测试同时约束两个方向；单进程并发两会话测试通过；`kill -9` 后恢复测试通过；`tsc`、全量测试、e2e 绿。

规模：新增约 8,000 至 12,000 行（运行时、端口、迁移适配、测试），移动约 55,000 行。

### 阶段 2：工具运行时与沙箱（6 周）

交付：

- 统一 `defineTool` 契约与单一注册表；MCP 适配器迁入。
- 持久 shell：cd、环境变量、后台作业在多次调用间保持；作业面板统一。
- 编辑引擎加固：文件版本（mtime + hash）、冲突检测、原子写、编辑后诊断闭环。
- 沙箱三档与网络策略；越权测试集 30 例。
- 权限规则语言扩展：工具 + 路径 glob + 命令模式 + 网络域；审计日志。
- 参数校验失败拒绝执行；工具输出溢出与媒体处理统一。

验收：沙箱逃逸测试集全绿；命令注入语料零穿透；编辑冲突测试通过；工具契约测试覆盖全部内建工具。

规模：新增约 10,000 至 15,000 行，删除重复工具实现约 3,000 行。

### 阶段 3：循环深度与评估驱动（6 周）

交付：

- 修完 P0 的 E1 至 E4，并为每条加回归测试。
- 上下文预算分配器：按工具结果类型分配预算，语义剪枝替代尾删。
- 模型路由：摘要、分类、子任务使用便宜模型；主循环保持强模型。
- 验证回合：实现后自动运行相关测试/诊断，失败进入修复循环，带轮次上限。
- 子代理与团队的可恢复执行：worktree、文件声明、取消、预算、报告契约。
- eval 扩展到 30 个任务，纳入 CI 基线比较。

验收：eval 任务成功率相对阶段 0 提升并写入门禁；长会话 200 轮无压缩污染；缓存命中率与 token 成本有报表。

规模：新增约 8,000 至 12,000 行（含测试）。

### 阶段 4：操作逻辑与宿主一致性（6 周）

交付：

- 文件级 checkpoint / rewind：回合开始前快照，支持回退到任一用户消息。
- 统一任务与作业：主 agent 的 todo、后台 shell、团队任务进入一个视图。
- ACP 对齐：斜杠命令、hooks、标题生成、提示词组装走同一准备流程。
- 多会话：TUI 内切换、并行会话、会话搜索与导出。
- headless 批处理：多提示、JSON 输出 schema、成本预算、GitHub Action。
- 远程控制：`serve` 事件流与权限桥接的稳定协议。

验收：跨宿主场景测试（TUI/headless/ACP 同一输入得到同一工具序列）；rewind 恢复文件与历史；多会话并发测试。

规模：新增约 6,000 至 10,000 行。

### 阶段 5：持续硬化（长期）

- 拆分上帝文件；CI 文件行数预算。
- 类型收紧：`noUncheckedIndexedAccess`、`exactOptionalPropertyTypes`，引擎内 any 清零。
- 删除或隔离 core 死代码与双栈；把 VS Code 仍需要的 autocomplete/nextEdit 迁入独立包。
- 发布：签名、SBOM、变更日志、金丝雀、回滚。
- 可观测：结构化 tracing、崩溃上报（可选、默认关闭）、会话级诊断包。
- 文档：模块文档生成与漂移守卫扩展到 plans/specs。

## 八、度量体系

| 类别     | 指标                                       | 目标                                    |
| -------- | ------------------------------------------ | --------------------------------------- |
| 任务质量 | eval 任务成功率                            | 建立基线后每阶段提升，回归即红          |
| 工具质量 | 工具调用错误率、参数校验失败率             | 错误率低于 2%，校验失败零执行           |
| 上下文   | 每任务 token、缓存命中率、压缩次数         | 缓存命中率高于 80%，压缩不污染历史      |
| 可靠性   | 会话保存成功率、恢复成功率、崩溃率         | 保存失败必须可见；恢复成功率 100%       |
| 性能     | 冷启动 p50/p95、首 token 延迟、bundle 大小 | 冷启动 p50 低于 200 ms，bundle 不增长   |
| 安全     | 沙箱逃逸用例通过率、危险命令拦截率         | 逃逸 0，拦截 100%                       |
| 工程     | 覆盖率、any 数、最大文件行数、CI 时长      | 覆盖率不降，any 递减，单文件上限 800 行 |

## 九、风险与取舍

1. 行数不是目标。仓库自己的 `extensions/cli/spec/index.md` 写着"Fight to keep tnt simple"。要达到 Claude Code 级能力，应该增加的是运行时、沙箱、评估、工具契约这些"能力密度高"的代码，而不是把功能表铺满。
2. 大迁移有回归风险。阶段 1 必须先加双向边界测试与兼容 re-export，再移动文件；每个迭代结束都必须全量绿。
3. 单人维护节奏有限。近 90 天 85 个提交，说明可持续节奏约为每周 6 至 7 个提交。路线图按 9 个月排，不按 3 个月排。
4. Claude Code 的 60 万行无法核实，跨代码库比较行数没有意义。可比较的是任务成功率、工具错误率、恢复能力与安全边界。
5. 沙箱会带来平台差异。Windows 先做降级实现并明确提示，不在第一阶段追求三平台同等隔离。

## 十、未来两周可做的七件事

1. 修 E2（剪枝方向）并加"最新用户消息必保留"测试。
2. 修 E1（压缩摘要污染）并加"压缩后历史只多一条摘要标记"测试。
3. 修 E4（重试叠乘），把重试等待改为可中断，并加最大尝试次数测试。
4. 在 `eval/agent/` 放 5 个任务，接现有 mock LLM 服务器，产出基线 JSON。
5. 发布工作流加测试与安装冒烟；失败即拒绝上传。
6. `saveSession` 失败改为可观察：返回结果或在 UI 显示错误；补磁盘失败测试。
7. 写 ADR：`packages/engine` 的公开 API、端口与依赖规则，作为阶段 1 的施工图。

## 附：本次审计的验证记录

- `cd extensions/cli && npx vitest run src/stream --reporter=dot`：60 文件、318 用例、13.28 秒、退出码 0。
- `cd extensions/cli && npx vitest run eval/retrieval --reporter=dot`：2 文件、12 用例、6.62 秒、退出码 0。
- `cd extensions/cli && npx tsc --noEmit`：退出码 0。
- `node dist/tnt.js --version`：0.12 秒、约 69 MB RSS，三次一致。
- 行数、文件数、any 数、TODO 数、core 引用关系均由 `find`、`grep`、`wc` 现场统计。
- 标为 C 的缺陷来自代码走查，修复前需要先写复现测试。
