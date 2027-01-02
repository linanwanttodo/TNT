# Engineering Manual Index

This domain covers software engineering practice in two tracks. **Track A — Norms** (`norms-*.md`) is the day-to-day operating manual for changing and running software: code review, commit/branch/PR flow, documentation and ADRs, testing and flaky tests, CI/CD with SemVer releases and supply-chain hygiene, observability, incident response, and postmortems. **Track B — Theory** (`theory-*.md`) is the reasoning behind design decisions: coupling, cohesion, boundaries, abstraction and complexity, architecture and design patterns, build-vs-buy economics, refactoring and legacy code, technical debt, and reliability/capacity/performance trade-offs. Start here, pick the row matching your symptom, then open the page and follow **Stop the bleeding** before changing anything.

## Pages

### Track A — Engineering norms

| Page | Title | Use when / symptoms |
| --- | --- | --- |
| [norms-code-review.md](./norms-code-review.md) | Code Review, Commit/PR Flow, and ADRs | PRs sit unreviewed or are too large; long-lived branches and merge conflicts; unreadable commit history; `rejected ... non-fast-forward` or `fatal: not possible to fast-forward, aborting`; force-push overwrote a teammate's commits; decisions have no written rationale; ADR/docs missing or outdated |
| [norms-testing-flaky-tests.md](./norms-testing-flaky-tests.md) | Testing Strategy and Flaky Test Triage | Designing unit/integration/e2e tests or coverage gates; flaky tests that pass locally and fail in CI; `panic: test timed out after`; `WARNING: DATA RACE`; tests failing only with random order; intermittent e2e timeouts; quarantine and retry policy |
| [norms-ci-cd-release.md](./norms-ci-cd-release.md) | CI/CD, SemVer Releases, and Supply-Chain Hygiene | Red or slow pipeline; cutting a release; deciding major/minor/patch; Go module `/v2` errors; `npm audit` or `govulncheck` findings; secret committed to git; unpinned actions or over-broad token permissions; SBOM, signing, SLSA provenance requests |
| [norms-observability-incident.md](./norms-observability-incident.md) | Observability, Incident Response, and Postmortems | Production slow with no visibility; missing request/trace IDs; alert storms and pager fatigue; running a SEV1/SEV2 incident without an incident commander; blameless postmortems whose action items never finish; average latency fine but p99 bad |

### Track B — Engineering theory

| Page | Title | Use when / symptoms |
| --- | --- | --- |
| [theory-coupling-cohesion.md](./theory-coupling-cohesion.md) | Coupling, Cohesion, Boundaries, and Complexity | Change one file and five packages break; `import cycle not allowed` or circular dependency; `utils`/`common`/`shared` dumping grounds; shotgun surgery; package untestable without a database; leaky abstractions; wrapper-on-wrapper complexity |
| [theory-architecture-patterns.md](./theory-architecture-patterns.md) | Architecture, Design Patterns, and Build-vs-Buy | Deciding monolith vs modular monolith vs microservices vs serverless; distributed monolith; pattern overuse; CQRS/event sourcing temptation; build vs buy vs open source; vendor lock-in, egress fees, data export, 3-year TCO; OSS license and health review |
| [theory-refactoring-legacy-debt.md](./theory-refactoring-legacy-debt.md) | Refactoring, Legacy Code, and Technical Debt | No tests and afraid to change code; bug fix breaks unrelated behavior; rewrite vs refactor debate; TODO/FIXME/shortcut debt; dead code; migration that never ends; hotspot file everyone fears; prioritizing debt paydown |
| [theory-reliability-performance.md](./theory-reliability-performance.md) | Reliability, Capacity, and Performance Trade-offs | Service collapses at peak traffic; latency spikes around 70% CPU; retry storms and cascading timeouts; `OOMKilled` / exit 137; p99 high while average is fine; cache stampede; growing queue backlog; launch capacity planning; benchmarking and profiling; caching, rate limiting, backpressure |

## Symptoms and keywords

### Track A — Norms

