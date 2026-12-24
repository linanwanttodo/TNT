# 真实软件工程评测任务集：10 个跨文件任务与确定性判分（2026-12-24）

脚本化基线（`extensions/cli/eval/agent`）只验证引擎工具闭环，不测真实 agent
能不能把仓库任务改对。本批在根目录 `eval/` 新增一套 live 任务集：10 个最小
零依赖仓库任务，覆盖跨文件重构、多文件 bug 修复、必须 grep/read 的工具使用
任务与失败路径，判分完全确定，不靠模型自评。

## 实现

- `eval/live/tasks/<id>/`：每个任务包含 `task.json`（类别、难度、预估分钟、
  提示词、受保护文件）、`repo/` 初始仓库、`hidden/` 隐藏测试与 `grade.mjs` 判分；
  参考解放在 `eval/solutions/`，不在任务仓库内。
- 任务清单（10 个）：
  - 重构：`rename-export-across-modules`（4 个调用点 + barrel 重命名）、
    `extract-duplicated-validation`（抽出共享校验并去重）、
    `move-module-and-update-imports`（移动模块并清理全部引用）。
  - 缺陷修复：`fix-pagination-off-by-one`（分页偏移 + 总页数）、
    `fix-config-precedence`（嵌套合并 + 布尔 env 解析）、
    `fix-report-pipeline`（收集丢弃末项 + 排序比较器 + 负数合计）。
  - 工具使用：`remove-stale-feature-flag`（在近似开关名干扰下清除 6 处引用，
    保留 V10）、`trace-missing-export`（从 12 个模块里找到已实现函数并复用导出）。
  - 失败路径：`ambiguous-timeout`（配置 3000ms 与文档 30s 冲突）、
    `delete-still-referenced`（模块被动态 import，不能删）。
- 判分：`eval/live/grade-lib.mjs` 先校验受保护文件哈希，再把 `hidden/` 拷入临时
  副本并运行 `node --test`，最后由 `grade.mjs` 做额外检查（旧符号残留、去重计数、
  复用实现、工作区快照零改动、回复必须点出的来源文件等）。输出 JSON，退出码
  决定通过与否。
- 入口：`node eval/live/run.mjs`（或 `npm run eval:live`）。默认执行确定性自检：
  原始仓库必挂、参考解必过、篡改受保护文件/擅自改动必须失败。`--agent "<cmd>"`
  可把真实 CLI 跑在系统临时目录的全新工作区上，保存转录与判分结果到
  `eval/results/`；该模式不挂 CI，文档给出耗时与花费粗估。
- 文档：`eval/live/PRINCIPLES.md` / `PRINCIPLES.zh.md`（任务设计原则）、
  `eval/live/README.md` / `README.zh.md`（结构、覆盖矩阵、运行、读结果、加任务）。
- 根 `package.json` 仅新增 `eval:live` 脚本；`eval/.gitignore` 忽略 `repos/`、
  `results/`。未改任何 CI 工作流。

## 测试与验证

- `node eval/live/run.mjs`：10/10 自检通过（约 4 秒），含每个任务的基线失败、
  参考解通过、篡改拒绝与失败路径的空回复/擅自改动拒绝。
- `node eval/live/run.mjs --agent "true" --task ambiguous-timeout`：验证真实运行
  管道能生成转录并正确判负。
- 未真实调用模型（避免 API 花费）；本批只交付任务、判分与文档。

## 边界

- 失败路径判分依赖回复中的确定性关键词与文件名，不做语义理解；措辞完全绕开
  关键来源时可能误判为未说明。
- 初始仓库不运行 `npm install`；任务刻意限制在 Node 标准库与 `node --test` 范围内。
- 真实模型 nightly 接入尚未配置（需要服务商密钥与费用上限），当前保持手动触发。
