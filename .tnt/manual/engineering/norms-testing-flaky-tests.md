---
title: "Testing Strategy and Flaky Test Triage"
domain: engineering
tags: [testing, flaky-tests, unit-test, integration-test, e2e, coverage, race-detector, ci, fuzzing]
symptoms:
  - "flaky test passes locally and fails in CI"
  - "test passes alone but fails in the full suite"
  - "panic: test timed out after 10m"
  - "WARNING: DATA RACE"
  - "intermittent timeout or 502 in end-to-end tests"
  - "coverage dropped / coverage gate blocking the build"
  - "test fails only when run in random order"
  - "cannot reproduce CI failure locally"
risk: medium
---

# Testing Strategy and Flaky Test Triage

## When to use

Use this page when you are designing a test suite, arguing about coverage, or fighting tests that pass and fail on the same commit. It gives a practical test portfolio (unit, integration, contract, end-to-end), deterministic-test rules for Go, JavaScript/TypeScript, and Python, and a triage workflow for flaky tests that fixes causes instead of hiding them behind retries.

## 30-second triage

1. **Regression or flake?** Rerun the failed job on the exact same commit: `gh run rerun <run-id> --failed`, or `gh run view <run-id> --log-failed | tail -80` to read the failure first. Same SHA fails deterministically -> treat as a real bug and fix the code. Same SHA passes on rerun -> flake; continue below.
2. **Reproduce under stress locally:**

   ```bash
   go test -run '^TestName$' -count=100 ./path/to/pkg
   go test -run '^TestName$' -count=50 -shuffle=on -race ./path/to/pkg
   ```
   For JS/Python: `npx jest path/to/file --randomize --seed 1234`, `npx vitest run path/to/file --sequence.shuffle --retry=0`, `pytest path/to/test.py::test_name --count=50` (pytest-repeat), `npx playwright test path/to/spec --repeat-each=10 --workers=1 --trace on`.
3. **Read the failure signature.** `panic: test timed out after ...` means a hang or slow external dependency; `WARNING: DATA RACE` is a real concurrency bug; `connection refused`/`context deadline exceeded` points at network or startup ordering; failures only with `-shuffle=on` point at shared state.
4. **Check the environment:** `go env GOOS GOARCH GOTOOLCHAIN`, `node --version`, `TZ`, CPU/memory limits, and whether CI runs tests in parallel with different `-p`/`-parallel` values.
5. **Decide:** production bug or data race -> fix now (Safe default, determinism rules); environment/test bug -> fix the test; unknown cause blocking the team -> quarantine under Stop the bleeding and track it.

## Stop the bleeding

- **Quarantine, do not delete.** Skip the test with a linked issue so it stops blocking unrelated PRs while staying visible:

  ```go
  func TestCheckoutRetry(t *testing.T) {
      t.Skip("flaky: https://github.com/OWNER/REPO/issues/1234 (quarantined 2027-01-10)")
      // ...
  }
  ```
  In Go you can also exclude a whole class at run time without editing code: `go test -skip 'Flaky|TestCheckoutRetry' ./...`. In pytest mark it `@pytest.mark.flaky` or `-m "not flaky"`; in Jest use `test.skip` with a comment and issue link.
- **Stop retry-until-green.** Blanket CI retries hide real regressions and inflate pass rates. If you must keep retries temporarily, cap them (e.g., one retry only on infrastructure errors), record retry counts, and file an issue for every retried test. In Playwright set `retries: 0` locally and expose retry counts from CI; in Vitest use `--retry=0` while triaging.
- **Preserve failure evidence.** Capture logs and artifacts before rerunning: `go test -json ./... > test.json 2>&1`, `go test -v -run '^TestName$' ./pkg`, Playwright `--trace on`, screenshots/videos, and `kubectl logs --previous` or container logs for integration jobs. Upload them as CI artifacts with a short retention window.
- **Freeze new flakes.** Make "new flaky test" a review blocker; quarantine SLA: fix or delete within 10 business days. Track the open quarantine count as a team metric; it must trend down.
- **Do not wipe caches or state blindly** to make a test pass (`go clean -testcache` only removes cached results). **DANGER:** `git clean -fdx` permanently deletes untracked files, local notes, and ignored build output; run `git clean -nd` first, review the list, and make sure nothing untracked is needed before using it. Clear only the specific cache or fixture you suspect.