**Code review, commits, branches, PRs, docs/ADRs**
- Code review, PR review, pull request, draft PR, review checklist, conventional comments, `blocking:`, `nit:`, rubber stamp, review SLA, CODEOWNERS, approval, merge queue, stacked PRs.
- Commit hygiene, Conventional Commits, `feat:`, `fix:`, `BREAKING CHANGE:`, `fixup!`, `git rebase --autosquash`, squash merge, merge commit, rebase merge, trunk-based development, GitHub flow, GitFlow, short-lived branch.
- Errors: `rejected ... non-fast-forward`, `error: failed to push some refs`, `fatal: not possible to fast-forward, aborting`, `CONFLICT (content): Merge conflict in`, `error: commit ... is a merge but no -m option was given`, `stale info` on `--force-with-lease`.
- Recovery and history: `git reflog`, `git revert -m 1`, `git range-diff`, `git worktree`, `git bundle`, force-push recovery.
- Documentation: docs-as-code, README, runbook, ADR, architecture decision record, Nygard format, RFC, design doc, decision log, superseded ADR, doc rot.
- Chinese: 代码评审 / 代码审查, 合并请求 / PR, 提交信息规范, 分支策略, 主干开发, 变基, 强制推送, 合并队列, 决策记录, 架构决策, 文档规范.

**Testing strategy and flaky tests**
- Testing: test pyramid, testing trophy, unit test, integration test, contract test, end-to-end test, e2e, coverage, patch coverage, golden test, snapshot test, approval test, table-driven test, test double, fake, mock, `httptest`, `t.TempDir`, `t.Cleanup`, `t.Parallel`, `testing/synctest`, fuzzing, property-based testing, mutation testing.
- Flaky tests: flaky, flake, intermittent failure, quarantine, `t.Skip`, retries, retry-until-green, `-count=100`, `-shuffle=on`, `-race`, `-failfast`, `-short`, `-skip`, `go test -json`, `pytest --lf`, `pytest --ff`, `pytest-repeat --count`, `jest --randomize --seed`, `vitest --sequence.shuffle`, `playwright --repeat-each`, `--trace on`.
- Errors and output: `WARNING: DATA RACE`, `panic: test timed out after`, `testing: test using t.Setenv, t.Chdir, or cryptotest.SetGlobalRandom can not use t.Parallel`, `--- FAIL`, `--- SKIP`, `-test.shuffle <seed>`, `connection refused`, `context deadline exceeded`.
- Chinese: 单元测试, 集成测试, 端到端测试, 测试覆盖率, 测试策略, 偶发失败, 不稳定测试, 测试隔离, 竞态检测, 数据竞争, 超时, 重试, 隔离区, 金丝雀快照测试, 模糊测试.

**CI/CD, release, SemVer, supply chain**
- CI/CD: pipeline, workflow, GitHub Actions, GitLab CI, Jenkins, required checks, merge queue, build artifact, cache, concurrency, OIDC, `GITHUB_TOKEN`, `permissions: contents: read`, `persist-credentials: false`, pinned action SHA, `pull_request_target`, `allow-unsafe-pr-checkout`, self-hosted runner.
- Release and versioning: SemVer, Semantic Versioning 2.0.0, MAJOR.MINOR.PATCH, pre-release, `-rc.1`, build metadata, `0.y.z`, tag, annotated tag, signed tag, `git tag -a`, `gh release create --verify-tag`, changelog, release-please, semantic-release, GoReleaser, CalVer, feature flag, canary, blue-green.
- Go modules: `go get example.com/mod/v2`, module path `/v2`, `retract`, `go list -m -u all`, `go list -m -versions`, `(retracted)`, `go mod verify`, `all modules verified`, `go: module ... found, but does not contain package`.
- npm/Python: `npm version`, `npm publish`, `npm deprecate`, `npm ci`, `npm audit --omit=dev --audit-level=high`, `npm audit fix`, `npm audit fix --force`, `npm audit signatures`, `found 0 vulnerabilities`, `npm ERR! code ERESOLVE`, `pip-audit`, `uv lock`.
- Supply chain and secrets: SBOM, CycloneDX, SPDX, `syft scan`, SLSA v1.2, build provenance, `gh attestation verify`, `actions/attest-build-provenance`, cosign, Sigstore, keyless signing, `certificate-identity-regexp`, `token.actions.githubusercontent.com`, Dependabot, Renovate, dependency confusion, typosquatting, lockfile, `govulncheck`, `trivy fs`, `trivy image`, `gitleaks git`, `gitleaks git --staged`, `git filter-repo`, `--invert-paths`, `--replace-text`, rotate secret, secret scanning, push protection, SLSA L1/L2/L3.
- Chinese: 持续集成, 持续交付, 流水线, 构建失败, 发布流程, 发版, 语义化版本, 版本号, 主版本号, 预发布版本, 标签, 变更日志, 制品, 制品签名, 来源证明, 供应链安全, 依赖漏洞, 漏洞扫描, 密钥泄露, 凭证轮换, 开源许可证.

