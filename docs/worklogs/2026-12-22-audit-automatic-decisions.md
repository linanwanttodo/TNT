# 审计日志覆盖自动权限决定（2026-12-22）

此前权限审计只记录人工回答的 `approved` / `denied` / `timed_out`；自动模式分类器、策略排除与无头拒绝都没有留痕。这一轮扩展审计字段并在自动决策路径写入记录。

## 实现

- `core/permissions/auditLog.ts`：
  - 新增 `PermissionAuditSource = "manual" | "auto" | "policy" | "hook"`；`PermissionAuditEntry` 与 `recordPermissionDecision` 增加可选的 `source` 与 `reason` 字段；
  - `reason` 去空白并限制在 1000 字符内（超长追加 `... [truncated]`），与参数 4000 字符上限一致地避免记录膨胀。
- `core/permissions/permissionManager.ts`：人工审批与超时记录标记 `source: "manual"`。
- 新增 `extensions/cli/src/permissions/auditTrail.ts`：`recordAutomaticPermissionDecision` 使用与人工审批相同的会话 id 解析，记录自动决定的工具、参数、`source`、当前权限模式与可选原因。
- `extensions/cli/src/stream/permissionFlow.ts` 接入自动决策：
  - 自动模式分类器允许/拒绝分别记录 `source: "auto"`、`mode: "auto"`，拒绝时带分类器原因；若自动允许后规则重载或模式变化触发 stale policy 拒绝，则记录 `source: "policy"` 而不是误记为已允许；
  - 策略 `exclude`、无头模式下的 ask 拒绝、模式规则重载后的排除拒绝、hook 重写参数被规则排除，以及最终策略拒绝，都记录 `source: "policy"`；hook 拒绝路径保持既有行为不变。
- `extensions/cli/spec/permissions.md`：审计章节补充 `source`、模式、原因与自动决策范围。

## 测试与验证

- core：`npx vitest run permissions/auditLog.vitest.ts` 7 例通过，覆盖 `source`/`mode` 与超长 `reason` 截断。
- CLI 新增 `src/stream/permissionFlow.audit.test.ts`（3 例）：自动模式允许/拒绝两条记录、策略排除记录 `source: "policy"`、无头 ask 拒绝记录 `source: "policy"`。
- 权限流相关测试 7 个文件 22 例通过；`npx tsc --noEmit` 与 ESLint 通过。
- CLI 全量测试（`TNT_DISABLE_RTK=1 npx vitest run`）：712 个文件通过、3 个跳过；5627 个用例通过、5 个跳过。
- Prettier 检查通过。

## 边界

- 自动模式中的普通策略直接允许（例如只读工具）仍不写审计，避免每次 `Read` 都追加一条记录；审计关注需要人工或自动判断的路径。
- hook 自身的 `deny` 与 exit 2 阻断尚未写 `source: "hook"` 记录；`source` 字段已预留该取值。
- `tnt audit` 表格视图暂未新增 `source` 列，JSON 输出已包含新字段。
