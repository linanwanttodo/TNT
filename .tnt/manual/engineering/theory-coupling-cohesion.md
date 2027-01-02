---
title: "Coupling, Cohesion, Boundaries, and Complexity"
domain: engineering
tags: [coupling, cohesion, modularity, boundaries, ddd, abstraction, complexity, information-hiding, connascence, architecture-lint]
symptoms:
  - "change one file and five packages break"
  - "import cycle not allowed / circular dependency detected"
  - "utils, common, or shared package that everyone edits"
  - "shotgun surgery: one feature touches 12 files"
  - "cannot test a package without a database and network"
  - "abstraction leaks everywhere / wrapper on wrapper"
  - "feature takes weeks because of ripple effects"
  - "package exports 40 symbols and nobody knows the public API"
risk: medium
---

# Coupling, Cohesion, Boundaries, and Complexity

## When to use

Use this page when changes ripple across the codebase, packages are hard to test in isolation, one catch-all package is edited by everyone, or you need to judge an abstraction or module split. It explains coupling and cohesion, boundary design (bounded contexts, dependency direction, ports and adapters), the practical complexity ideas behind them (essential vs accidental complexity, information hiding, deep modules, leaky abstractions, DRY vs WET), and how to enforce boundaries mechanically.

## 30-second triage

1. **See the real dependency graph.**

   ```bash
   go list -f '{{.ImportPath}} -> {{join .Imports " "}}' ./internal/... | head -40
   go list -f '{{.ImportPath}} {{len .Imports}}' ./... | sort -k2 -nr | head -15
   ```
   High outgoing imports in one package or many packages importing the same low-level package are coupling hotspots.
2. **Check for cycles and layer violations.** Go rejects package import cycles at compile time (`import cycle not allowed`); for JS/TS run `npx madge --circular --extensions ts,tsx src` and for Python configure `lint-imports` (`.importlinter`). In Go, check that the domain does not import infrastructure:

   ```bash
   go list -f '{{.ImportPath}} {{join .Imports " "}}' ./internal/... \
     | awk '$1 ~ /\/domain/ && $0 ~ /\/infra|\/http|\/sql|\/redis/ {print "layer violation:", $0; bad=1} END {exit bad}'
   ```
   Clean result: no output and exit status 0.
3. **Check test isolation.** Try `go test ./internal/domain/...` with no database, no network, and no environment variables. If it fails or needs containers, the boundary leaks infrastructure into logic.
4. **Find hotspots by change frequency.** High-churn, many-import files are where coupling costs the most:

   ```bash
   git log --format=format: --name-only --since='6 months ago' | rg -v '^$' | sort | uniq -c | sort -rg | head -20
   ```
5. **Decide:** ripple pain from a god package or bad dependency direction -> Safe default; just exploring a design -> Root cause section; production risk from coupled releases -> Stop the bleeding.

## Stop the bleeding

- **Freeze new dependencies across the boundary.** Add the architecture check above (or `import-linter`, `dependency-cruiser`, or a Go test using `go list`) to CI as a non-negotiable check, and announce that new code may not import `internal/infra` from `domain`.
- **Stop growing god packages.** Put new code in a new feature package behind a small API; do not add new exported symbols to `utils`/`common`/`models`. Existing callers can migrate incrementally.
- **Contain, do not rewrite.** If a tangled module blocks a fix, wrap it behind a narrow interface (adapter/facade), add tests around the behavior you must preserve, and change the internals behind the seam. A big-bang rewrite throws away embedded domain rules and stalls delivery.
- **If a coupled change caused an incident**, revert or feature-flag the risky part first; split the deploy into data/schema and code steps (expand-contract) so halves can ship independently.
- **Do not delete "unused" exports or packages until you check dynamic use**: `rg -n 'pkgname\.' --glob '!vendor/**'`, `go list -deps ./... | rg pkgname`, and runtime wiring/reflection/plugins. **DANGER:** deleting an export or package that templates, reflection, plugins, generated code, or external consumers still reference fails at runtime, not compile time; verify callers and keep the removal in a small revertible commit with a backup branch.

## Root cause and investigation