**Observability, incident response, postmortems**
- Observability: observability, logging, structured logging, JSON logs, log level, correlation ID, request ID, metrics, counter, gauge, histogram, Prometheus, PromQL, `rate()`, `histogram_quantile`, Grafana, tracing, distributed tracing, span, trace ID, `traceparent`, OpenTelemetry, OTel, `OTEL_SERVICE_NAME`, `OTEL_EXPORTER_OTLP_ENDPOINT`, `OTEL_TRACES_SAMPLER`, `parentbased_traceidratio`, collector, sampling, cardinality, RED, USE, p95, p99, dashboard, alerting, alert fatigue, burn rate.
- Reliability targets: SLI, SLO, SLA, error budget, availability nines, 99.9%, health check, readiness, `/healthz`, `/readyz`, synthetic monitoring.
- Incident response: incident, outage, SEV1, SEV2, SEV3, incident commander, IC, comms lead, scribe, mitigation, rollback, feature flag kill switch, failover, drain traffic, status update, timeline UTC, runbook, on-call, pager, MTTD, MTTR, postmortem, blameless postmortem, RCA, contributing factors, action items, 5 whys, game day.
- Commands and errors: `kubectl rollout undo`, `kubectl rollout history`, `kubectl logs --previous`, `kubectl get events`, `journalctl -u`, `docker logs --since`, `promtool check rules`, `promtool test rules`, `curl -w`, `context deadline exceeded`, `OOMKilled`, `CrashLoopBackOff`, `503 Service Unavailable`.
- Chinese: 可观测性, 日志, 结构化日志, 指标, 监控, 链路追踪, 调用链, 告警, 告警风暴, 告警疲劳, 错误预算, 服务等级目标, 故障, 故障响应, 应急, 值班, 故障复盘, 事故复盘, 无指责复盘, 根因分析, 整改项, 时间线, 回滚, 降级.

### Track B — Theory

**Coupling, cohesion, boundaries, abstraction and complexity**
- Coupling and cohesion: coupling, cohesion, afferent coupling, efferent coupling, instability, abstractness, distance from main sequence, connascence, content coupling, common coupling, control coupling, stamp coupling, data coupling, functional cohesion, coincidental cohesion.
- Boundaries: modularity, module boundaries, bounded context, domain-driven design, DDD, dependency rule, dependency inversion, ports and adapters, hexagonal, stable dependencies, package by feature, package by layer, public API surface, facade, adapter.
- Cycles and lint: `import cycle not allowed`, `circular dependency detected`, `go list -f`, `go list -deps`, `madge --circular`, `dependency-cruiser`, `.dependency-cruiser.cjs`, `lint-imports`, `.importlinter`, architecture test, ArchUnit.
- Complexity and abstraction: essential complexity, accidental complexity, Brooks, information hiding, Parnas, deep module, shallow module, Ousterhout, leaky abstraction, abstraction leak, DRY, WET, rule of three, YAGNI, KISS, premature abstraction, speculative generality, god package, `utils` package, shotgun surgery, wrapper hell.
- Chinese: 耦合, 内聚, 模块边界, 领域驱动设计, 限界上下文, 依赖倒置, 依赖方向, 循环依赖, 架构约束, 抽象泄漏, 过度抽象, 本质复杂度, 偶然复杂度, 信息隐藏, 深模块, 不要重复自己, 三次法则, 工具类包.

**Architecture, design patterns, build-vs-buy**
- Architecture styles: architecture, layered architecture, hexagonal architecture, clean architecture, onion architecture, modular monolith, monolith, microservices, distributed monolith, event-driven architecture, pub-sub, CQRS, event sourcing, saga, outbox, BFF, API gateway, sidecar, serverless, strangler fig, 12-factor, Conway's law, C4 model, arc42.
- Design patterns: design patterns, strategy pattern, adapter pattern, factory, constructor, observer, decorator, middleware, repository, unit of work, circuit breaker, dependency injection, composition root, singleton, abstract factory, anti-pattern, anemic domain model, god object.
- Build-vs-buy: build vs buy, make vs buy, buy vs adopt, TCO, total cost of ownership, core vs context, differentiator, commodity, SaaS, managed service, self-hosted, open source, open-core, AGPL, SSPL, BSL, vendor lock-in, lock-in, egress fees, data gravity, exit plan, data portability, SLA, RTO, RPO, proof of concept, pilot, fork, upstream contribution, bus factor, abandoned dependency, license scan.
- Tools: `gh api repos/OWNER/REPO`, `git ls-remote --tags`, `go list -m all`, `go mod why`, `go-licenses check`, `go-licenses report`, `npx license-checker --summary`, `pip-licenses --summary`.
- Chinese: 架构设计, 架构模式, 分层架构, 六边形架构, 整洁架构, 单体架构, 模块化单体, 微服务, 分布式单体, 事件驱动, 领域事件, 读写分离, 事件溯源, 设计模式, 策略模式, 适配器模式, 工厂模式, 观察者模式, 依赖注入, 自建还是采购, 自研与外购, 总拥有成本, 供应商锁定, 迁移成本, 退出方案, 数据可移植性, 开源许可证, 开源健康度.

