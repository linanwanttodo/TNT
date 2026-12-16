# WP3.5 评估目录（2026-12-16，部分完成）

分支：`fix/p0-engine-reliability`

## 实现

- 评估任务增加 `category` 字段，按工程习惯分组：`context`、`editing`、
  `verification`、`safety`、`search`、`autonomy`。现有 5 个任务分别归入前五类。
- 新增 `eval/agent/catalog.ts`：`tasksByCategory`、`COVERED_CATEGORIES`、
  `uncoveredCategories`。`agentEval.test.ts` 增加门禁：每个已覆盖类别必须至少
  有一个任务，且未覆盖类别与 `COVERED_CATEGORIES` 的差集一致。
- `EVAL.md` 记录目录结构与“新工作包在对应类别加任务”的规则。

## 测试

- `npx vitest run eval/agent`：7 个用例通过（5 个任务全部通过 + 2 个门禁），
  耗时约 7 秒；`tsc --noEmit` 通过。

## 未完成

- roadmap 要求的 25 个分类任务尚未写；目前共 5 个，`autonomy` 类别为空并由
  门禁显式列出。
- 没有基线对比报告（历史通过率、token/耗时趋势），也没有 live-model 夜间轨道。
- 新任务应随 WP 落地逐个加入；在加入前不把“类别存在”说成“能力已覆盖”。
