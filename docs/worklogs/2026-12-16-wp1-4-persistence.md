# WP1.4 持久化硬化（2026-12-16）

分支：`fix/p0-engine-reliability`

## 实现

- 增量日志之外的周期投影：`<session-root>/snapshot.json` 保存当时的可见历史、
  scalar 与 header，并记录 `transcriptBytes`（投影覆盖的日志字节数）。每追加
  `TNT_SESSION_SNAPSHOT_EVERY`（默认 500）条记录重写一次投影；加载时读取投影，
  只解析其后的日志尾部。投影损坏、字节数对不上或被压缩后的新日志比下去时，
  自动退回完整重放，数据不丢。
- 单会话大小上限：`TNT_SESSION_MAX_BYTES`（默认 32 MiB）。超过上限时把
  transcript 原子重写为 header + 当前历史 snapshot + session-info，丢弃
  compaction、rewind、编辑已经替换掉的旧消息体；投影文件同时删除。压缩后仍
  超限则抛出 `SessionStoreError("TOO_LARGE")`，保存失败照常上报，绝不静默截断
  可见历史。
- transcript 的整文件写入改为 `writeFileAtomically`（临时文件加 rename）；
  追加写保持 `appendFileSync`，崩溃只会留下可跳过的尾部半行。
- 历史分叉不再写全量 snapshot：`buildHistoryRecords` 先对公共前缀补
  `message-patch`，再写 `rewind` 到最后一个共同消息，然后追加新分支的
  `message` 记录。旧实现每次分叉都复制整段历史，长会话会成倍膨胀。
- 保存重试：`saveSession` 对 `EBUSY`、`EAGAIN`、`ETXTBSY`、`EINTR` 最多尝试
  3 次（日志记录重试），其它错误（`ENOSPC`、`EACCES`、`EPERM`、`EROFS`、
  `TOO_LARGE`）立即失败。失败结果带 `attempts`，`saveStatus` 的告警结构保持
  不变，TUI 状态栏与 headless 退出码继续消费同一个失败记录。
- 保留策略：活会话不自动删除；已删除会话进入 trash，保留最近 50 个；会话内
  被替换的消息体在上限触发压缩时回收。旧 session（legacy 单 JSON）仍在首次
  保存时迁移，v2 旧格式（无投影文件）直接完整重放。

## 测试

- `src/session/store.test.ts` 新增 5 个用例：周期投影写入与尾部合并、投影损坏
  回退完整重放、分叉用 rewind 而非 snapshot、超限压缩后文件变小且历史一致、
  可见历史本身超限抛 `TOO_LARGE`、10 万条消息加载上限（实测约 0.5 秒，
  断言 15 秒）。
- `src/session/index.test.ts` 新增 2 个用例：瞬时错误重试后成功；持续瞬时错误
  3 次后失败并报告 `attempts`。
- 验证：engine 全量 `npx vitest run` 421 个文件、3,637 个用例通过；
  `tsc --noEmit` 通过。

## 未完成

- `store.ts` 仍未拆分；roadmap 审计建议的 H1a 拆分留到后续，先把持久化行为
  固定下来。
- 真实磁盘满、只读 home、跨进程同时写的端到端用例仍以 mock 与租约单测覆盖，
  未在 CI 里制造文件系统故障。
