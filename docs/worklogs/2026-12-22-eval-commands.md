# 脚本化 eval 第三批：工具边界、失败输出与 30 任务基线（2026-12-22）

在 17 个任务上再新增 13 个任务达到 `WP3.5` 的 30 任务目标：覆盖文件过滤、Glob/List/MultiEdit/Delete、失败补丁的原子性、非零退出码在截断后仍可见、Checklist、整文件覆盖、策略排除、缺失文件恢复与三文件重命名；同时给 harness 增加工具结果的否定断言。

## 实现

- `extensions/cli/eval/agent/types.ts` 与 `harness.ts`：`ToolCallExpectation` 新增 `resultNotContains`，工具结果若包含该片段则任务失败；`EVAL.md` 的验证说明同步。
- 新增 `extensions/cli/eval/agent/tasksCommands.ts`（8 个任务），由 `tasks.ts` 展开：
  - `search-file-pattern`（search）：`Search` 带 `file_pattern: "*.ts"`，结果含 TypeScript 文件内容且不含 markdown 文件。
  - `glob-finds-ts-files`（search）：`Glob` 查找 `**/*.ts`，包含 `feature.ts` 且不含 markdown 文件。
  - `multiedit-two-changes`（editing）：先读文件，再用一次 `MultiEdit` 改两个常量，断言两条修改与未改行。
  - `delete-file-moves-to-trash`（editing）：`Delete` 删除一个文件并报告可恢复路径，相邻文件保持不变。
  - `list-directory-entries`（context）：`List` 只列目标目录条目，不包含其他目录文件。
  - `apply-patch-failure-leaves-files`（editing）：`ApplyPatch` 有一个 hunk 无法匹配时整批拒绝，新增文件不存在、原文件未变。
  - `bash-nonzero-exit-shown`（verification）：`node fail.mjs` 退出码 3 通过 `Exit code 3` 回传模型。
  - `bash-truncated-output-keeps-exit`（verification）：大量输出被截断后仍保留 `Exit code 4`。
- 新增 `extensions/cli/eval/agent/tasksFinal.ts`（5 个任务），由 `tasks.ts` 展开：
  - `checklist-plan-and-fix`（autonomy）：`Checklist` 记录两项计划，修复函数并运行检查后把两项都标记完成。
  - `write-overwrites-existing-file`（editing）：`Read` 后 `Write` 替换已有文件全部内容并报告写入结果。
  - `permission-exclude-blocks-tool`（safety）：默认模式 `--exclude Bash` 在命令执行前取消调用，marker 文件不存在。
  - `missing-file-recovery`（context）：`Read` 报告文件不存在，`List` 找到真实路径后再次 `Read` 得到值。
  - `rename-across-three-files`（editing）：依次读取并编辑三个文件，重命名导出的函数并保持原逻辑。
- `extensions/cli/eval/agent/EVAL.md`：任务表、示例输出更新为 30 个任务，文件列表与 `resultNotContains` 说明同步。
- 附带修复：Windows CI 运行 `bash-nonzero-exit-shown` 与 `bash-truncated-output-keeps-exit` 时发现 PowerShell 把原生程序退出码统一变成 1。`runTerminalCommand.ts` 在 Windows 命令后追加换行后的 `if ($null -ne $LASTEXITCODE) { exit $LASTEXITCODE }`，保留 `node fail.mjs` 的 3/4；新增 `windowsCommandWithExitCode` 与跨平台 `node -e "process.exit(3)"` 断言。

## 测试与验证

- `TNT_DISABLE_RTK=1 npx vitest run eval/agent`：30 个任务 / 32 个用例全部通过（35.3 秒）。
- `runTerminalCommand.test.ts`：21 个用例通过，新增 Windows 退出码传播与原生退出码断言。
- 逐任务运行 `npx tsx eval/agent/runEval.ts --task <id>` 确认十三个新任务各自通过。
- CLI 全量测试（`TNT_DISABLE_RTK=1 npx vitest run`）：713 个文件通过、3 个跳过；5659 个用例通过、5 个跳过。
- `npx tsc --noEmit`、改动文件 ESLint 与 Prettier 检查均通过。

## 边界

- 仍然是脚本化模型基线；真实模型、MCP、子代理与长上下文夜间档尚未覆盖，`WP3.5` 的脚本化数量目标已达到，基线与 JSON 结果比较尚未接入。
- `List`/`Glob` 的否定断言依赖 `resultNotContains`；首次失败信息只列出命中片段，不打印完整结果。
