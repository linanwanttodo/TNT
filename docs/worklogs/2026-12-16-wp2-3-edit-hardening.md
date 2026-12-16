# WP2.3 编辑引擎加固（2026-12-16）

分支：`fix/p0-engine-reliability`

## 实现

- `tools/fileState.ts` 的 `FileStamp` 增加 `content hash`（SHA-256，4 MiB
  以上跳过）：`markFileAsSeen` 记录读取时的内容摘要，`changedSinceSeen`
  在 size、mtime、inode 全部相同的情况下仍能发现“等长、同时间戳”的外部改写。
  `sameStamp` 在两个摘要都存在时比较摘要。
- 已有的编辑冲突处理保持不变并补强：编辑在批准期间文件被外部改动时，
  `editRebase` 会把已批准的替换重放到当前内容；无法重放时抛出的
  `editRebaseFailed` 已包含当前上下文，模型可直接重发编辑，不丢用户修改。
- `tools/workspaceFiles.ts` 增加符号链接写守卫：写入路径若在 workspace 内而
  解析后落到 workspace 外（例如 workspace 内指向 `/tmp/secret` 的链接），
  拒绝写入并保留目标文件原内容。调用方显式给出的 workspace 外绝对路径仍然
  允许，行为与之前一致。
- transcript 与文件写入使用既有的 `writeFileAtomically`（临时文件 + rename），
  符号链接守卫加在原子写之前。
- 测试：`fileState.test.ts` 新增“等长同时间戳改写仍被发现”；
  `workspaceFiles.test.ts` 新增“经符号链接逃逸的出站写入被拒绝”。

## 测试

- engine 全量：426 个文件、3,661 个用例通过；`tsc --noEmit` 通过。
- 仅有的测试更新是 i18n 原始抛出文案台账（tools 16 → 17）。

## 未完成

- 编辑后的诊断闭环仍只调用 `scheduleFileRefresh`，没有等待 LSP 诊断并回传
  给模型；这需要在编辑工具与 LSP 服务之间增加一个诊断轮询端口。
- 大文件（>4 MiB）没有内容摘要，仍依赖 size/mtime/inode；这类文件的等长
  同时间戳改写无法发现。
- CRLF 保留由底层 `executeFindAndReplace` 负责，本次未新增覆盖用例。
