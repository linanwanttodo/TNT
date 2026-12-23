# 恢复 macOS 构建与发布矩阵的尝试（2026-12-23）

## 问题

`cli-pr-checks.yml` 的测试矩阵与 `cli-release.yml` 的发布矩阵里，macOS 条目此前被注释掉，注释写的是“其余工作落地后恢复”。其余工作（advisor 设置、会话清理）已合并，于是按计划恢复条目并让 CI 实跑。

## 过程与发现

- 分支 `chore/restore-macos-matrix` 恢复了 `macos-latest`（PR checks 测试矩阵）与 `macos-15-intel` / `macos-15`（发布矩阵），并同步修正了三份安装文档（README、extensions/cli/README、docs/snippets/cli-install.mdx）与 `install.sh` 中为“无 macOS 包”而写的回退逻辑。
- 实跑验证：`extensions/cli/src/releasePlatforms.test.ts` 4/4、`readme.test.ts` 8/8、`bash -n install.sh`、Prettier 均通过（在本地与 PR #114 的 ubuntu/windows job 上）。
- PR #114 实跑结果：ubuntu 与 windows 的测试全部通过，但 `test (macos-latest, 24)` 排队超过 40 分钟，`runner_name` 始终为空，最终被取消（conclusion=cancelled），`require-all-checks-to-pass-cli` 随之失败。PR 已关闭，未合并。

## 结论

- 该仓库当前没有可用的 macOS runner，这是基础设施限制，不是构建或发布脚本问题：`package-release.sh` 按 `TNT_PLATFORM` 取平台标签，无 macOS 特判；`install.sh` 的 darwin 路径也已随文档恢复。
- 在 runner 到位之前合并恢复分支，会让每个后续 PR 都带一个永久排队、最终取消的必需检查，卡死合并门禁。因此两个 workflow 里的注释已更新为记录这次尝试与真实阻塞点。

## 边界

- 恢复所需的全部改动（workflow 条目 + 三份安装文档 + install.sh 清理）在 `chore/restore-macos-matrix` 分支上；待仓库有 macOS runner 后，重开该分支的 PR 实跑即可。
