---
title: "Refactoring, Legacy Code, and Technical Debt"
domain: engineering
tags: [refactoring, legacy-code, technical-debt, characterization-tests, strangler-fig, mikado-method, expand-contract, codemod, hotspots]
symptoms:
  - "no tests and afraid to change the code"
  - "bug fix breaks an unrelated feature"
  - "rewrite vs refactor debate that never resolves"
  - "TODO, FIXME, HACK, and shortcut comments piling up"
  - "dead code everywhere, cannot delete anything"
  - "feature velocity slowing each quarter"
  - "migration from the old system never ends"
  - "one hotspot file everyone fears touching"
risk: medium
---

# Refactoring, Legacy Code, and Technical Debt

## When to use

Use this page when you must change code that has no tests, when a refactor or rewrite is being debated, when migrations drag on, or when debt is slowing delivery and you need a way to prioritize it. It covers characterization tests, safe small-step refactoring, expand-contract and branch-by-abstraction, strangler-fig replacement, the Mikado method for large refactors, mechanical codemods, and technical-debt management that stakeholders can act on.

## 30-second triage

1. **Can you change it safely?** Check test presence and coverage around the target: `go test ./path/to/pkg -coverprofile=cover.out && go tool cover -func=cover.out | tail -5`; `go test ./path/to/pkg -list '.*' | head`. No tests or low coverage on the code you must touch means: characterization tests first.
2. **Is this a hotspot?** High churn plus large/complex files is where refactoring pays off:

   ```bash
   git log --format=format: --name-only --since='6 months ago' | rg -v '^$' | sort | uniq -c | sort -rg | head -20
   wc -l $(git ls-files '*.go') | sort -nr | head -15
   ```
3. **How much debt is marked?** `rg -n 'TODO|FIXME|HACK|XXX|shortcut:' --glob '!vendor/**' --glob '!node_modules/**' | wc -l` and inspect ages with `git blame -L <line>,<line> -- <file>`. Markers without owner or trigger are just noise; treat them as candidates, not a plan.
4. **Dead code candidates:** `staticcheck ./...` (Go, includes U1000 unused), `go run golang.org/x/tools/cmd/deadcode@latest ./...`, `npx knip` (JS/TS), `vulture .` (Python). Confirm dynamic use before deleting anything.
5. **Decide:** bug fix in untested code -> characterization tests + Safe default; large structural change -> Mikado or strangler; debt prioritization -> debt ledger and budget; rewrite proposal -> check the rewrite economics in Root cause.

## Stop the bleeding

- **Do not change behavior you cannot verify.** Before editing legacy code, write characterization tests that pin the current observable behavior (including quirks you dislike). If the code is truly untestable, introduce a seam first (extract a function, inject a dependency) without changing behavior.
- **Separate refactoring from behavior change.** One commit/PR changes structure with identical behavior; a separate commit/PR changes behavior. Mixed changes cannot be reviewed, bisected, or reverted safely.
- **Freeze new features in the hotspot or isolate them.** If a module is mid-migration, put new behavior behind a branch-by-abstraction seam or feature flag instead of piling more conditional logic into the old path.
- **Stop creating new debt.** Apply the boy-scout rule only to code you already touch (small cleanups, not drive-by rewrites), require a `shortcut:` comment naming the limit and upgrade trigger, and include docs/tests in the definition of done.
- **Large refactor out of control?** Revert to the last green commit (`git revert <sha>` or `git reset --hard` only on a private branch with a backup), shrink the step, and record the prerequisite in the Mikado graph before retrying.
- **Do not delete code you do not understand.** Check callers, dynamic wiring, reflection, templates, feature flags, and external consumers first; keep a branch or tag if you must remove it before confirming.

## Root cause and investigation

**Legacy code is code without tests (Michael Feathers).** The problem is not age or style; it is fear and lack of feedback. A **seam** is a place where you can alter behavior without editing that code in place: in Go, a small interface or function parameter at the boundary; in dynamic languages, module injection or monkey-patching; in any language, an adapter around a library or process. Find seams by looking for direct construction (`NewClient()` inside logic), global state, static calls, and I/O mixed with decisions.