## Root cause and investigation

Flakes come from non-determinism in the test or its environment. Work through the usual suspects:

- **Clock and timezone.** Tests compare formatted dates, use `time.Now()`, or assume local time. Check with `TZ=UTC go test -count=20 -run '^TestName$' ./pkg` and `TZ=Asia/Shanghai go test ...`. Fix by injecting a clock (`func() time.Time`) or using `testing/synctest` (Go 1.25+) for concurrent code with fake time, plus `t.Setenv("TZ", "UTC")` in non-parallel tests.
- **Randomness.** Unseeded `math/rand` or `Math.random()` generates order-dependent failures. Log the seed, rerun with it, and inject a seeded source. In Go `-shuffle=on` prints a seed such as `-test.shuffle 1798904354397667606`; rerun with `-shuffle=1798904354397667606` to replay the exact order.
- **Order and shared state.** Global variables, package-level caches, shared database rows, reused temp directories, or `TestMain` setup leak between tests. Reproduce with `-shuffle=on` and `-count=2`; run the suspect test alone (`-run '^TestX$'`). In Go, `t.Setenv` cannot be used with `t.Parallel` (it panics); prefer explicit config structs and `t.TempDir()`.
- **Concurrency and leaks.** Run `go test -race -count=10 ./pkg`. Expected bad output starts with `WARNING: DATA RACE` and shows `Read at ... by goroutine` / `Previous write at ...`. Also look for goroutine leaks, unclosed HTTP bodies, and `t.Parallel` tests mutating shared state. `GOMAXPROCS=1` hiding a bug is a clue, not a fix.
- **Network and external services.** Calls to real APIs, DNS, proxies, or a shared staging database fail intermittently. Prefer `httptest.NewServer`/`msw`/`responses` fakes for unit tests; for integration use containerized databases with health checks and unique schemas/databases per run. Set explicit short timeouts and assert on bounded retries.
- **Sleeps and async waits.** `time.Sleep(200 * time.Millisecond)` is a bet on scheduler speed and CI load. Replace with channels, condition polling with deadline, `synctest.Wait`, Playwright web-first assertions (`await expect(locator).toBeVisible()`), or `waitFor` helpers. Search for offenders: `rg -n 'time\.Sleep|setTimeout|Thread\.sleep' --glob '*test*'`.
- **Resources and collisions.** Fixed ports, hardcoded temp paths, leftover processes, file descriptor limits, disk-full runners, and memory limits cause environment-specific failures. Bind port `0` and read the assigned port; use `t.TempDir()`; clean up with `t.Cleanup`.
- **Stale cache or toolchain drift.** `go test` caches successful results; use `-count=1` in CI and when reproducing. Verify CI and local use the same Go/Node/Python version (`go version`, `cat .tool-versions`, `node --version`, lockfiles committed).

Useful isolation commands while investigating:

```bash
go test -count=1 -p 1 -parallel 1 ./...        # serial packages and tests
go test -short ./...                           # skip slow/external tests
go test -run '^TestName$' -v -count=100 ./pkg  # repeat one test
go test -json ./... | jq -r 'select(.Action=="fail") | "\(.Package) \(.Test // "-")"'
```

## Solutions

### Safe default

**Design a portfolio, not a pyramid percentage.** Most tests should be fast unit tests of pure logic (milliseconds, no I/O); a smaller layer of integration tests exercises real boundaries (database, HTTP handlers, queue, filesystem) using ephemeral infrastructure; contract tests pin service/API schemas; a handful of end-to-end tests cover revenue-critical journeys. The right mix depends on risk: a payments ledger needs heavy integration and property tests; a static UI needs component and visual tests. Measure value by escaped defects caught and time-to-feedback, not by counts.

