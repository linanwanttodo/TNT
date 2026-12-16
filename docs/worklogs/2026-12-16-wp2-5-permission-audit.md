# WP2.5 权限规则与审计（2026-12-16）

分支：`fix/p0-engine-reliability`

## 实现

- 规则语法新增三个类型前缀，`Tool(arg)` 保持原样：
  - `command:<glob>`：作用于 `Bash` 的完整命令行；
  - `path:<glob>`：作用于所有带路径参数的文件工具（Read/Write/Edit/
    MultiEdit/ApplyPatch/Delete/NotebookEdit/List 等）；
  - `domain:<glob>`：作用于 `Fetch` 的 URL host 与 `WebSearch` 的 `domains`。
    类型规则写成 `tool: "*"` 加 `subject`/`subjectPattern`，由
    `permissionChecker` 在工具名与参数匹配之外单独判断；参数缺失时不匹配。
- 新增 `permissions/auditLog.ts`：每次人工决定（approve/reject/超时）追加一行
  JSON 到 `<global>/audit/permissions.jsonl`，包含时间、会话、工具、决定、
  是否记住、调用参数（截断 4000 字符）。写失败只记 warn，不影响已经给出的
  决定。`readPermissionAudit` 跳过撕裂行并可按会话过滤。
- `ToolPermissionManager` 的 `approveRequest`、`rejectRequest` 与超时路径都写入
  审计；超时记为 `timed_out`。
- 新增 `tnt audit` 子命令：`--session [id]`、`--json`、`--limit <count>`，
  只读展示审计文件；中文/英文文案走 i18n。
- 文档：`extensions/cli/spec/permissions.md` 增加 Typed rules 与 Audit trail
  两节；README 与 AGENTS.md 列出 `tnt audit`。

## 测试

- engine：`permissions/typedRules.test.ts` 4 例（解析、command/path/domain
  匹配与不匹配、旧 `Tool(arg)` 回归）；`permissions/auditLog.test.ts` 4 例
  （批准、拒绝、超时、按会话过滤）。
- CLI：`commands/audit.test.ts` 3 例（JSON、会话过滤与 limit、空表与表格）。
- engine 全量：429 个文件、3,676 个用例通过；CLI 全量：225 个文件、
  1,465 个用例通过（3 个跳过）；`tsc --noEmit` 通过。

## 未完成

- 规则优先级仍按列表顺序“第一条匹配获胜”；类型规则与工具规则的显式优先级
  没有单独的可视化或诊断命令。
- 审计只覆盖人工审批；自动模式分类器、只读策略拒绝等“系统决定”尚未写入。
- `tnt audit` 没有分页/时间范围过滤，只支持 limit 与会话。
