# WP4.2 统一任务与作业视图（2026-12-16，部分完成）

分支：`fix/p0-engine-reliability`

## 实现

- 新增 `session/taskBoard.ts`：把三种工作来源投影成同一张表：
  - 主 agent 的 Todo（从历史中的 todo payload 重放）；
  - 后台作业（`JobManager.getAllJobs()`，含 running/pending/completed/
    failed/cancelled）；
  - 团队共享任务（`getCurrentTeamRunId` + `listTeamTasks`）。
- 统一状态为 `pending` / `active` / `done` / `failed`，保留 `source` 与
  `cancelable`（当前只有后台作业可取消），并 `formatTaskBoard` 输出稳定的
  文本表。
- 纯投影 `projectTaskBoard` 不做 I/O；`buildTaskBoard` 只负责读取三个来源，
  读取失败按空列表处理，不影响其它来源。
- 测试 `session/taskBoard.test.ts` 3 例：三种来源归一化与状态映射、终态
  作业/完成 todo、空表与文本格式。

## 测试

- engine 全量：435 个文件、3,700 个用例通过（一次运行出现 1 个既有计时类
  偶发失败，重跑全绿）；`tsc --noEmit` 通过。

## 未完成

- `/tasks` slash command 仍只打开团队任务列表，尚未切换到 `buildTaskBoard`；
  `/jobs` 的取消动作也没有接到 board 的 `cancelable`。
- TUI 没有统一的 board 组件；事件流与视图投影尚未合并。
- 团队任务的取消/认领动作没有暴露在 board 上。
