# WP3.2 模型路由（2026-12-16）

分支：`fix/p0-engine-reliability`

## 实现

- `packages/config-yaml` 的模型角色枚举新增 `title` 与 `classify`，与已有的
  `summarize`/`subagent` 一起构成可按角色指定的低风险调用。
- 新增 `services/modelRouting.ts`：`resolveRoleModel(role, fallback)` 从
  `ModelService.findModelByRole` 取角色模型；未配置、服务未初始化、或角色模型
  就是调用方当前模型时原样返回 fallback，绝不因为路由失败而改变主循环。
- 接入三处：
  - 压缩摘要：`summarizeWithEngine` 改用统一解析（原实现内联了同样的逻辑）。
  - 会话标题：`titleSessionIfUntitled` 在描述器调用前按 `title` 角色路由。
  - Auto 模式分类器：`permissionFlow` 在调用 `classifyAutoAction` 前按
    `classify` 角色路由。路由放在 permissionFlow 而不是 `autoMode.ts`，因为
    后者被权限层导入，不能把整个 service 图拉进权限模块（否则出现
    `ToolPermissionService is not a constructor` 的循环导入）。
- 子任务继续使用既有的 `subagent` 角色解析（`ModelService.findModelByRole`）。

## 测试

- 新增 `services/modelRouting.test.ts` 4 例：角色模型与客户端、未配置回退、
  同模型不二次路由、服务未就绪回退。
- engine 全量：431 个文件、3,685 个用例通过；config-yaml 15 个文件、
  287 个用例通过（1 个跳过）；`tsc --noEmit` 通过。

## 未完成

- 没有按角色的用量/成本报表；路由后的 token 与成本仍只计入当前会话总计。
- 标题与分类器的调用仍由各 surface 传 llmApi/model 进入，尚未从
  `prepareTurn` 统一解析角色。