**Write deterministic tests by construction.**
- Inject time, randomness, IDs, and external clients; never call `time.Now()`, `rand.Int()`, or real network inside unit tests without control.
- Create unique data per test: `t.TempDir()`, unique schema/table prefix from `t.Name()`, UUIDs, or transaction rollback; never depend on execution order.
- Keep tests independent: no shared mutable globals, no "test 2 needs test 1's user", no leftover rows. Each test sets up and cleans up with `t.Cleanup`/fixtures.
- Assert behavior and contracts, not implementation details, log wording, or map iteration order. Sort slices before comparing; compare structs with `cmp.Diff`/deep equality.
- Use table-driven tests with `t.Run(name, ...)` and subtests that are safe to run in parallel; avoid `t.Parallel` when tests touch process-wide env or shared files.
- Structure each test Arrange-Act-Assert with one reason to fail; name it after the behavior (`TestRefundRejectsExpiredAuthorization`).

**Run the right checks in CI.**

```bash
go test ./... -count=1 -race -shuffle=on -timeout 5m
go test -coverprofile=cover.out ./... && go tool cover -func=cover.out | tail -1
```
Expected healthy output: `ok` per package, `PASS`, and a coverage line like `total: (statements) 74.2%`. Use coverage as a map of untested risk, not a target: enforce patch coverage on changed lines, inspect critical paths (auth, money, migrations, error handling), and ignore generated code. Split integration tests with `-short` or build tags so PRs get fast unit feedback while merge queue/nightly runs the slower suite. For flaky detection, run newly added or changed tests with `-count=20` in a non-blocking job for a week; promote to blocking once stable.

**Make integration boundaries explicit.** Prefer ephemeral, per-test infrastructure over a shared long-lived database. In Go, `httptest.NewServer` gives a real HTTP boundary with no fixed port; `t.TempDir()` gives an isolated filesystem; `t.Cleanup` closes pools and stops containers. For databases, create a unique schema per run (`CREATE SCHEMA test_<random>`), run migrations once, and truncate between tests. A small fake at the boundary keeps unit tests fast while one integration test proves the real driver/SQL works:

```go
func TestCreateUser(t *testing.T) {
    db := newTestDB(t) // opens container/schema, registers t.Cleanup to drop it
    srv := httptest.NewServer(NewHandler(db))
    t.Cleanup(srv.Close)

    resp, err := http.Post(srv.URL+"/users", "application/json", strings.NewReader(`{"email":"a@example.com"}`))
    if err != nil {
        t.Fatalf("post user: %v", err)
    }
    defer resp.Body.Close()
    if resp.StatusCode != http.StatusCreated {
        t.Fatalf("status = %d, want 201", resp.StatusCode)
    }
}
```

**Golden and snapshot tests.** For parsers, renderers, and legacy behavior, compare output against checked-in golden files. Provide an explicit update flag (`go test ./pkg -run TestRender -update`), never auto-update in CI, and review golden diffs in the PR like code. Normalize timestamps, random IDs, and absolute paths before comparing.

**Fuzzing and property tests where inputs are untrusted.** Go native fuzzing: `go test -fuzz=FuzzParse -fuzztime=30s ./pkg/parser`; failing inputs are written to `testdata/fuzz/` and replayed by normal `go test`. Keep seed corpora small and commit crash regressions. Expected output ends with `PASS` and `ok`; a new failure prints `--- FAIL: FuzzParse` and the minimized input path.

**Platform notes.** `TZ=UTC go test ...` works on Linux and macOS; in Windows PowerShell set `$env:TZ = "UTC"` for the session. Use `path/filepath` rather than hardcoded `/` separators in tests, and normalize `\r\n` when comparing golden files on Windows. On macOS, case-insensitive filesystems can make tests pass that fail on Linux when a file is referenced with different casing — prefer exact-case paths and verify in Linux CI. Ensure `go test` in CI runs with `-count=1` because only local runs use the test cache; `gh run rerun <run-id> --failed` re-executes failed jobs without creating a new commit.

### Alternatives and trade-offs

