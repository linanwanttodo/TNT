# Agent 行为基线（2026-12-16）

分支：`fix/p0-engine-reliability`
目标：给 agent 主循环一条可重复、可判定的回归基线，先覆盖工程动作，不依赖真实模型。

## 基线设计

位置：`extensions/cli/eval/agent/`。和 retrieval benchmark 一样跑在单测套件里，守卫文件是 `agentEval.test.ts`（`npm run test:eval`）；任务需要启动构建后的 CLI，所以唯一前置是 `npm run build`。

- 模型是**脚本**：`scriptedLlm.ts` 按固定顺序播放 assistant 回合（文本或工具调用），会话标题的非流式请求单独应答，不消耗脚本回合。
- 任务只认可观察证据：工具结果是否真的回传给模型、磁盘文件是否符合预期、CLI 的 stdout/stderr 与退出码。脚本本身不能把断言改绿。
- 每个任务独立 temp HOME、独立端口、独立 fixture；执行轮数被固定，提前停或继续空转都会失败。

## 五个任务

| id                  | 验证的工程动作                                       |
| ------------------- | ---------------------------------------------------- |
| `read-and-answer`   | Read 的结果进入模型，回答使用文件里的值              |
| `multi-file-edit`   | 先读后改、两个文件、`replace_all`、最终文件内容      |
| `run-tests-and-fix` | 失败命令、读到失败结果、修复、再次运行通过           |
| `permission-denied` | 已授权的工具仍拒绝破坏性调用；文件未变；进程非零退出 |
| `find-and-fix`      | Search 找到唯一持有 token 的文件，只改那一个         |

证据读取在 `harness.ts`：`collectSentCalls` 从后续请求的 assistant 消息取出工具参数，`collectResults` 按 `tool_call_id` 取结果，`checkFiles` 读磁盘，`checkOutput` 读输出与退出码。任务定义集中在 `tasks.ts`。

## 基线发现的缺陷：headless 拒绝静默成功

写 `permission-denied` 时发现：headless 运行中如果一个工具调用被拒绝（例如已 `--allow Bash`，但命令是 `git reset --hard`，策略把它收回为 ask），`handleToolCalls` 直接结束回合并返回已有文本。脚本回合只有工具调用、没有文本，于是：

- stdout 为空；
- 退出码 0；
- 被拒绝的原因只留在已经不会回传的工具历史里。

自动化读退出码会把"什么都没做"当成成功。修复：

- `handleToolCalls` 返回 `{ stop, rejectionMessage }`；headless 拒绝时把 canceled 结果的原因带出回合。
- `streamChatResponse` 在新终止原因 `tool_refused` 下结束；没有模型文本时，把"Tool call refused: ..."作为最终回答。
- `termination.ts` 增加 `tool_refused`（非正常结束，退出码 1），`spec/tty-less-support.md` 的终止表同步。
- 新增单测：headless 拒绝时返回原因；终止映射测试覆盖新原因。
- `permission-denied` 任务固定这条契约：1 个模型回合、stdout 含拒绝原因、退出码 1、fixture 文件未变。

## 验证

- `npx vitest run`：包含 `eval/agent` 守卫的 6 个用例（5 个任务 + id 唯一性守卫），全量结果见最终验证记录。
- `npm run test:e2e`：不包含 `eval/agent`，e2e 配置只跑 `e2e/**` 与 `src/**/*.e2e.test.ts`。
- `npm run test:eval`：6 个用例通过。
- `npx tsx eval/agent/runEval.ts`：5/5 通过，单任务约 3 秒。
- `npx tsc --noEmit`、Prettier、`git diff --check` 通过。

## 怎么用

```bash
npm run build
npm run test:eval
npx tsx eval/agent/runEval.ts --task find-and-fix
npx tsx eval/agent/runEval.ts --json
```

`npm run test:eval` 只跑 `eval/agent`；全量 `npx vitest run` 也会带上它，所以先构建再跑单测。

## 未做

- live model 轨道：脚本证明引擎能承载动作，不证明模型会选对动作。后续可在同一 harness 上接真实模型，单独设定下限。
- 长任务、多文件重构、后台命令与瞬时故障恢复。
- 独立复核的 workflow（eval、engine、docs 三个 reviewer）运行 20 分钟未返回，已停止；现有证据是全量单测、全量 e2e、真实 CLI 基线与自检。
- 本次改动尚未提交。
