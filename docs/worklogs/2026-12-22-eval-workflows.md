# 脚本化 eval 第二批：编辑恢复、补丁、分节读取与后台作业（2026-12-22）

在 12 个脚本任务上再补 5 个确定性任务，覆盖失败编辑后的恢复、多文件补丁、按行读取、后台作业列举和显式允许的安全命令。

## 实现

- 新增 `extensions/cli/eval/agent/tasksWorkflows.ts`，由 `tasks.ts` 导入并展开：
  - `edit-rejects-stale-old-string`（editing）：第一次 `Edit` 使用不存在的 `old_string`，错误结果回到模型后重新 `Read` 并用正确的 `old_string` 重试；断言 4 次工具调用、5 轮模型请求与最终文件。
  - `apply-patch-multiple-files`（editing）：单个 `ApplyPatch` 同时添加、更新两个文件并删除一个文件；断言新文件内容、两个文件的修改与删除文件不存在。
  - `read-file-section`（context）：对 80 行文件用 `start_line`/`end_line` 读取第 40–50 行并回答第 45 行的值。
  - `background-job-listing`（autonomy）：`Bash` 以 `run_in_background: true` 启动 `node slow.mjs`，再用无参数 `CheckBackgroundJob` 列出会话作业。
  - `permission-allow-safe-command`（safety）：默认权限模式下 `--allow Bash` 允许 `echo ALLOWED_COMMAND_RAN` 直接执行，不进入审批取消路径。
- `extensions/cli/eval/agent/EVAL.md`：任务表、示例输出更新为 17 个任务，文件列表补充 `tasksWorkflows.ts`。

## 测试与验证

- `TNT_DISABLE_RTK=1 npx vitest run eval/agent`：17 个任务 / 19 个用例全部通过（20.9 秒）。
- 逐任务运行 `npx tsx eval/agent/runEval.ts --task <id>` 确认五个新任务各自通过。
- CLI 全量测试（`TNT_DISABLE_RTK=1 npx vitest run`）：709 个文件通过、3 个跳过；5632 个用例通过、5 个跳过。
- `npx tsc --noEmit`、改动文件 ESLint 与 Prettier 检查均通过。

## 边界

- `permission-allow-safe-command` 使用 `echo` 而不是 `node check.mjs`：`node` 属于 `DANGEROUS_ALLOW_PREFIXES`，即使规则精确到完整命令也会被收窄为询问，破坏性命令与解释器可执行代码的审批边界仍由既有单测覆盖。
- 后台作业任务只验证启动与列举；使用动态 job id 轮询输出需要 harness 支持占位符替换，尚未加入。