**Refactoring, legacy code, technical debt**
- Refactoring and legacy: refactoring, legacy code, code smell, characterization test, golden master, approval test, seam, extract function, extract interface, move function, inline, rename, replace conditional with polymorphism, parallel change, expand-contract, branch by abstraction, strangler fig, Mikado method, differential testing, parallel run, dark launch.
- Codemods and dead code: codemod, `gofmt -r`, `ast-grep run --pattern --rewrite --update-all`, `jscodeshift -t`, regex rewrite, dead code, unused code, `staticcheck`, `deadcode`, `knip`, `vulture`, `gocyclo`, `radon cc`, ESLint complexity.
- Technical debt: technical debt, debt ledger, debt interest, debt principal, deliberate debt, inadvertent debt, Fowler quadrant, debt budget, 20% time, boy scout rule, `shortcut:` comment, TODO, FIXME, HACK, XXX, debt bankruptcy, rewrite vs refactor, second-system effect, feature flag debt, flag cleanup.
- Hotspots and history: hotspot, churn, `git log --numstat`, `git log --name-only`, `git blame`, `git log -S`, `git log -L`, `git revert`, migration rollback.
- Chinese: 重构, 遗留代码, 技术债, 技术债务, 债务台账, 利息, 本金, 特征测试, 黄金测试, 接缝, 绞杀者模式, 扩展收缩, 并行变更, 分支抽象,  Mikado 方法, 代码坏味道, 死代码, 未使用代码, 批量改写, 热点文件, 重写还是重构, 迁移, 功能开关清理.

**Reliability, capacity, performance**
- Concepts: reliability, availability, capacity planning, performance, latency, throughput, p50, p95, p99, tail latency, saturation, utilization, queueing theory, Little's Law, Amdahl's law, Universal Scalability Law, headroom, failover, redundancy, N+1, 2N, multi-AZ, multi-region, active-active, active-passive, RTO, RPO, SLO, error budget.
- Resilience: timeout, deadline, context deadline, retry, exponential backoff, jitter, full jitter, retry budget, retry storm, thundering herd, circuit breaker, half-open, bulkhead, rate limiting, token bucket, leaky bucket, sliding window, load shedding, 429, 503, Retry-After, backpressure, bounded queue, dead-letter queue, graceful degradation, graceful shutdown, idempotency key, caching, cache-aside, TTL jitter, cache stampede, single-flight, request coalescing, stale-while-revalidate.
- Performance work: profiling, pprof, `go tool pprof -top`, `go tool pprof -http`, `go test -bench`, `-benchmem`, `-cpuprofile`, `-memprofile`, `benchstat`, `hyperfine`, `perf record`, flame graph, heap profile, goroutine leak, OOMKilled, exit code 137, `GOMEMLIMIT`, `GOGC`, connection pool, N+1 query, slow query, `pg_stat_activity`, autoscaling, load test, soak test, `k6 run`, `hey -z -c`, `vegeta attack`, `wrk`, `curl -w`, cost per request.
- Errors and symptoms: `OOMKilled`, `Exit Code: 137`, `context deadline exceeded`, `connection pool exhausted`, `too many open files`, `i/o timeout`, `503 Service Unavailable`, `429 Too Many Requests`, queue backlog, cache miss storm, latency spike at 70% CPU, p99 regression.
- Chinese: 可靠性, 可用性, 容量规划, 性能优化, 性能分析, 延迟, 吞吐量, 长尾延迟, 饱和度, 利用率, 排队论, 利特尔法则, 阿姆达尔定律, 超时, 重试, 指数退避, 抖动, 重试风暴, 惊群效应, 熔断, 舱壁隔离, 限流, 令牌桶, 漏桶, 过载保护, 背压, 有界队列, 降级, 优雅关闭, 幂等, 缓存, 缓存击穿, 缓存雪崩, 缓存预热, 压测, 浸泡测试, 内存溢出, 连接池, 慢查询, 自动扩缩容, 冗余, 故障切换, 成本优化.