**Technical debt is a deliberate trade-off, not a moral failing.** Ward Cunningham's metaphor: shipping faster now by taking a shortcut creates "interest" paid on every future change. Fowler's quadrant helps name it: deliberate vs inadvertent, prudent vs reckless. Reckless debt ("no time for tests, just ship") is different from prudent debt ("ship now, upgrade when traffic doubles — tracked in issue #412"). Track **principal** (cost to fix) and **interest** (ongoing drag: slower changes, more defects, onboarding time). Interest shows up as rising lead time, change failure rate, defect clusters in a file, and long onboarding for a module.

**Hotspots combine churn and complexity.** A complex file nobody edits is harmless; a simple file edited daily is cheap. Rank files by change frequency × complexity (line count, cyclomatic/cognitive complexity, nesting). Tools: `gocyclo -over 15 .` (Go), `radon cc -s -a src` (Python), ESLint `complexity` rule (JS/TS), or a simple churn × `wc -l` table. Investigate the top 10: they are the best refactoring targets and the best places for characterization tests.

**Dead code.** Unused code slows navigation and hides real behavior, but deletion is risky when usage is dynamic: reflection, struct tags, templates, config-driven registries, public library APIs, feature flags, SQL/GraphQL strings. Verify with `rg -n 'SymbolName'`, `go list -deps ./... | rg pkg`, `staticcheck`, `deadcode`, `knip`, `vulture`, and runtime coverage in production. Delete in small batches with tests after each.

**Rewrite vs refactor economics.** A rewrite looks attractive because the new code has no legacy constraints; it fails when the old system encodes years of undocumented business rules, when feature work continues in parallel (two systems to maintain), or when there is no incremental cutover path. The **second-system effect** adds every feature the old system lacked, and the rewrite takes 2-3x longer than planned. Rewrite is defensible when: the system is small or short-lived, the boundary is clear, business rules are extracted and tested, you can run old and new in parallel and compare outputs, and a strangler path lets you switch slices incrementally. Otherwise, refactor inside the old system while extracting modules.

**Migrations that never end.** They stall when they are big-bang, have no parity metric, or require a freeze nobody can afford. Break them into slices with measurable parity and a decommission date per slice.

## Solutions

### Safe default

**1. Characterization (golden master) tests first.** Pin current behavior on realistic inputs, including edge cases and known bugs. For pure functions, table-driven tests with recorded outputs; for services, record request/response pairs or database snapshots; for legacy code with messy output, approval/golden files reviewed once and committed. Run the old implementation and the new one side by side (differential testing) on a sample of production-like inputs and fail on any mismatch. When current behavior is clearly a bug, encode it in a test marked `// known bug: ...` so the refactor preserves it, then fix it in a separate change.

```go
func TestLegacyInvoiceTotal_Characterization(t *testing.T) {
    cases := []struct {
        name string
        in   InvoiceInput
        want string
    }{
        {"basic", InvoiceInput{Lines: []Line{{Qty: 2, Cents: 500}}}, "1000"},
        {"rounding quirk", InvoiceInput{Lines: []Line{{Qty: 3, Cents: 333}}, TaxBps: 825}, "1081"},
    }
    for _, tc := range cases {
        t.Run(tc.name, func(t *testing.T) {
            if got := legacyInvoiceTotal(tc.in); got != tc.want {
                t.Fatalf("legacyInvoiceTotal(%+v) = %s, want %s", tc.in, got, tc.want)
            }
        })
    }
}
```

Run the characterization test against the untouched code first; it must pass before any refactoring begins. If an output looks wrong, keep it as the golden value, note the suspected bug in a comment, and fix it separately with a product decision.

