# WP2.6 MCP 与插件工具收敛（2026-12-16）

分支：`fix/p0-engine-reliability`

## 实现

- 权限检查改为使用“真正要执行的那个 Tool”：
  `checkToolPermission` 接受可选的 `tool` 与工具表，按
  `toolCall.tool -> 传入工具表 -> ALL_BUILT_IN_TOOLS` 的顺序解析。
  MCP 与插件工具不在内建表里，之前它们的 `evaluateToolCallPolicy`
  被静默跳过，只剩工具名规则；现在动态策略（例如 MCP 的 disabled）会生效。
- MCP 动态工具在 `tools/mcp.ts` 中已具备：`mcp__<server>__<tool>` 命名、
  同 sanitize 后重名的 `_2` 编号、`interruptible: "self"`（SDK 自己管理
  超时），以及统一的注册/权限入口。
- 复核既有实现并保留：MCP 连接失败会汇总为
  `MCP server errors: ...`；工具调用对瞬时错误重试一次；空闲回收后调用会
  重新连接；服务器按 `mcp__` 前缀进入同一权限规则表。
- 插件加载缓存已按 cache 根目录指纹失效（`invalidatePluginCache` 覆盖其他
  文件变更），本次不再重复实现。
- 测试：`permissions/typedRules.test.ts` 新增“内建表之外的工具有动态策略”。

## 测试

- engine 全量：429 个文件、3,677 个用例通过；`tsc --noEmit` 通过。
- CLI 全量：225 个文件、1,465 个用例通过（3 个跳过）。

## 未完成

- MCP stdio 服务器仍未统一经过沙箱 spawn 网关（WP2.4 只覆盖 shell）。
- MCP 的失败分类（未连接、超时、工具不存在、服务器错误）在文本上一致，但
  没有结构化错误码供上层区分。
- 插件“文件指纹”目前是缓存根目录集合的指纹，不是每个插件目录内容哈希；
  插件内部手工改动仍依赖 `invalidatePluginCache` 调用。
