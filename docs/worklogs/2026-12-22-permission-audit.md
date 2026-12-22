# 权限类型规则、审计日志与动态工具策略（2026-12-22）

移植并适配自 `0361073fb` 与 `4592e57ef`。

## 实现

- 规则语法新增三个类型前缀，`Tool(arg)` 保持原样：
  - `command:<glob>`：只作用于 `Bash`，沿用 `bashCommandMatches` 的片段与重定向
    安全判断；allow 覆盖所有片段，ask/exclude 命中任意片段。
  - `path:<glob>`：作用于带路径参数的工具（`filepath`/`file_path`/`path`/
    `dirpath` 与 `ApplyPatch` 补丁路径），沿用 `pathRuleMatches` 的 `..` 与
    符号链接解析；allow 要求覆盖补丁内所有路径，限制性规则命中任意路径。
  - `domain:<glob>`：作用于 `Fetch` 的 URL host 与 `WebSearch` 的 `domains`，
    大小写不敏感；allow 要求全部域名匹配，限制性规则命中任意一个。
  - 参数缺失时类型规则不匹配；`applyOverlayPolicies` 不再把带 `subject` 的
    `tool: "*"` 规则当作兜底通配符，GUI 禁用工具也会插在类型 allow 之前。
  - `searchIgnore` 把 `path:` exclude 规则转换为搜索忽略 glob。
- 新增 `core/permissions/auditLog.ts`：每次人工决定（批准/拒绝/超时）追加一行
  JSON 到 `<global>/audit/permissions.jsonl`，包含时间、会话、工具、决定、
  是否记住与调用参数（截断 4000 字符）；路径动态读取 `TNT_GLOBAL_DIR`，
  读取时跳过撕裂行并支持会话过滤与 limit。写失败只告警，不影响决定。
- `ToolPermissionManager` 支持注入会话 id 提供者并默认写入审计；
  CLI shim 延迟绑定会话单例，`PermissionEngine` 使用自身 `sessionId`。
- 新增 `tnt audit` 子命令：`--session [id]`、`--json`、`--limit <count>`，
  只读展示审计文件，中英文文案走 i18n，注册抽到 `commands/auditCli.ts`
  以保持启动图与 `index.ts` 行数约束。
- 动态策略：`ToolCallRequest` 可携带实际 `tool` 对象，checker 优先使用它
  （MCP/插件工具不在内置 catalog 中），CLI 工具列表探测也传入工具对象。
- 文档：`spec/permissions.md` 增加 Typed rules 与 Audit trail，README 与
  AGENTS.md 列出 `tnt audit`。

## 测试与验证

- core 新增 `typedRules.vitest.ts`（7 例）、`auditLog.vitest.ts`（6 例）；
  `core/permissions` 全量 3 个文件 303 例通过；`tsc --noEmit` 通过。
- CLI 新增 `commands/audit.test.ts`（4 例）、`permissions/typedRules.test.ts`
  （3 例）、`permissions/cliAuditTrail.test.ts`（1 例，验证 CLI 单例把决定写进
  当前会话）；权限与 stream 流相关 39 个文件 395 例通过；README、i18n、
  outputCopy、permissionsDoc、architecture、startupGraph 守卫测试通过；
  `tsc --noEmit`、Prettier 与 ESLint 通过。
- 实际构建 `extensions/cli` 后运行 `node dist/tnt.js audit --json`、
  `--session <id> --limit 5`、空目录与 `--help`，确认 JSON/表格/中文提示与
  子命令注册符合预期。

## 未完成

- 审计只覆盖人工审批与超时；自动模式分类器与策略自动拒绝尚未写入。
- `tnt audit` 没有分页与时间范围过滤，只支持会话与 limit。
