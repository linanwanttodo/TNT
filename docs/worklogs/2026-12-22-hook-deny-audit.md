# Hook 拒绝写入权限审计（2026-12-22）

`PermissionRequest` hook 的 deny 与 exit 2 阻断此前只返回 policy 拒绝，没有留下审计记录；`source: "hook"` 字段已存在但未使用。这一轮补齐该路径。

## 实现

- `extensions/cli/src/stream/permissionFlow.ts`：
  - `PermissionRequest` hook 返回 `behavior: "deny"` 时，记录 `decision: "denied"`、`source: "hook"`、当前模式、hook 给出的 message（缺失时使用 `blockReason`）与调用参数。
  - hook 以 exit 2 等方式 `blocked: true` 且没有 decision 时同样记录 `source: "hook"`，保留 `blockReason` 作为原因。
  - 拒绝结果在原因存在时把原因带回 `message`，原有 `approved`/`denialReason` 契约保持不变。

## 测试与验证

- 新增 `src/stream/permissionFlow.hookAudit.test.ts` 2 例：PermissionRequest deny、无 decision 的 blocked hook 均写入审计并带来源与原因。
- 关联测试 4 个文件 14 例通过：`permissionFlow.hookAudit.test.ts`、`permissionFlow.audit.test.ts`、`streamChatResponse.sessionApproval.test.ts`、`permissionFlow.updatedInput.test.ts`。
- 改动文件 Prettier、ESLint 与 `tsc --noEmit` 通过。