**Coupling is the cost of changing one module while another must change too.** Useful vocabulary:
- **Coupling kinds (structured design):** content (one module reaches into another's internals), common (shared global/mutable state), control (passing flags that steer another's flow), stamp (passing a whole struct when one field is needed), data (passing only what is needed — the loosest and usually best).
- **Connascence:** two components are coupled if a change in one requires a change in the other to keep correctness. Static forms (name, type, meaning, position, algorithm) and dynamic forms (execution order, timing, values, identity). Prefer weak forms (name, type) and increase encapsulation when you must accept stronger ones.
- **Cohesion is how strongly one module's contents belong together.** From best to worst: functional (one job), sequential (output feeds next), communicational (same data), procedural (same sequence), temporal (same time), logical (same category, chosen by flag), coincidental (no real relation). A package named `utils` is logical/coincidental cohesion; a package named `refunds` is functional.

**Measure boundaries, not aesthetics.**
- **Afferent coupling (Ca):** number of external packages that depend on this package (who depends on me).
- **Efferent coupling (Ce):** number of external packages this package depends on (who I depend on).
- **Instability (I):** `I = Ce / (Ca + Ce)`; 0 means maximally stable (many depend on it, it depends on little), 1 means maximally unstable. Stable packages should not depend on volatile ones.
- **Abstractness (A):** abstract types (interfaces/abstract classes) divided by total types. **Distance from the main sequence:** `D = |A + I - 1|`. `D` near 0 is balanced; near 1 means a **zone of pain** (stable and concrete: hard to change, everyone depends on it) or **zone of uselessness** (abstract and unstable: unused indirection).
- These package metrics ignore runtime, data, and schema coupling. Use them to ask better questions, never as a CI score to maximize.

**Complexity: essential vs accidental (Brooks).** Essential complexity comes from the domain — tax rules, concurrency, consistency, regulatory constraints. Accidental complexity comes from our choices — leaky abstractions, duplicated configuration, build friction, generic frameworks, unclear names. You cannot remove essential complexity; you can stop adding accidental complexity and make the essential part explicit. Signs of accidental complexity: every feature needs edits in five layers, simple behavior needs a code generator, or you must read framework internals to debug.

**Information hiding (Parnas) and deep modules (Ousterhout).** Modules should hide decisions likely to change (storage engine, wire format, retry policy, vendor SDK). A **deep module** has a simple interface over a powerful implementation; a **shallow module** has an interface nearly as complex as its body (pass-through wrappers, one-method interfaces per class, DTO layers that add nothing). When a package leaks its database rows, SDK types, or error strings to callers, every caller is coupled to that decision.

**Abstractions leak.** Non-trivial abstractions leak by nature: an ORM leaks SQL and N+1 queries, RPC leaks network partitions and partial failure, a cloud storage abstraction leaks consistency and limits, a queue leaks ordering and duplicate delivery. That is acceptable if the leaks are documented, bounded, and tested; it becomes a problem when the abstraction pretends the leak does not exist and callers cannot handle it.

**DRY vs WET.** Duplication is cheaper than the wrong abstraction. Apply the rule of three: tolerate a second copy, extract on the third when the shape is stable. Premature deduplication couples unrelated features; the shared helper then grows flags for every caller until it is a god module. Conversely, duplicated business rules (tax rates, authorization checks) drift and cause defects — keep true invariants in one deep module.

**Cycles and layer violations in practice.** Go catches import cycles at compile time but still lets `domain` import `infra`; check direction explicitly. JS/TS needs `madge` or `dependency-cruiser`; Python needs `import-linter` contracts, for example:

```ini
# .importlinter
[importlinter]
root_package = myapp

[importlinter:contract:one]
name = domain must not import infrastructure
type = forbidden
source_modules = myapp.domain
forbidden_modules = myapp.infra, myapp.http
```
Run `lint-imports`; expected output lists contracts as `KEPT` and exits non-zero when any is `BROKEN`. For TypeScript, `dependency-cruiser` can enforce forbidden-dependency and cycle rules from a `.dependency-cruiser.cjs` config in CI; see its CLI docs for the exact `--validate` invocation matching your version.

## Solutions

### Safe default

**Organize by capability, not by technical layer.** Prefer packages such as `internal/orders`, `internal/billing`, `internal/inventory` over `models`, `services`, `handlers`, `utils`. Each package owns its data, rules, and public API; a feature change lands mostly in one directory. Share a small kernel only for genuinely universal primitives (money, IDs, clock, errors), not for convenience.

