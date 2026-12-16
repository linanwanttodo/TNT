# 阶段 0 门禁与保存失败可见（2026-12-16）

分支：`fix/p0-engine-reliability`
范围：路线图 WP0.6、WP0.7、WP0.8。

## WP0.6 发布与依赖门禁

- `extensions/cli/build-meta.json` 从 git 跟踪中删除并加入 `.gitignore`，`git ls-files extensions/cli/build-meta.json` 为空。
- `.github/dependabot.yml` 增加 npm 生态，覆盖根目录、core、CLI、VS Code 扩展与全部 packages，周更并合并 minor/patch。
- `scripts/audit-deps.mjs` 对 `scripts/audit-allowlist.json` 中每个目录运行 `npm audit --json`；未列入白名单的 high/critical 失败，白名单按目录列出 advisory id。用假 npm 验证了干净、未豁免、已豁免、审计接口报错四种返回。本机 npm 镜像不提供审计接口，脚本会明确报错而不是假绿。
- `cli-pr-checks.yml` 新增 `dependency-audit` 任务并加入汇总门禁。
- `cli-release.yml` 新增 `verify` 任务（构建、lint、any 棘轮、单测），`assemble` 依赖它；打包步骤解包 tarball 后运行 `node dist/tnt.js --version` 并核对版本。
- `engine-checks.yml`：core 与带覆盖率脚本的 packages 运行 `test:coverage`，packages 增加 tsc（仅当存在 tsconfig 且有 src）与 lint；覆盖率下限写入各 `vitest.config.ts`。
- 覆盖率下限（按实测值留出余量）：core 30/75/55/30（语句/分支/函数/行），config-yaml 75/82/72/75，fetch 52/72/75/52，openai-adapters 44/68/44/44，terminal-security 90/88/95/90。四个 package 的 `test:coverage` 均实测通过。
- `.gitignore` 增加 `coverage/`。

## WP0.7 保存失败可见

- `src/session/saveStatus.ts`：保存失败状态（消息 + errno code）、订阅与清除。
- `src/session/index.ts`：`saveSession` 返回 `{ ok: true, skipped }` 或 `{ ok: false, error }`；失败记录状态，成功清除。
- TUI：`useSessionSaveFailure` 订阅状态，`SessionSaveWarning` 在 `ComposerFooter` 与 `BottomStatusBar` 显示 `Save failed: ...`（中文 `保存失败：...`）。
- headless：`chat.ts` 先保存再输出，失败时把提示并入输出并在结束时写 stderr、退出码 1；模型回答仍打印。
- 测试：`session/index.test.ts` 覆盖 no-session、empty、成功、ENOSPC、EACCES 与监听器/清除；`SessionSaveWarning.test.tsx` 覆盖无失败、显示原因、截断；`e2e/headless-save-failure.test.ts` 把 sessions 路径做成普通文件，断言 stdout 有回答、stderr 有 `Save failed: ...`、退出码 1。

## WP0.8 类型门禁棘轮

- `eslint.config.js` 删除 `@typescript-eslint/no-explicit-any: "off"` 覆盖，主规则保持 error；基线文件清单从 `eslint-any-baseline.json` 读取，仅对这些文件关闭。
- `scripts/any-ratchet.mjs`（`npm run lint:any`）以 error 规则统计全部非测试文件：新增 any 或超出基线失败，基线计数下降也失败并要求 `--update` 收紧；输出当前总数与基线。基线为 339 处、111 个文件。
- `cli-pr-checks.yml` 与 `cli-release.yml` 在 lint 后运行 `npm run lint:any`。
- 验证：向 `src/session/saveStatus.ts` 临时加入 `any` 后 eslint 报错、棘轮报新文件失败；移除后恢复 339/111。
- 顺手修复 lint 暴露的三处问题：`session/index.ts` import 顺序、`ProviderSetupScreen` 与 `toolExecution.ts` 函数复杂度（拆出 `handleProtocolKey`、`handleModelListKey`、`recordCanceledCall`、`applyHookRewrite`），行为测试通过。
