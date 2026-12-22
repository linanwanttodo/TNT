# 验证检查来源扩展（2026-12-22）

验证回合此前只认识项目根 `package.json` 里的 `typecheck`、`lint`、`test`、`build` 脚本；没有 JavaScript 清单的项目编辑后不会触发验证。这一轮补上 Cargo、justfile 和 Makefile 的测试目标来源。

## 实现

- `extensions/cli/src/loop/projectChecks.ts`：
  - `loadProjectChecks(root)` 仍优先读取 `package.json` 的已知脚本；清单损坏时保持没有检查项。
  - `package.json` 不存在或没有已知脚本时，依次回退到：
    - 根目录 `Cargo.toml`：`cargo test`，必需测试检查；
    - 根目录 `justfile`/`Justfile`/`.justfile` 中声明 `test` 目标：`just test`，必需测试检查；
    - 根目录 `Makefile`/`makefile`/`GNUmakefile` 中声明 `test:` 目标：`make test`，必需测试检查。
- `extensions/cli/src/loop/verification.ts`：
  - 提取命令分段、环境变量前缀、二进制名规范化与跳过选项参数的公共解析。
  - `matchProjectChecks()` 除 npm/pnpm/yarn/bun 脚本外，也识别非 `npm:` 检查项命令，例如 `cargo test --workspace`、`cargo +nightly test`、`just test -- --nocapture`、`make -j4 test` 和 `make -f custom.mk test`；`make test-unit` 不会冒充 `make test`。

## 测试与验证

- `src/loop/projectChecks.test.ts` 8 例：覆盖 Cargo.toml、justfile、Makefile、无 test 目标、package 优先、空脚本回退、缺失/损坏清单。
- `src/loop/verification.test.ts` 11 例：新增 Cargo/just/Make 命令匹配、参数跳过与误匹配检查。
- 改动文件 Prettier、ESLint 与 `tsc --noEmit` 通过。
- CLI 全量测试：713 个文件通过、3 个跳过；5651 个用例通过、5 个跳过。

## 边界

- Gradle、Python 等项目仍未自动识别检查来源。
- 回退来源只识别测试目标，不推断 typecheck/lint/build 命令。
- 非 npm 检查匹配基于检查命令的前两个词；带参数的包装脚本或自定义目标名（如 `make check`）不会被识别。
