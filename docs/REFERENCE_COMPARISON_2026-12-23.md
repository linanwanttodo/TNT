# TNT 对比参考实现与下一阶段能力缺口（2026-12-23）

本文档是交接资料：对比本地三个参考源码（pi、omp、Claude Code）与 TNT 的差距，列出可搬运的高价值缺口，按优先级排列。不包含具体实现步骤，留给后续迭代。

## 参考源码位置

| 参考 | 本地路径 | 规模 |
| --- | --- | --- |
| pi（earendil-works/pi） | `/home/lin/All_projects/GithubProjects/test-continue/pi` | packages 约 22 万行（coding-agent 7.7 万、tui 2 万、ai 2.9 万、durable 2.9 万、chord 3.5 万） |
| omp（can1357/oh-my-pi） | `/home/lin/All_projects/GithubProjects/test-continue/omp` | packages + crates，约 12 个 workspace 包 + 12 个 Rust crate（coding-agent 53MB、pi-natives 52MB、ai 15MB、catalog 17MB、tui 12MB） |
| Claude Code（本地源码） | `/home/lin/All_projects/GithubProjects/test-continue/claude-code` | src 约 49 万行 + packages 约 22 万行，共约 71 万行 |
| 质量标杆（make.fun IBAN 校验） | `https://github.com/linanwanttodo/iban-validator`（本地 `/tmp/iban-validator`） | 234 行：64K 查表（TRANS）、MOD27、LPAIR、T2、单遍字节扫描、延迟取模、零分配热循环、直写 Buffer、快慢双路径 |

TNT 当前源码规模：core 约 15.8 万行（不含 dist/node_modules）、CLI 25.7 万行、VS Code 宿主 3.9 万行、GUI 7.4 万行、packages 4.2 万行，合计约 57 万行。距离 Claude Code 71 万行还差约 14 万行，但**行数不是目标，能力缺口才是**。

## 总体判断

TNT 在工具广度（81 个工具 vs pi 10 个）、provider 覆盖（30+ 适配器）、权限/审计/沙箱、团队/会议/工作流、VS Code 与 GUI、compaction 预算精度上已超过 pi；欠缺集中在：**会话树与分支摘要、视觉/内存类结构化能力、终端体验细节、本地推理/预测加速、更强提示词工程与评测**。

## 高优先级缺口（建议先做）

1. **会话树导航与分支摘要**（pi: `packages/coding-agent/src/core/session-manager.ts` 的 id/parentId 树、`compaction/branch-summarization.ts`、`/tree`；Claude Code: `src/history.ts` + `fork`/`clone` 概念）
   - TNT 目前只有线性 `/back`、`/parent`、`/fork`（`/fork` 是 `tnt --fork <sessionId>` 命令，非任意历史点派生）。
   - 需要：会话条目 id/parentId 树结构、切分支时对离开分支生成摘要（复用现有 `COMPACTION_PROMPT` brief 结构与 summarizer）、`/tree` 交互选择。
2. **skills 的精细控制**（pi: `core/skills.ts` → `disable-model-invocation` frontmatter、symlink 冲突与诊断、`<available_skills>` 带 `<location>`；Claude Code: `src/skills/`）
   - TNT 有 `loadMarkdownSkills` + `skillCatalog`（按组渲染），缺“仅显式调用、不进模型自动选择”的开关。
3. **提示词工程与自检**（Claude Code: `src/constants/prompts.ts` 862 行、`systemPromptSections.ts`、`promptEngineeringAudit.runner.ts` 729 行；omp: `packages/coding-agent/src/prompts/system/*.md` 约 100 个场景模板）
   - TNT 已有章节化组装 + 字节指纹（`systemPrefixFingerprint.test.ts`、`ARCHITECTURE-tnt.md`），刚修了 3 处逻辑不一致（PR #119）。
   - 缺：提示词回归测试的“语义断言”层（Claude Code 的 audit runner 检查关键段落与错误模式）、按场景拆分的模板库（omp）、以及输出风格/人格系统。
4. **memory 系统升级**（Claude Code: `src/memdir/` 约 1656 行：相关记忆检索、年龄、团队记忆路径；omp: `packages/mnemopi` + `crates/pi-walker`）
   - TNT 只有 `core/settings/migration.ts` 里的 trust 标记和 `memoryState.ts`（19 行）+ `managementMemory.ts`（117 行），是简单的文件式记忆。
   - 可搬：按相关性检索记忆、记忆过期/年龄、跨会话索引（注意不要引入重型向量库依赖）。
5. **终端交互体验**（Claude Code: `src/vim/` 1513 行；omp: `packages/tui` 差分渲染 + `crates/pi-natives` 原生能力；pi: `tui/src/latex.ts` 1506 行纯函数）
   - TNT 使用 Ink/React（`extensions/cli/src/ui`），已有鼠标捕获、滚动、点击区域。
   - 可搬：vim 模式（独立状态机，与 UI 解耦）、LaTeX→Unicode 纯函数渲染器。

## 中优先级缺口

