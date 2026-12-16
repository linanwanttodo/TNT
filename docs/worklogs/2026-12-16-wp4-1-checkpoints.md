# WP4.1 checkpoint 与 rewind（2026-12-16，部分完成）

分支：`fix/p0-engine-reliability`

## 实现

- 新增 `session/checkpoints.ts`：
  - 每次写文件前调用 `snapshotBeforeWrite`，按“当前用户消息数”记录该轮第一次
    写之前的文件内容（文件不存在记 `null`）。同一轮同一文件只记一次。
  - 写入 `<session-root>/checkpoints.json`（原子写），最多 200 条；超过 2 MiB
    或包含 NUL 的文件不记录，避免把二进制和大文件塞进状态目录。
  - `restoreFilesAfterMessage(sessionId, messageIndex, history?)` 计算回退目标
    之前的用户消息数，把此后的第一次快照恢复：原文件写回、新建文件删除；
    更早的快照保留，连续回退可以继续向前走。
- 接入写路径：`Edit`、`MultiEdit`、`Write`、`ApplyPatch`、`DeleteFile`、
  `NotebookEdit` 在真正写/删之前记录快照。
- TUI：`handleEditMessage` 在更新会话历史前调用文件恢复，失败的恢复只记 warn，
  不阻断回退。
- 会话目录随会话删除/回收一起清理（checkpoints.json 在 session root 内）。

## 测试

- 新增 `session/checkpoints.test.ts` 3 例：一轮内首次快照不覆盖、回退恢复原文
  并保留更早快照、回退删除新建文件、checkpoint 文件位置与清理。
- engine 全量：434 个文件、3,697 个用例通过；CLI 全量：225 个文件、
  1,466 个用例通过（3 个跳过）；`tsc --noEmit` 通过。

## 未完成

- 快照只在写入工具内触发；Bash 命令对文件的修改（`rm`、`sed -i`、格式化器）
  没有快照，回退不会恢复它们。
- 没有按回合开始前预扫描的方式记录“仅改动文件”；当前是写前惰性快照。
- checkpoint 没有与 transcript 的 rewind 记录显式对应，也没有 UI 列表/清理入口；
  删除会话依赖 session root 回收。
- 回退 e2e（编辑后回退、继续对话）尚未写成一条端到端用例。
