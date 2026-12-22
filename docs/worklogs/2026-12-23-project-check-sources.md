# 验证检查来源扩展（2026-12-23）

上一轮只补上 Cargo、justfile 与 Makefile 的测试目标来源，Gradle、Python 等项目仍然
不会被自动验证。这一轮把 Go、Python、Gradle 接进同一份检查清单，并把 lint、
typecheck、build 这些"清单能证明存在"的检查一并读出来。

## 实现

`extensions/cli/src/loop/projectChecks.ts`：

- 回退来源按"证据强度"排序：显式声明测试目标的来源（justfile、Makefile）排在
  Python 约定之前，其余依次为 Cargo、Gradle、Go、Python。
- `Cargo.toml`：`cargo test`，必需测试检查。
- Gradle（`build.gradle`、`build.gradle.kts`、`settings.gradle(.kts)`）：
  有 `gradlew` 包装器时用 `./gradlew`（Windows 用 `gradlew.bat`），没有时用
  `gradle`；测试检查必需，`build` 检查可选。
- `go.mod`：`go test ./...` 必需，`go vet ./...`（lint）与 `go build ./...`
  （build）可选。
- Python（`pyproject.toml`、`setup.py`、`setup.cfg`、`tox.ini`、`pytest.ini`、
  `requirements*.txt`、`Pipfile`、`poetry.lock`、`uv.lock`）：清单或目录布局能
  证明项目用 pytest（`[tool.pytest*]`、`pytest.ini`、`tox.ini`、`tests/` 目录或
  根目录的 `test_*.py`）时给出 `pytest` 必需测试检查；`pyproject.toml` 里配置了
  `[tool.ruff]` / `[tool.mypy]` 时另外给出 `ruff check .`（lint）与 `mypy`
  （typecheck）可选检查。没有任何 pytest 证据时该项目不声明检查，而不是猜一个
  测试命令。

`extensions/cli/src/loop/verification.ts`：

- `segmentRunsCommand` 之前要求检查命令至少有两个词，因此 `pytest`、`mypy` 这类
  单命令永远匹配不上。现在单命令按命令名匹配：`pytest` 与 `pytest --cov` 是同一
  项检查，`pytest-x` 是另一个工具，不会冒充。

## 测试与验证

- `src/loop/projectChecks.test.ts` 16 例：新增 Go、Gradle（有/无包装器）、
  Python（配置 pytest、配置 ruff/mypy、按目录布局、无约定）、显式测试目标优先
  于 Python 约定等用例。
- `src/loop/verification.test.ts` 20 例：新增非 npm 检查的匹配用例，含
  `go test ./pkg/...`、`pytest -q tests/`、`ruff check .`、`./gradlew test`，
  以及 `./gradlew check`、`echo pytest`、`pytest-x` 不冒充。
- `extensions/cli` 全量测试、TypeScript、ESLint 与 Prettier 通过。

## 边界

- Python 的测试运行器仍按约定与配置推断：只装了 `unittest` 的项目不会被识别。
- Gradle 只识别 `test` 与 `build` 两个任务，没有推断 `check`、`lint` 等任务。
- Go 的 lint 只有 `go vet`；`golangci-lint` 需要项目自己在清单里声明后才可能
  被识别。
- 检查命令假定对应工具已安装：与既有的 `cargo test` 一样，没有在读取清单时探测
  PATH。
