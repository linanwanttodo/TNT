# 脚本化 eval 扩展：验证边界、新建模块与待办流程（2026-12-22）

在原有 7 个脚本化任务上新增 5 个确定性任务，把验证关口的边界、新文件写入和多步骤待办纳入基线；`autonomy` 分类首次有任务覆盖。

## 实现

- `extensions/cli/eval/agent/tasksExtended.ts` 新增五个任务（由 `tasks.ts` 导入并用 `...EXTENDED_TASKS` 展开，避免单个文件超过 500 行 lint 上限）：
  - `verify-skips-read-only`（verification）：项目声明了测试脚本，但回合只读文件不改文件，断言 2 次模型请求、不触发验证提示。
  - `verify-combined-checks`（verification）：`package.json` 同时声明 `typecheck` 与 `test`，一条 `npm run typecheck; npm test` 同时命中两项检查，断言 4 次请求、3 次工具调用后接受回答。
  - `verify-unrelated-command-ignored`（verification）：编辑后先执行不匹配任何声明的 `echo` 再作答，断言 6 次请求——说明无关命令没有结算待验证检查，随后真正运行 `npm run test` 才通过。
  - `create-module-and-wire-it`（editing）：`Write` 创建新文件，再读取现有文件并用两次 `Edit` 替换导入与调用，断言新文件内容、旧符号消失、原文件未受影响。
  - `todo-plan-and-fix`（autonomy）：`Todo` 添加计划、读取并修复函数、运行检查脚本、`Todo` 标记完成，断言 6 次请求、5 次工具调用与修复结果。
- `extensions/cli/eval/agent/catalog.ts`：`COVERED_CATEGORIES` 加入 `autonomy`，门禁现在要求六个分类全部有任务。
- `extensions/cli/eval/agent/EVAL.md`：任务表、验证契约说明、示例输出更新为 12 个任务、文件列表说明同步更新。

## 测试与验证

- `TNT_DISABLE_RTK=1 npx vitest run eval/agent`：12 个任务 / 14 个用例全部通过（加上五个新任务后重跑，17 秒）。
- 逐任务运行 `npx tsx eval/agent/runEval.ts --task <id>` 确认五个新任务各自通过。
- CLI 全量测试（`TNT_DISABLE_RTK=1 npx vitest run`）：709 个文件通过、3 个跳过；5627 个用例通过、5 个跳过。
- `npx tsc --noEmit`、改动文件 ESLint 与 Prettier 检查均通过。

## 边界

- 仍然是脚本化模型基线，不测量真实模型选择工具的质量；`WP3.5` 要求的 MCP、子代理、长上下文和真实模型夜间档尚未覆盖。
- 合并检查任务用 `;` 连接两条 `npm` 命令以兼容 Windows PowerShell；验证实现支持 `&&`/`;` 分段匹配在单元测试中覆盖。
