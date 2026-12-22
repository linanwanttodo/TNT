# 会话持久化硬化与保存失败可见性（2026-12-22）

移植并适配自 `6b786d448`，并补齐主分支尚缺的保存失败提示 UI 与 headless 退出处理。

## 实现

- `extensions/cli/src/session/store.ts`
  - 增量日志之外的周期投影：`<session-root>/snapshot.json` 保存当时的可见历史、
    scalar 与 header，并记录 `transcriptBytes`（投影覆盖的日志字节数）。每追加
    `TNT_SESSION_SNAPSHOT_EVERY`（默认 500）条记录重写一次投影；加载时读取投影，
    只解析其后的日志尾部。投影损坏、字节数对不上或被更短的日志比下去时自动退回
    完整重放。
  - 单会话大小上限：`TNT_SESSION_MAX_BYTES`（默认 32 MiB）。超过上限时把
    transcript 原子重写为 header + 当前历史 snapshot + session-info，丢弃
    compaction、rewind、编辑已经替换掉的旧消息体，并删除投影文件；压缩后仍超限
    则抛出 `SessionStoreError("TOO_LARGE")`，不静默截断可见历史。
  - 历史分叉不再写全量 snapshot：先用 `message-patch` 修补公共前缀，再 `rewind`
    到最后一个共同消息，随后追加新分支的 `message` 记录。
  - transcript 整文件写入改用 `writeFileAtomically`，追加写保持
    `appendFileSync`。
- `extensions/cli/src/session/index.ts` 与 `saveStatus.ts`
  - `saveSession` 对 `EBUSY`/`EAGAIN`/`ETXTBSY`/`EINTR` 最多尝试 3 次并记录重试；
    `ENOSPC`/`EACCES`/`EPERM`/`EROFS`/`TOO_LARGE` 立即失败。
  - 失败结果带 `attempts`，同时记录 `SessionSaveFailure` 并通知订阅者。
- 保存失败可见性
  - 新增 `SessionSaveWarning` 组件与 `useSessionSaveFailure` hook，接入聊天输入
    区页脚与非聊天页 `BottomStatusBar`；中文/英文文案走 i18n。
  - headless 流程在输出前保存会话，把保存失败并入 JSON 错误/提示，最终向 stderr
    输出原因并以非零退出码结束；退出前仍输出已生成答案。

## 测试

- `src/session/store.test.ts` 新增：周期投影与尾部合并、损坏投影回退、分叉用
  rewind 而非 snapshot、超限压缩且历史一致、可见历史超限抛 `TOO_LARGE`、10 万条
  消息加载上限。
- `src/session/index.test.ts` 新增：瞬时错误重试成功、持续瞬时错误 3 次后失败、
  非瞬时错误立即失败。
- `src/ui/components/SessionSaveWarning.test.tsx` 新增：成功时不渲染、显示失败
  原因、截断过长原因。
- 验证：`src/session` 16 个文件 207 例通过；相关 UI/守卫测试通过；Prettier 与
  ESLint 通过（本地 worktree 的 tsc 仅有因跨分支 core/dist 导致的旧权限
  checker 隐式 any，主分支合并后消除）。

## 未完成

- `store.ts` 仍未拆分。
- 真实磁盘满、只读 home、跨进程同时写的端到端故障用例仍以 mock 与租约单测覆盖。