- **Test pyramid vs testing trophy vs honeycomb.** The trophy favors integration tests with static analysis and few e2e tests; the honeycomb favors many small integration tests across services. Choose based on where defects occur: pure logic -> unit; glue/DB/HTTP -> integration; cross-service flows -> contract + a few e2e. More e2e coverage buys confidence at the cost of speed, flakiness, and maintenance.
- **Contract tests instead of broad e2e.** Consumer-driven contracts (Pact) or schema/OpenAPI compatibility checks catch interface drift without spinning the whole system. They require both teams to run and version contracts; they do not validate real network or deployment configuration.
- **Retries as a temporary shield.** A single retry on infrastructure errors can keep a release moving for days, but without retry telemetry it becomes permanent debt. Track retry rate per test; any test retried more than ~1% of runs needs an issue.
- **Mutation testing** (Stryker, PIT, mutmut) measures whether tests detect injected bugs. It is slow; run it on critical packages periodically, not on every PR.
- **Approval/golden tests** are cheap for legacy code with unclear specs but can bless bugs; pair with human review of diffs and characterization intent.
- **Testcontainers vs shared staging environment.** Containers give isolation and reproducibility at the cost of startup time and Docker availability; shared environments are faster to start but introduce cross-run collisions and hidden state. Prefer containers for CI integration tests and a dedicated staging environment for e2e.
- **Parallelism.** `t.Parallel`, Jest workers, and `pytest-xdist` cut wall time but expose shared-state bugs and increase CPU contention; tune worker counts to runner CPU and keep a serial lane for tests that cannot isolate.

## Verify the fix

```bash
go test ./... -count=1 -race -shuffle=on -timeout 5m
go test -run '^TestName$' -count=200 ./path/to/pkg
go test -json ./... | jq -r 'select(.Action=="fail") | .Package + " " + (.Test // "-")'
rg -n '\.only\(|t\.Skip\("flaky' --glob '*test*' .
```

Passing looks like: every package prints `ok`, the target test passes 200 consecutive runs with `-race` and random order, the JSON stream has no `fail` events, and any remaining `t.Skip("flaky: ...")` entries have an open issue and owner. In CI, three consecutive runs on the same commit are green, and the retry rate for the test is zero. For coverage, `go tool cover -func=cover.out | tail -1` shows the expected total and no critical package dropped.

## Rollback and aftercare

- Remove the quarantine skip and the linked issue once the root cause is fixed; rerun the stress command before merging.
- If a newly added test suite slows CI beyond budget or breaks unrelated work, move it to a nightly/non-blocking job with an issue instead of leaving it blocking with retries.
- If retry settings were added as mitigation, delete them after the fix and confirm the retry counter stays at zero.
- Restore any deleted or rewritten fixtures from version control; never "fix" a flaky test by loosening assertions or deleting it silently.
- After a flake escapes to production as a missed bug, add a deterministic regression test that fails on the old code and passes on the fix; record the failure signature in the test comment or postmortem.

## Common mistakes

- Adding `time.Sleep` to "wait for things to settle"; it trades a fast flake for a slow one under CI load.
- Using `t.Setenv` in a test with `t.Parallel` (Go panics: `testing: test using t.Setenv, t.Chdir, or cryptotest.SetGlobalRandom can not use t.Parallel`).
- Forgetting `-count=1` and trusting cached `go test` results, or running with a different toolchain than CI.
- Rerunning failed jobs until green and calling it fixed; retries hide real races and data corruption.
- Deleting a flaky test or loosening its assertion without understanding the cause.
- Sharing one database/user/order across tests and depending on execution order.
- Asserting exact error strings, log lines, timestamps, or JSON field order.
- Chasing 100% coverage while critical error and authorization paths are untested.
- Writing only happy-path tests; test empty input, boundaries, timeouts, partial failures, and retries.

## Official documentation

- [OWASP Top Ten](https://owasp.org/www-project-top-ten/) — security risk categories and mitigation guidance.
- [Semantic Versioning](https://semver.org/) — official SemVer specification.
- [Conventional Commits](https://www.conventionalcommits.org/en/v1.0.0/) — commit message convention and tooling interoperability.
- [RFC 2119](https://www.rfc-editor.org/rfc/rfc2119) — normative requirement keywords used in specifications.

## Related pages

- [CI/CD, SemVer Releases, and Supply-Chain Hygiene](./norms-ci-cd-release.md)
- [Code Review, Commit/PR Flow, and ADRs](./norms-code-review.md)
- [Observability, Incident Response, and Postmortems](./norms-observability-incident.md)
- [Refactoring, Legacy Code, and Technical Debt](./theory-refactoring-legacy-debt.md)
- [Reliability, Capacity, and Performance Trade-offs](./theory-reliability-performance.md)
- [Engineering Manual Index](./INDEX.md)