**Apply the dependency rule and ports-and-adapters.** Dependencies point inward toward domain logic:
- `internal/orders` contains domain types and use cases; it defines the interfaces it needs (ports), such as `type Store interface { Save(context.Context, Order) error }`.
- `internal/postgres` and `internal/httpapi` are adapters that depend on `internal/orders` and implement those interfaces. Domain code imports no SQL, HTTP, queue, or vendor SDK.
- Define interfaces at the consumer, keep them small (1-3 methods), and accept interfaces where useful while returning concrete types. Do not create an interface for every struct or a package-wide `Service` interface; that hides dependencies and makes navigation harder.

**Design deep modules with narrow public surfaces.** Export only what other packages must call; keep struct fields private with constructors validating invariants. Hide retries, caching, transaction boundaries, and vendor calls behind one meaningful operation (`PlaceOrder(ctx, PlaceOrderCmd) (OrderID, error)`) instead of exposing a sequence of getters/setters callers must orchestrate correctly. Prefer a smaller API with strong guarantees over a large API that pushes correctness onto every caller.

**Break cycles by fixing ownership, not by hiding imports.**
- If A and B import each other, either the split is wrong (move the shared concept into a new lower-level package both depend on) or one direction is control flow that belongs in a caller (move orchestration up).
- Use dependency inversion when the lower-level module needs something from the higher-level one: define a small interface in the lower module and inject the implementation from the composition root (`cmd/` or `main`).
- Avoid a `shared` package as a cycle escape hatch; it becomes the next god package. Name extracted concepts after the domain concept they represent.

**Enforce boundaries in CI.**

```go
// architecture_test.go: fails when domain imports infrastructure.
func TestDomainDoesNotImportInfra(t *testing.T) {
    out, err := exec.Command("go", "list", "-f",
        `{{.ImportPath}} {{join .Imports " "}}`, "./internal/...").Output()
    if err != nil { t.Fatalf("go list: %v", err) }
    for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
        fields := strings.Fields(line)
        if strings.Contains(fields[0], "/domain") && strings.Contains(line, "/infra") {
            t.Errorf("layer violation: %s", line)
        }
    }
}
```
Run `go test ./... -run TestDomainDoesNotImportInfra`; passing means no output and `ok`. Combine with `import-linter` (Python), `dependency-cruiser`/`madge` (JS/TS), or ArchUnit (JVM).

**Watch churn × coupling and refactor hotspots.** For each high-churn package, check its fan-in/out and whether tests isolate it. When a package is both frequently changed and widely imported, invest in a clearer interface or split before adding features. Record boundary decisions (contexts, ownership, dependency rules) in an ADR.

**Keep abstractions honest.** Document known leaks (retries, partial failure, consistency, limits) in the interface contract and test them. If an abstraction has one implementation and no near-term second use, delete it and call the concrete type; add the interface when a real second case or test seam arrives (rule of three).

**Platform note.** The `go list`, `awk`, and `rg` checks run on Linux, macOS, and Windows via WSL or Git Bash. On Windows PowerShell without WSL, either pipe `go list` output to `Select-String` or rely on the Go architecture test above, which is fully portable. Prefer the Go test or `lint-imports`/`dependency-cruiser` for team-wide enforcement so the rule does not depend on shell utilities.

### Alternatives and trade-offs