| 方向 | 参考 | TNT 现状 | 建议 |
| --- | --- | --- | --- |
| Prompt cache 主动保温 | pi `core/cache-warmer.ts`（453 行：TTL 90% 预热、成本决策纯函数 `expectedSavings >= $0.05`） | `extensions/cli/src/cache/` 只有被动校验（cacheHitGuard、cacheBreakReport、promptCacheKey） | 先把成本决策做成纯函数 + 只读报告，再接真实请求重放 |
| 嵌套工具调用记录 | pi `core/nested-tool-calls.ts`（263 行：用量合并、参数截断限额） | `tools/codeMode.ts` 无 nestedCalls 记录 | 等 Code Mode 真正支持工具内再调工具时再搬 |
| 视觉压缩 compaction | omp `packages/snapcompact`（把历史渲染为 PNG 帧给视觉模型读，本地确定性、无 LLM 调用） | TNT compaction 为文本摘要 | 复杂度高、依赖视觉模型，先评估收益 |
| 预测/推测执行 | omp `crates/pi-predict`（n-gram、smollm）、`packages/coding-agent/src/predict/`；Claude Code `src/proactive/` | 无 | 先评估用户价值再决定 |
| 会话导出 HTML | pi `core/export-html/`（ansi-to-html、template、tool-renderer）+ `session-export.ts` | `/export` 只导出 JSON（`ui/commands/handlers/sessionTransfer.ts`） | 加“导出 HTML”，先做纯静态渲染 |
| 图像处理 | pi `utils/image-resize*.ts` + `exif-orientation.ts`（Photon WASM，EXIF 自动纠正） | `tools/imageCompression.ts` 依赖 ImageMagick 命令行 | 先只搬 EXIF 方向纠正 |
| 项目信任/安全 | Claude Code `src/security/`；omp `security/`、`crates/pi-iso` | TNT 有 `config/trust.ts`、permissions 审计 | 按需补齐，不急于重构 |
| 调试器 / DAP | omp `packages/coding-agent/src/dap`、`debug` | 无 | 高价值但工程量大，单独立项 |
| LSP 深度集成 | omp `lsp/`；TNT 已有 `lsp/` 与多工具（definition/references/hover/callHierarchy） | TNT 已有 | 保持 |
| 本地推理 | omp `packages/coding-agent/src/tiny/`、`crates/pi-natives`、`llama-cpp` | 无 | 暂不搬，包体积与维护成本高 |
| 语音/IRC/远程控制桥 | Claude Code `src/ssh/`、`src/remote/`、`src/bridge/`；omp `stt/tts/voice/live/irc` | TNT 有 `voice/`、`serve.ts` | 远程/SSH 会话可评估，语音暂缓 |
| 浏览器自动化 | omp `browser/` + `browser-relay`；TNT 有 `tools/browser.ts` | TNT 已有 | 保持 |
| 协调者模式 | Claude Code `src/coordinator/`（436 行） | 无 | 可参考其“编排代理 + 子代理”模型 |
| 评测体系 | omp `packages/metaharness`、`if-bench`、`eval`；pi `packages/evals`；TNT 已有 `eval/` + `agentEval` | TNT 已有 | 可持续扩任务集 |

## 不搬清单

- **pi `packages/durable`**（约 8.5 万行持久化执行）：TNT 已有 session store + 原子写，架构不匹配。
- **pi `packages/chord`**（约 3.5 万行分布式热重载 RPC）：TNT 不是该架构。
- **pi `packages/tui` 整包**：TNT 是 Ink/React 栈；只搬其中纯函数（latex、fuzzy 等）。
- **omp `crates/pi-natives`**（52MB 原生/Rust 扩展）：引入前需评估构建与分发成本。
- **Claude Code 的 `bridge/`/`daemon/`**：与 TNT 的 `serve.ts` 定位重叠，先看 TNT 已有能力再定。

## 性能/质量标杆（make.fun IBAN 校验）

参考实现用 234 行达到极致性能的手段：预计算查表（65536 项 Uint8Array）、单遍字节扫描、延迟取模、零分配热循环、双缓冲直接写、明确快/慢路径。TNT 在热路径应优先关注：

- 工具输出/文件读取的分块截断（已有 `truncate.ts`、`output-accumulator`）。
- 系统提示词前缀稳定性（已有字节指纹测试）。
- compaction token 估算精度（已有 `measuredContext.ts`、`resultBudget.ts`）。
- 会话存储写入放大（已有 `store.writeAmplification.test.ts`）。

后续新功能（如会话树、记忆检索）应带**性能基准测试**与**边界测试**，不要只测 happy path。

## 交接状态（截至 2026-12-23）

- 已合并：#111 dependabot、#112 Advisor 设置、#113 会话清理、#115 未知模型列表、#116 macOS 注释说明、#117 配置文档、#118 审阅模型回退文案、#119 提示词逻辑修复（RULES_PREAMBLE 顺序、冲突优先级、memory 条款）。
- 在途：PR #120 `refactor/prompt-to-core`（共享提示词组装迁入 `core/prompt/`，CLI 适配层 + VS Code 直接调用 core；已修 lint/format/untranslated 基线，等待 CI）。
- 本地分支已清理：只剩 `main`、`fix/prompt-logic`、`refactor/prompt-to-core`；远端只剩 `main`、两个在途分支、`cla-signatures`。
- macOS 矩阵保持注释（runner 不可用，PR #114 已关闭，恢复分支已删）。
- 工作日志：`docs/worklogs/2026-12-23-*.md`（advisor-settings、session-team-state-cleanup、advisor-model-list、restore-macos-matrix、advisor-reviewer-unavailable、prompt-logic、prompt-to-core）。
