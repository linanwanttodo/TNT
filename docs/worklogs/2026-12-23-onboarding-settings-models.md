# 设置里的模型不再触发重复引导（2026-12-23）

## 问题

已经完成引导的安装，如果模型只配置在统一设置（`settings.json`）里，下次启动仍会再次进入引导流程，要求重新配置服务商。引导是否跳过由 `checkHasAcceptableModel` 决定，而它只检查 `config.yaml` 文档里是否声明了模型，看不到设置里的模型表；运行时加载器其实会把设置模型合并进 `modelsByRole`，两边对“有没有可用模型”的判断不一致。

## 修复

- `extensions/cli/src/config/providerSetup.ts`：`checkHasAcceptableModel` 先按原逻辑检查 YAML 是否声明模型（拆为 `declaresYamlModel`）；若没有声明且路径等于默认配置路径（`defaultConfigPath()`），再检查统一设置里是否有 `provider` 与 `model` 都非空的条目（`settingsDeclareChatModel`）。显式 `--config` 文件不合并设置，因此那条路径仍只看文件本身。读取设置失败时按没有模型处理，保持原来的安全回退。
- `extensions/cli/spec/onboarding.md`：补充跳过引导的判定依据，说明设置模型与默认配置的关系，以及 `--config` 只看指定文件。

## 测试与验证

- `extensions/cli/src/startup/onboarding.test.ts` 新增 2 例：只有设置模型时 `checkHasAcceptableModel` 返回真，不再进入引导；设置条目缺少 `model` 时仍返回假并照常进入引导。
- 撤掉源码修改时，第一例失败（`expected false to be true`）；恢复后定向测试 44 例通过，`tsc --noEmit`、ESLint、Prettier 通过。
- 全量 CLI 测试 726 例通过；仅 `eval/agent/agentEval.test.ts` 因需要先构建产物而失败，属于环境项。

## 边界

- 只处理默认配置路径与统一设置的组合；显式 `--config` 仍只认该文件里的模型。
- 没有改变引导标记文件的读写逻辑，只修正“已有模型却仍进入引导”的判定。