**2. Small-step refactoring under green tests.** Keep the test suite green between each step and commit every step. High-value moves: extract function, extract interface/seam, move function to the module that owns the data, rename to domain language, inline needless indirection, replace conditional with strategy/polymorphism, introduce parameter object, separate query from modifier. Run `go test ./... -count=1 -race` (or the project's equivalent) after each step; use `git diff --stat` to keep commits small. IDE rename/move tools are safe when tests and types back them up; for cross-language mechanical edits use AST tools.

**3. Expand-contract (parallel change) for schemas and APIs.** Never rename or drop in one deploy. Expand: add the new column/field/endpoint while keeping the old one; write both, read old (or new) with fallback; backfill in batches and verify counts; migrate readers; then contract: remove the old field/column/endpoint only after at least one release and a soak period. Migrations must be backward compatible with the previous app version so rollback stays possible. Use feature flags to switch reads/writes independently of deploy.

```sql
-- 1. expand: add nullable column, deploy app that writes old and new
ALTER TABLE orders ADD COLUMN currency_code text;
-- 2. backfill in resumable batches; verify counts and nulls
-- 3. switch reads to the new column behind a flag; soak for at least one release
-- 4. contract (DANGER: irreversible without a verified backup; only after the
--    rollback window closes and the owner approves):
ALTER TABLE orders DROP COLUMN currency;
```

**4. Branch by abstraction and strangler fig for replacement.** Introduce an interface/facade at the call boundary, implement the new path behind it, route a small percentage of traffic or a subset of tenants/cases to the new path (canary/flag), compare outputs and error rates, increase gradually, then delete the old implementation. For a whole legacy system, put a facade/proxy in front, migrate capabilities one at a time, and decommission old components only when their traffic reaches zero and data is reconciled. This keeps the system shippable throughout and gives a per-slice rollback.

**5. Mikado method for large refactors.** When a refactor needs many prerequisite changes: write the goal; attempt the naive change; note every compile/test failure as a prerequisite; revert the working tree to green (`git checkout -- .` after committing the attempt on a scratch branch, or `git stash`); repeat on prerequisites until a leaf is directly implementable; build the prerequisite graph, implement leaves first, and re-run the goal after each landed prerequisite. Keep main green at every step and record the graph in the issue/PR description.

**6. Mechanical codemods with tests as the net.** Rename and API migrations across many files are safer with syntax-aware tools than regex:

```bash
gofmt -r 'getUser -> fetchUser' -w ./internal
ast-grep run --pattern 'oldCall($$$ARGS)' --rewrite 'newCall($$$ARGS)' --lang go . --update-all
npx jscodeshift -t codemods/rename-api.js src
```
`gofmt -r` is syntactic: it does not understand scope, shadowing, strings, or generated code, so inspect `git diff` and run tests; commit generated files separately. Always run the full test suite and `go vet ./...` / `staticcheck ./...` after a codemod, and keep the codemod script in the repo if the migration will repeat.

**7. Manage debt explicitly with a ledger and a budget.** Record debt items with location, type (design, test, dependency, docs, ops), impact/interest, owner, principal estimate, and a trigger for paying it down. Example `shortcut:` comment convention: `// shortcut: O(n^2) lookup, replace with index when list exceeds 10k rows`. Prioritize by interest paid (frequency of change × pain × risk), not by how ugly the code looks. Allocate a steady budget (e.g., 10-20% of each iteration or a fixed weekly slot) and tie paydown to roadmap items ("before adding multi-currency, extract the pricing boundary"). Review the ledger monthly; delete items that no longer matter (debt bankruptcy for code scheduled for retirement).

**8. Keep a visible, small definition of done.** Tests, docs/ADR updates, feature flag cleanup, migration rollback note, and observability for new paths. Delete flags and old paths promptly after rollout; flag debt is still debt.

### Alternatives and trade-offs

- **Incremental strangler vs full rewrite.** Strangler is slower to "finish" but keeps value flowing and risk bounded; rewrite can be faster only for small systems with clear specs and no parallel feature pressure. If you rewrite, plan parallel run, data migration, and cutover/rollback before writing code.
- **Dedicated refactoring sprint vs continuous budget vs boy-scout rule.** A dedicated sprint concentrates effort but causes merge conflicts, big-bang risk, and a "we'll fix it later" backlog afterward. Continuous small cleanup keeps risk low but gets deprioritized under delivery pressure. A fixed percentage budget plus boy-scout on touched code balances both; make the budget visible in planning.
- **Debt bankruptcy.** For a module that will be replaced within a year, stop paying interest: document its limits, freeze new features where possible, add guardrails, and put effort into the replacement instead of polishing doomed code.
- **Golden tests vs writing specs from scratch.** Golden tests are fast and capture reality, including bugs; they can ossify bad behavior if nobody reviews the snapshots. Use them to enable refactoring, then add explicit behavioral tests as you understand and fix rules.
- **Feature flags vs branch by abstraction vs long-lived branch.** Flags switch behavior at runtime and enable canaries/kill switches but add combinatorial test paths; branch by abstraction keeps both paths in code behind an interface and is easier to reason about but requires deploy to switch; long-lived branches avoid both but create merge hell. Prefer abstraction for structural migration, flags for rollout and behavior changes.
- **Automated codemods vs manual edits.** Codemods scale to hundreds of files and are reviewable/repeatable, but can subtly change semantics; manual edits are safer for a handful of tricky sites. Use codemods for the bulk, then hand-fix exceptions with tests.

## Verify the fix

```bash
go test ./... -count=1 -race
git show --stat HEAD            # refactor commit should not change behavior or tests' expectations
git log --numstat --since='6 months ago' | head -40
rg -n 'TODO|FIXME|HACK|shortcut:' --glob '!vendor/**' | wc -l
staticcheck ./...
npx knip                        # JS/TS dead code check
```

Passing looks like: characterization tests pass before and after with no assertion changes (except new behavior tests in a separate commit); differential tests show zero mismatches on the sample corpus; staging smoke tests pass; the old path/flag is removed after the soak period; the debt ledger item is closed with a link to the PR; the hotspot's churn or size decreases over the next month; lead time or defect rate for the touched area trends down. For schema changes, verify the previous app version still works against the migrated schema (rollback rehearsal).

## Rollback and aftercare

- Keep every refactoring step as an independent commit so `git revert <sha>` restores the previous green state. For multi-commit migrations, revert in reverse order or roll back the feature flag/routing switch.
- Expand-contract rollback: keep the old column/field and dual-write until the new path is proven; if the new path fails, switch reads back to the old column and keep writing both. **DANGER:** dropping columns/tables or rewriting data in place before the soak period is irreversible; take a verified backup/snapshot first and confirm restore works.
- If a migration or codemod introduces regressions, stop the rollout, restore from backup or route to the old path, and fix forward with an added regression test.
- Aftercare: delete feature flags and dead code, remove temporary dual-write code, update ADRs/runbooks/diagrams, check production metrics and error rates for the migrated path, and schedule a 30-day review of the debt ledger and hotspot trend.

## Common mistakes

- Refactoring without tests, or "testing" by clicking through the UI once.
- Mixing a large refactor and a behavior change in one PR; reviewers cannot see the behavior delta and `git bisect` points at noise.
- Starting a full rewrite while the old system still receives features, then maintaining both forever.
- Deleting code that is used via reflection, templates, config, plugins, or public API without checking.
- Silently fixing legacy bugs during a refactor instead of pinning current behavior first and fixing separately.
- Adding feature flags for every change and never deleting them; flags become untested branches.
- A debt backlog with no owners, triggers, or budget; it becomes a list of complaints.
- Measuring debt by lines of code or "ugliness" instead of interest paid (change friction, defects, lead time).
- Big-bang schema migrations without dual-write, backfill verification, or backward-compatible rollback.
- Trusting a codemod without reading the diff and running the full test suite.

## Official documentation

- [OWASP Top Ten](https://owasp.org/www-project-top-ten/) — security risk categories and mitigation guidance.
- [Semantic Versioning](https://semver.org/) — official SemVer specification.
- [Conventional Commits](https://www.conventionalcommits.org/en/v1.0.0/) — commit message convention and tooling interoperability.
- [RFC 2119](https://www.rfc-editor.org/rfc/rfc2119) — normative requirement keywords used in specifications.

## Related pages

- [Coupling, Cohesion, Boundaries, and Complexity](./theory-coupling-cohesion.md)
- [Architecture, Design Patterns, and Build-vs-Buy](./theory-architecture-patterns.md)
- [Testing Strategy and Flaky Test Triage](./norms-testing-flaky-tests.md)
- [Code Review, Commit/PR Flow, and ADRs](./norms-code-review.md)
- [Reliability, Capacity, and Performance Trade-offs](./theory-reliability-performance.md)
- [Engineering Manual Index](./INDEX.md)
