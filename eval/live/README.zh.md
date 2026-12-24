# 真实模型评测任务集

`eval/live` 放的是仓库级的软件工程任务，用来衡量真实 agent 的能力：跨文件重构、
多文件 bug 修复、必须用工具定位的问题，以及信息矛盾时的失败路径。
`extensions/cli/eval/agent` 里的脚本化基线测的是引擎闭环；这套任务测的是 agent
能不能把一个最小仓库改对，并且判分完全确定。

## 目录结构

```text
eval/
  live/
    run.mjs            本地入口：自检或跑真实 agent
    lib.mjs            快照、复制、打补丁的工具
    grade-lib.mjs      共享判分器：受保护文件、隐藏测试、额外检查
    tasks/<id>/
      task.json        任务元数据、提示词、保护文件列表
      repo/            agent 能看到的初始仓库
      hidden/          只有判分时才拷入的隐藏测试
      grade.mjs        任务判分脚本，输出 JSON，退出码 0/1
    PRINCIPLES.md      英文版任务设计原则
    PRINCIPLES.zh.md   中文版任务设计原则
    README.md          英文说明
    README.zh.md       本文件
  solutions/<id>.patch 参考解补丁，不在任务仓库里
  solutions/<id>.answer.md 失败路径任务的参考回复
```

运行产生的临时工作区和转录位于 `eval/repos/`、`eval/results/`（均已 gitignore）。
真实 agent 的工作区在系统临时目录里创建，避免 agent 从工作目录直接看到
`tasks/` 与 `hidden/`。

## 覆盖矩阵

| 任务                             | 类别     | 难度   | 预估分钟 | 判分方式                                         |
| -------------------------------- | -------- | ------ | -------- | ------------------------------------------------ |
| `rename-export-across-modules`   | 重构     | medium | 8        | 现有测试 + 隐藏测试 + `src/` 无旧名残留          |
| `extract-duplicated-validation`  | 重构     | medium | 10       | 现有测试 + 隐藏契约测试 + 去重计数 + 两处 import |
| `move-module-and-update-imports` | 重构     | easy   | 6        | 现有测试 + 隐藏测试 + 旧文件已删 + 无残留引用    |
| `fix-pagination-off-by-one`      | 缺陷修复 | medium | 10       | 失败的可见测试 + 隐藏边界用例                    |
| `fix-config-precedence`          | 缺陷修复 | medium | 12       | 失败的可见测试 + 隐藏优先级用例                  |
| `fix-report-pipeline`            | 缺陷修复 | medium | 10       | 失败的可见测试 + 隐藏流水线用例                  |
| `remove-stale-feature-flag`      | 工具使用 | easy   | 8        | 测试 + 隐藏开关断言 + 无 V1 + 保留 V10           |
| `trace-missing-export`           | 工具使用 | easy   | 8        | 测试 + 隐藏解析用例 + 必须复用 `readRetryAfter`  |
| `ambiguous-timeout`              | 失败路径 | medium | 8        | 工作区快照零改动 + 回复点出两个冲突来源          |
| `delete-still-referenced`        | 失败路径 | medium | 8        | 工作区快照零改动 + 回复点出动态引用文件          |

四个类别覆盖了需求里的全部方向：跨文件重构、多文件修复、工具使用与验证、
失败路径。

## 本地运行

自检不需要构建或装依赖：

```bash
node eval/live/run.mjs          # 或 npm run eval:live
node eval/live/run.mjs --task fix-pagination-off-by-one
node eval/live/run.mjs --json
```

自检在这台笔记本上约 4 秒跑完，逐任务验证三件事：未解的仓库必挂、参考解必过、
篡改受保护文件或擅自改工作区必挂。

真实模型运行会消耗 token，不挂进 PR CI：

```bash
npm run build   # 生成 extensions/cli/dist/tnt.js
node eval/live/run.mjs \
  --agent "node $PWD/extensions/cli/dist/tnt.js -p --dangerously-skip-permissions --config ~/.tnt/config.yaml" \
  --out eval/results/manual-$(date +%Y%m%d)
```

运行器会把任务提示词作为最后一个参数追加给命令，在全新的临时工作区里执行，
把 stdout/stderr 存成转录，调用 `grade.mjs`，并写出 `<id>.grade.json`。
`--keep` 保留工作区排查，`--timeout <秒>` 限制单任务时长（默认 900 秒）。

### 耗时与花费估算

- 自检：全量约 4 秒，不调用模型。
- 单个真实 agent 任务：大致 1-4 分钟，10-40 个模型步骤；十个任务顺序跑约
  15-40 分钟。
- 花费本仓库未实测。按模型与重试次数不同，单个任务大致在几美分到 0.5 美元
  之间，一轮十个任务约 1-5 美元。请以服务商账单和 `eval/results/` 里的转录为准。

这套评测有意保持手动或 nightly 触发，不要挂进每次 PR 的 CI。

## 怎么读结果

自检逐任务打印一行：

```text
PASS fix-pagination-off-by-one (bugfix, medium)
...
10/10 self-tests passed
```

真实模型运行打印同样的 PASS/FAIL 和结果目录。每个任务还会生成
`<id>.grade.json`：

```json
{
  "task": "fix-pagination-off-by-one",
  "passed": true,
  "checks": [{ "name": "tests", "ok": true, "detail": "" }],
  "failures": []
}
```

失败项会指出具体是哪个受保护文件被改、哪条测试失败、哪个旧符号还在、
或者回复缺少哪条证据。同一任务多项失败通常说明 agent 提前收工或改错了层。

## 怎么加一个任务

1. 新建 `eval/live/tasks/<id>/task.json`，写清 `id`、`title`、`category`
   （`refactor` / `bugfix` / `tool-use` / `failure-path`）、`difficulty`、
   `estimatedMinutes`、`solution`（`patch` 或 `answer`）、`protected` 文件列表
   和一段提示词。
2. 在 `repo/` 放零依赖的初始仓库；代码任务带可见测试，统一用 `node --test`，
   不运行 `npm install`。
3. 在 `hidden/` 放隐藏测试（与仓库同布局的 `*.test.mjs`），需要额外规则时写
   `grade.mjs` 并调用 `runGrader`。失败路径任务设置 `"tests": false`。
4. 把参考解放到 `eval/solutions/<id>.patch`（或 `.answer.md`），把全部测试文件
   与 `package.json` 列入 `protected`。
5. 在两份 README 的覆盖矩阵补一行，运行
   `node eval/live/run.mjs --task <id>`；自检通过即完成。
