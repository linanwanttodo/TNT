# 恢复 macOS 构建与发布矩阵（2026-12-23）

## 问题

`cli-pr-checks.yml` 的测试矩阵与 `cli-release.yml` 的发布矩阵里，macOS 条目此前被注释掉，原因是 macOS runner 暂不可用。现在其余工作已落地，需要恢复这些条目并让 CI 实跑通过。

只恢复 workflow 注释会让 `releasePlatforms.test.ts` 失败：它要求 README、CLI README 和 docs 安装片段覆盖 release workflow 构建的所有平台族，而三份文档还写着“当前发布没有 macOS 包”。

## 根因

- `.github/workflows/cli-pr-checks.yml`、`.github/workflows/cli-release.yml` 的 macOS 条目被注释。
- `af7966e40`（#105）为“没有 macOS 发布包”改写过的三份安装文档、README 的 Release 说明，以及 `install.sh` 中仅因 macOS 无包而加的 `latest_release_with_asset` 回退逻辑。

## 实现

- `.github/workflows/cli-pr-checks.yml`：恢复 `macos-latest` / node 24 测试条目。
- `.github/workflows/cli-release.yml`：恢复 `macos-15-intel`（darwin-x64）与 `macos-15`（darwin-arm64）组装条目。
- `README.md`、`extensions/cli/README.md`、`docs/snippets/cli-install.mdx`：恢复“macOS / Linux”安装说明，保留从 checkout 构建的 `install-local.sh` 说明；README 的 Release 段改回四种发布平台。
- `extensions/cli/scripts/install.sh`：删除仅为“当前无 macOS 包”而加的 `latest_release_with_asset` 与 darwin 分支回退；平台缺失时仍走通用的 `No downloadable asset` 报错。
- `docs/worklogs/2026-12-23-restore-macos-matrix.md`：本日志。

## 测试与验证

- `extensions/cli/src/releasePlatforms.test.ts` 4/4 通过（恢复前在 PR #114 的 ubuntu/windows job 上失败：`README.md does not offer the release installer for darwin`）。
- `extensions/cli/src/readme.test.ts` 8/8 通过。
- `bash -n extensions/cli/scripts/install.sh` 通过；Prettier 检查通过。
- 恢复后由 PR #114 的 `test (macos-latest, 24)`、`test (ubuntu-latest, 24)`、`test (windows-latest, 24)` 实跑确认。

## 边界

- `cli-release.yml` 的 darwin 打包 job 由发布时手动 dispatch 触发，CI 只验证 PR 测试矩阵里的 macOS 构建与测试；发布打包脚本 `package-release.sh` 按 `TNT_PLATFORM` 取平台标签，未做 macOS 特判。
