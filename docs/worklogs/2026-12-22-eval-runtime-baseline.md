# 评测运行时基线（2026-12-22）

代理评测套件此前只有"每个任务是否通过"这一条地板；任务多花一轮模型请求、或改用另一组工具，都不会让任何检查变红，只会让报告里的数字变化，而报告没有人在看。

## 实现

- `extensions/cli/eval/agent/runtimeBaseline.ts`：
  - `RuntimeBaseline` 记录每个任务的一次通过结果：通过与否、消耗的模型轮数、驱动的工具序列。
  - `compareRuntimeBaseline()` 比对记录与新一次运行：曾经通过而现在失败记为 `regressed`，轮数或工具变化记为 `changed`，新增或缺失的任务分别记为 `added` 与 `removed`。
  - `loadRuntimeBaseline()` 读取记录文件，`formatRuntimeDiff()` 给出可读差异。
- `extensions/cli/eval/agent/runtime-baseline.json`：当前 30 个任务的记录基线。
- `extensions/cli/eval/agent/agentEval.test.ts`：新增一条守卫，比较本次运行与记录基线，差异时给出逐任务说明。
- `extensions/cli/eval/agent/runEval.ts`：新增 `--baseline`，在报告之后打印差异并在有差异时以非零码退出。
- `extensions/cli/eval/agent/writeRuntimeBaseline.ts`：在有意变更后重写基线。

## 测试与验证

- `eval/agent/runtimeBaseline.test.ts` 6 例：基线形状、记录文件覆盖全部任务、回归、轮数变化、工具变化、任务增删。
- `eval/agent` 全量：2 个文件、40 个用例通过（30 个任务全部通过，基线守卫通过）。
- `npx tsx eval/agent/runEval.ts --baseline`：30/30 通过，无差异，退出码 0。
- 改动文件 Prettier、ESLint 与 `tsc --noEmit` 通过。

## 边界

- 基线只记录脚本化模型的运行；真实模型的轨迹不在此比较范围内。
- 记录的是轮数与工具序列，不含耗时，因此机器快慢不影响结果。
- 平台的差异（例如某任务只在 Windows 上换了工具路径）会以差异形式出现，需要在重写基线时确认。
