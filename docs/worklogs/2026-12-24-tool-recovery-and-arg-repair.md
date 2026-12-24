# 工具错误即恢复指令 + 参数规范化层（2026-12-24）

借鉴 Cline 的 tool error message 写法：所有返回给模型的工具错误写成
`Error: 哪里错了` / `Why: 原因` / `Next step: 下一步怎么做`，并在 schema
校验前统一吸收模型常见的参数形状变体，减少原地打转的失败轮次。

## 实现

- 恢复指令：补充 `core/tools/toolOutput.ts` 的 `formatToolError` 覆盖到剩余工具：
  - `Write`（preprocess 类型错误、写入失败）
  - `Delete`（缺 filepath、越出工作区、删除工作区根、目标不存在、目录需
    recursive、拒绝 `.git`）
  - `List`（目录不存在、不是目录、列举失败）
  - `NotebookEdit`（cell id/index 找不到或越界、缺 new_source、cell_type、
    edit_mode、非 JSON notebook、无 cells）
  - `Fetch`、`ViewDiff`、`AstSearch`、`Todo`
  - 语言服务器与图工具：`Definition`、`CallHierarchy`、`Hover`、
    `DocumentSymbol`、`Diagnostics`、`References`、`ImportGraph`
  - 旧定义工具的实现：`readFile`、`readFileRange`、`createNewFile`、
    `viewSubdirectory`、`lsTool`、`requestRule`、`readSkill`、`readFileLimit`
- schema 参数规范化（`core/tools/inputRepair.ts`）：
  - 扩展已知别名表：`dirpath`、`file_pattern`、`head_limit`、`content`/
    `contents`、`line`/`character` 等，并加入 `old_str`/`new_str`、`filePath`
    等变体；
  - 通用 camelCase / snake_case / 分隔符差异的键名归一（在已声明字段命中唯一
    匹配时）；
  - 标量字段收到单元素数组时解包，数字/布尔等标量写入 string 字段时转文本，
    非 path 文本字段收到对象时序列化为 JSON；
  - 布尔兼容 `0`/`1` 与 `"0"`/`"1"`。
- 校验错误 `core/tools/validateArgs.ts` 末尾增加 `Next step:` 行，引导模型一次
  修正全部字段后重试。
- 测试：新增 `core/tools/toolRecovery.vitest.ts`，覆盖 Read/Edit/Write/Delete/
  List/Glob/Search/MultiEdit 收到错形状参数仍能通过规范化+校验，演示工具用
  规范化后的参数真实执行，以及无法修复时错误包含下一步提示。测试只使用
  临时目录，不触碰真实 `~/.tnt`。
- 文档：`docs/cli/architecture.mdx` 增加 Tool arguments and recovery errors
  小节。

## 验证

- `cd core && npx tsc --noEmit`
- `cd core && npx vitest run tools/toolRecovery.vitest.ts` 等针对性用例
- 现有工具与 parseArgs/toolOutput 测试保持通过
