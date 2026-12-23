# 持久 shell 会话与作业管理门面（2026-12-22）

移植并适配自 `e9dd563c0`，路径从旧 monolith `packages/engine/src` 迁到 `extensions/cli/src`。

## 实现

- 新增 `extensions/cli/src/tools/shellSession.ts`：
  - 每个会话一个长驻 POSIX shell（bash `--noprofile --norc`、zsh `-f`、sh
    无参数），通过 `{ command } 2>&1` 加哨兵行
    `MARK<cwd>\037<status>` 框定输出、cwd 与退出码。
  - `cd`、`export`、函数在当前 shell 内生效，下一条命令继承。
  - 空闲超时与运行 abort 都会杀掉 shell 进程组、清空缓冲并重置会话；
    下一条命令重新拉起 shell。`dispose` 与进程 `exit` hook 负责清理，
    不留下孤儿进程；空闲时子进程与管道 unref，命令执行期间再 ref。
  - 同一会话的并发调用按到达顺序排队串行执行，不再直接抛错；会话
    `dispose` 后排队中的调用立即以关闭结果返回。
  - 启动 shell 时经过 `wrapWithSandbox`，与一次性路径一致地遵守
    `TNT_SANDBOX` / `TNT_SANDBOX_NETWORK` 策略。
  - 会话按 `engineServices().session.promptCacheKey()` 隔离，缺失时退回
    workspace 根路径。
- `extensions/cli/src/tools/runTerminalCommand.ts`：
  - 非 Windows 默认走持久 shell；新增可选参数 `fresh: true` 走原一次性
    `spawn` 路径。`TNT_PERSISTENT_SHELL=0` 可全局关闭。
  - 编辑器 terminal runner 仍保持最高优先级；一次性路径保留原有的进程组
    停止、SIGTERM→SIGKILL、超时与后台迁移行为。
  - 持久路径复用 `presentBashOutput` 的截断与 spill 行为，并在非零退出码前
    加上 `Exit code N`。
  - 将输出截断辅助抽到 `tools/bashOutput.ts`，保持 `runTerminalCommand.ts`
    在 ESLint `max-lines` 以内；`presentBashOutput` 仍从原模块重导出。
- 新增 `extensions/cli/src/services/JobManager.ts`：`JobManager` 门面包住
  `BackgroundJobService`，并按当前主分支签名透传 sessionId/cwd；`Bash` 与
  `utils/exit.ts` 改用 `jobManager` 创建/统计/清理后台作业。
- 前缀摘要更新：Bash 新增 `fresh` 参数使工具前缀增加 244 字符，摘要从
  `217ffef74912d810`/50186 变为 `f096b8a526b0f634`/50430（53 个工具）；
  `ARCHITECTURE-tnt.md` 与 `toolPrefixFingerprint.test.ts` 同步。
- `branding.test.ts` 的 `ENVIRONMENT_INTERFACE` 加入
  `TNT_PERSISTENT_SHELL`。

## 测试

- 新增 `src/tools/shellSession.test.ts` 11 个用例（Windows 跳过）：cwd 保持、
  export 保持、`exit` 后会话重建、预先 abort 立即返回、运行中 abort 5 秒内返回
  并杀掉进程组、超时杀掉进程组后重建、`dispose` 结束等待中的命令并清理进程、
  并发命令按顺序排队执行、`dispose` 结束排队中的命令、按会话键隔离实例、
  100 次命令复用同一 shell pid。
- 新增 `src/tools/runTerminalCommand.persistent.test.ts` 3 个用例（Windows
  跳过）：跨工具调用保持 cwd、跨调用保持变量、`fresh` 不污染持久 shell。
- `src/tools/runTerminalCommand.test.ts` 设置并恢复
  `TNT_PERSISTENT_SHELL=0`，一次性进程控制用例继续覆盖原有 SIGTERM/SIGKILL
  与 spawn 失败路径。
- 验证：目标测试与 architecture、branding、untranslatedOutput、sandbox
  策略、interruptibility、toolPrefixFingerprint 全部通过；在
  `TNT_SANDBOX=workspace-write` 下持久 shell 与工具级用例 14 例通过；
  `npx tsc --noEmit`、Prettier 与 ESLint 通过。

## 持久 shell 的“移到后台”（2026-12-23）

一次性路径早就能按 Ctrl+B 把命令交给后台作业，持久 shell 不能：命令在唯一
的那个 shell 的前台跑，工具调用要等它结束才返回。这一轮让持久 shell 也能交出
前台。

- `ShellSession` 增加 `canDetach` / `detach` / `stopDetached`：
  - `detach` 立即以 `{ detached: true, exitCode: null }` 结算调用方的 promise，
    命令继续在那个 shell 里跑，后续输出转交后台作业；
  - 串行链（`tail`）直到真正的哨兵行到达才释放，所以下一条命令仍然等它跑完，
    不会和它交错；
  - 移出前台后停止空闲计时与回合 abort：命令已属于后台作业，回合结束不再是
    停止它的理由；
  - `stopDetached` 杀掉进程组并以 `aborted` 结算，下一次命令重新拉起 shell；
  - 输出只在“已经不可能再是哨兵行前缀”的位置交给调用方，伪造或分片的哨兵
    不会漏进后台作业的输出。
- `runInPersistentShell` 监听 `backgroundRequested`：建会话作用域的作业、
  写入已有输出、注册取消钩子，并返回与一次性路径同形的
  `Command moved to background. Job ID: ...`，同时 `reportOutcome("background")`。
  作业数达到上限或 shell 已无运行中的命令时如实回退到前台，并在结果里说明。
- `BackgroundJobService` / `JobManager` 增加作业层入口 `markJobRunning`、
  `registerCancelHook`、`appendOutput`、`completeJob`、`failJob`：取消一个
  detach 出来的作业会真的停掉那条命令，而不是只把行标成 `cancelled`；
  `failJob` 也不再覆盖已取消的作业。

测试（Windows 跳过）：

- `shellSession.test.ts` 新增 4 例：detach 提前结算且串行链仍被持有、别的调用方
  无法 detach、空闲时无可 detach、`stopDetached` 之后下一条命令可用。
- `runTerminalCommand.persistent.test.ts` 新增 4 例：返回作业 id 且作业里有已有
  输出、退出码 7 落到作业上；下一条命令等 detach 的那条跑完；取消作业真的停掉
  命令；作业上限时回退前台。
- `extensions/cli` 全量套件通过（727 个文件；仅 `eval/agent/agentEval.test.ts`
  需要先构建 `dist/tnt.js`，属于环境依赖）；`npx tsc --noEmit`、ESLint 与
  Prettier 通过。

## 未完成

- Windows 仍走一次性路径（没有等效的持久 POSIX shell）。
- ShellSession 每个会话只保留一个，并发调用按顺序排队；排队的命令不单独计时，
  等待时间计入前一条命令的完成时间。
