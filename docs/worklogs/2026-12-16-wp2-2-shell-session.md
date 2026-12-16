# WP2.2 持久 shell 与作业管理（2026-12-16）

分支：`fix/p0-engine-reliability`

## 实现

- 新增 `packages/engine/src/tools/shellSession.ts`：
  - 每个会话一个长驻 POSIX shell（bash `--noprofile --norc`、zsh `-f`、sh
    无参数），通过 `{ command } 2>&1` 加哨兵行
    `MARK<cwd>\037<status>` 框定输出、cwd 与退出码。
  - `cd`、`export`、函数在当前 shell 内生效，下一条命令继承。
  - 空闲超时与运行 abort 都会杀掉 shell 进程组并返回带说明的结果；下一条
    命令重新拉起 shell。`dispose` 与进程 `exit` hook 负责清理，不留下孤儿。
  - 会话按 `engineServices().session.promptCacheKey()` 隔离，缺失时退回
    workspace 根路径。
- `Bash` 工具默认走持久 shell（非 Windows）；新增可选参数
  `fresh: true` 走原一次性 `spawn` 路径。`TNT_PERSISTENT_SHELL=0` 可全局关闭。
  一次性路径保留原有的进程组停止、超时、SIGTERM→SIGKILL 与后台迁移。
- 新增 `services/JobManager.ts`：`JobManager` 门面包住
  `BackgroundJobService`，工具层改用 `jobManager` 创建/查询/取消作业；
  `utils/exit.ts` 也经由同一个门面统计与清理。后台作业、轮询作业与 shell
  共享同一张表与并发上限。
- 前缀摘要更新：Bash 新增 `fresh` 参数使工具前缀增加 244 字符，摘要从
  `4fcdea23a86d6067`/40747 变为 `3ef1ffa0361c2551`/40991；
  `ARCHITECTURE-tnt.md` 与 `toolPrefixFingerprint.test.ts` 同步。

## 测试

- 新增 `src/tools/shellSession.test.ts` 6 个用例：cwd 保持、export 保持、
  `exit` 后会话重建、预先 abort 立即返回、运行中 abort 5 秒内返回、
  100 次命令复用同一 shell pid。
- 新增 `src/tools/runTerminalCommand.persistent.test.ts` 3 个用例：跨工具调用
  保持 cwd、跨调用保持变量、`fresh` 不污染持久 shell。
- `runTerminalCommand.test.ts` 的一击式进程控制用例显式设置
  `TNT_PERSISTENT_SHELL=0`，继续覆盖原有 SIGTERM/SIGKILL 与 spawn 失败路径。
- engine 全量：426 个文件、3,659 个用例通过；`tsc --noEmit` 通过。

## 未完成

- 持久 shell 运行期间按 Ctrl+B 的“移到后台”尚不支持：该命令仍在当前 shell
  里跑完或超时；一次性路径与显式后台作业不受影响。
- Windows 仍走一次性路径（没有等效的持久 POSIX shell）。
- ShellSession 每个会话只保留一个；同一会话并发两个 Bash 调用会报
  “already running”，执行层目前不会并行发起两个 Bash。
