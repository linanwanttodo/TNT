# WP3.2 模型路由（2026-12-16）

移植自 `72a19f2c7`（原分支 `fix/p0-engine-reliability`）。

## 实现

- `packages/config-yaml` 的模型角色枚举新增 `title` 与 `classify`，与已有的
  `summarize`/`subagent` 一起构成可按角色指定的低风险调用；core 的
  `modelsByRole`/`selectedModelByRole` 映射同步补齐这两个键。
- 新增 `extensions/cli/src/services/modelRouting.ts`：
  `resolveRoleModel(role, fallback, getModelState)` 从
  `ModelService.findModelByRole` 取角色模型；未配置、服务未初始化、或角色模型
  就是调用方当前模型时原样返回 fallback，绝不因为路由失败而改变主循环。
  原提交在路由模块内直接读 `engineServices()`；本仓库的架构约束不允许
  `services` 反向依赖 `engine`，因此由调用方传入状态读取函数。
- 接入三处：
  - 压缩摘要：`summarizeWithEngine` 改用统一解析（原实现内联了同样的逻辑）。
  - 会话标题：`generateSessionTitle`（TUI）、`handleTitleGeneration`（headless）
    与 `titleServeSessionIfUntitled`（serve）在描述器调用前按 `title` 角色路由。
  - Auto 模式分类器：`permissionFlow.autoMode` 在调用 `classifyAutoAction` 前按
    `classify` 角色路由；core 的分类器实现保持不变。路由放在 permissionFlow
    而不是 `autoMode.ts`，避免权限层把服务图拉进来。
- 子任务继续使用既有的 `subagent` 角色解析（`ModelService.findModelByRole`）。

## 测试

- 新增 `services/modelRouting.test.ts` 5 例：角色模型与客户端、未配置回退、
  同模型不二次路由、服务未就绪回退、读取状态失败回退。
- `packages/config-yaml` 的 schema 测试覆盖 `title`/`classify` 角色解析。
- CLI 定向测试：modelRouting、summarizeWithEngine、autoModeApproval、
  serve.helpers、permissions/autoMode、architecture、boundaries 全部通过；
  `tsc --noEmit`（extensions/cli 与 core）通过。

## 未完成

- 没有按角色的用量/成本报表；路由后的 token 与成本仍只计入当前会话总计。
- 标题与分类器的调用仍由各 surface 传 llmApi/model 进入，尚未从
  `prepareTurn` 统一解析角色。
