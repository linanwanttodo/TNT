# 权限审计时间范围过滤与来源列（2026-12-22）

补齐 `tnt audit` 的两处遗留缺口：按时间范围过滤，以及表格视图展示决定来源。

## 实现

- `core/permissions/auditLog.ts`：`readPermissionAudit` 新增 `since` / `until`（epoch 毫秒）选项，按 `Date.parse(entry.timestamp)` 做闭区间过滤；时间范围生效时跳过时间戳无法解析的行。
- `extensions/cli/src/commands/auditCli.ts` 与 `audit.ts`：注册 `--since <time>` / `--until <time>`，接受 `Date.parse` 可解析的日期时间字符串并传给核心读取器；非法值通过 `audit.invalidTime` 报错抛出，由 `runCli` 统一打印并退出 1。
- `extensions/cli/src/i18n/index.ts`：中英文 `audit.header` 增加 Source / 来源列，并新增 `audit.invalidTime` 文案。
- `audit.ts` 的 `formatEntry` 在会话与调用之间增加来源列，缺失 `source` 的旧记录显示 `manual`；JSON 输出保持原始条目不变。
- 文档：`extensions/cli/README.md`、spec/permissions.md 补充新参数与来源列说明。

## 测试与验证

- `core/permissions/auditLog.vitest.ts` 新增 2 例：闭区间与单侧边界、不可解析时间戳跳过。
- `extensions/cli/src/commands/audit.test.ts` 新增 3 例：来源列与旧记录 `manual` 回退、`--since`/`--until` 闭区间且 JSON 不变、非法时间值报错。
- 核心 `npx vitest run permissions/auditLog.vitest.ts` 9 例通过；CLI 针对性及守卫测试通过；`npx tsc --noEmit`、ESLint、Prettier 检查通过。