- **Modular monolith vs microservices.** In-process module boundaries are cheap to enforce with lint and refactoring; microservices make boundaries physical and independently deployable, but add network failure, distributed data, versioned contracts, and operations overhead. Start modular; extract a service only when independent scaling, release cadence, or team ownership justifies it. A distributed monolith (services that must deploy together and share a database) pays both costs for neither benefit.
- **Package by feature vs package by layer.** Feature packages localize change and raise cohesion; layer packages centralize technical concerns (e.g., migrations, HTTP middleware) but scatter each feature and invite cross-layer coupling. A hybrid works: feature packages plus a thin shared platform layer that features depend on, never the reverse.
- **Shared library vs synchronous call vs event.** A shared library couples release cycles and runs in-process; a sync call couples availability and latency; an event decouples time and availability but introduces eventual consistency, duplicate delivery, and schema evolution. Pick the weakest coupling that still meets correctness and latency needs.
- **Strictness of architecture checks.** Hard CI bans on forbidden imports catch drift early but can block legitimate exceptions; allow an explicit, reviewed exception list with owners and expiry dates rather than silent bypasses. Soft metrics (instability, D) inform reviews without becoming vanity targets.
- **Martin metrics vs change-based measures.** Static metrics are cheap to compute but ignore runtime and data coupling; change-coupling (files that change together in the same commits) reflects real pain. Use `git log --name-only` co-change analysis alongside import graphs.
- **Big interface vs small interfaces.** Small consumer-side interfaces ease testing and decoupling but can proliferate; one cohesive interface per boundary with clear semantics is often better than five single-method interfaces unless callers genuinely need only one operation.

## Verify the fix

```bash
go build ./...
go test ./... -count=1 -race
go test ./internal/domain/... -count=1          # should need no DB/network
npx madge --circular --extensions ts,tsx src    # JS/TS: expect no cycles
lint-imports                                    # Python: expect all contracts KEPT
go list -f '{{.ImportPath}} {{join .Imports " "}}' ./internal/... | rg 'domain.*(infra|http|sql|redis)'
```

Passing looks like: build and tests green; the domain package tests run without external services; cycle and architecture checks report no violations; the `rg` check prints nothing; a typical feature PR touches one feature package plus thin adapter wiring instead of every layer; exported symbol count for the refactored package is stable or smaller. After a boundary change, verify that changing one package does not force lockstep edits in unrelated packages (`git diff --stat` on a representative follow-up PR).

## Rollback and aftercare

- Extract and migrate behind facades using parallel change: add the new package/interface, make the old one delegate, migrate callers package by package, then delete the old path. Each step is independently revertible.
- Keep old exported APIs until all callers migrate; for public libraries, deprecate and remove only in a major version.
- If an architecture rule blocks an urgent fix, use an explicit, reviewed exception with an expiry date rather than weakening the rule globally; remove the exception after the fix.
- Record durable boundary decisions in an ADR (context, rule, exceptions, consequences) and link it from the CI check config so future maintainers know why the rule exists.
- After refactoring, re-run the co-change/churn analysis in a month to confirm the hotspot actually cooled down.

## Common mistakes

- Creating `utils`, `common`, `shared`, or `helpers` packages that become dumping grounds and central coupling points.
- Applying DRY to coincidentally similar code; the extracted helper then needs flags for every caller and couples unrelated features.
- Defining an interface for every struct or on the producer side "for mocking", creating shallow pass-through layers and hiding real dependencies.
- Exposing database models, vendor SDK types, or raw error strings from a module's public API.
- Believing microservices automatically fix coupling while services share a database and deploy in lockstep.
- Confusing cohesion with "all code of the same layer lives together" (package-by-layer).
- Rewriting a tangled module from scratch instead of carving a seam and extracting incrementally.
- Using static metrics (instability, abstractness) as targets to game rather than as prompts for design review.
- Hiding essential domain complexity behind a generic framework so that debugging requires framework internals.
- Forgetting runtime and data coupling: shared tables, global caches, and schema changes can couple modules more tightly than imports do.

## Official documentation

- [OWASP Top Ten](https://owasp.org/www-project-top-ten/) — security risk categories and mitigation guidance.
- [Semantic Versioning](https://semver.org/) — official SemVer specification.
- [Conventional Commits](https://www.conventionalcommits.org/en/v1.0.0/) — commit message convention and tooling interoperability.
- [RFC 2119](https://www.rfc-editor.org/rfc/rfc2119) — normative requirement keywords used in specifications.

## Related pages

- [Architecture, Design Patterns, and Build-vs-Buy](./theory-architecture-patterns.md)
- [Refactoring, Legacy Code, and Technical Debt](./theory-refactoring-legacy-debt.md)
- [Code Review, Commit/PR Flow, and ADRs](./norms-code-review.md)
- [Testing Strategy and Flaky Test Triage](./norms-testing-flaky-tests.md)
- [Reliability, Capacity, and Performance Trade-offs](./theory-reliability-performance.md)
- [Engineering Manual Index](./INDEX.md)
