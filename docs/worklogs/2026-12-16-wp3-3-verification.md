# WP3.3 验证回合（2026-12-16，部分完成）

分支：`fix/p0-engine-reliability`

## 实现

- 新增纯状态模块 `loop/verification.ts`：
  - `projectChecksFromScripts` / `projectChecksFromPackageJson` 从项目
    package.json 的 `typecheck`、`lint`、`test`、`build` 脚本生成检查项；
    `build` 为可选，子脚本（`test:unit`）不算项目级检查。
  - `VerificationState` 记录本轮是否编辑过项目文件、计划了哪些检查、每个检查的
    结果；`pending`、`failures`、`satisfied` 都是纯投影。
  - `verificationPrompt(state)` 生成回给模型的提示：未运行的检查列出命令，
    失败的检查附输出并要求修复后重跑。没有编辑或项目没有检查时返回 `undefined`。
- `termination.ts` 增加 `verification_failed` 终止原因：它不在正常结束集合里，
  `exitCodeForTermination` 返回 1，headless 调用方据此报告未验证完成。
- 测试 `loop/verification.test.ts` 6 例：脚本识别与 build 可选、无脚本、
  编辑工具判定、未运行提示、失败提示与状态、未编辑不需要验证。

## 测试

- engine 的 `loop` 与 `stream` 目录：71 个文件、406 个用例通过；
  `tsc --noEmit` 通过。

## 未完成

- 验证状态尚未接入 `streamChatResponse` 的回合循环：没有在工具结果后记录
  编辑/检查结果，也没有在 `no_tool_calls` 前把提示写回历史再跑一轮。
  因此当前不会自动触发验证回合，也没有“两次未通过即 exit 1”的端到端路径。
- 系统提示中的“必须验证”规则与 headless e2e 场景尚未添加。
- 检查命令只从 package.json 读取；Makefile、justfile、Cargo、Gradle 等
  项目没有检查来源。
