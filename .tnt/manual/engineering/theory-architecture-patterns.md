---
title: "Architecture, Design Patterns, and Build-vs-Buy"
domain: engineering
tags: [architecture, design-patterns, hexagonal, modular-monolith, microservices, event-driven, cqrs, build-vs-buy, tco, vendor-lock-in, open-source]
symptoms:
  - "should this be a microservice or stay a monolith?"
  - "services must deploy together (distributed monolith)"
  - "pattern overuse: factories, singletons, and wrappers everywhere"
  - "build or buy: SaaS vs self-host vs open source"
  - "vendor lock-in, egress fees, cannot export data"
  - "which architecture for a new service?"
  - "rewrite or adopt an existing system?"
  - "architecture diagrams do not match reality"
risk: medium
---

# Architecture, Design Patterns, and Build-vs-Buy

## When to use

Use this page when choosing an architecture for a new system, reviewing a significant design proposal, deciding whether a pattern earns its complexity, or making a build-vs-buy/adopt decision. It covers the common architectural styles and design patterns with their trade-offs, how to run a defensible build-vs-buy evaluation including total cost of ownership and exit risk, and how to record the decision so it stays useful. Pair it with the boundary and complexity material in the coupling page.

## 30-second triage

1. **Name the drivers.** Write down the top 3-5 quality attributes in priority order (time-to-market, latency, consistency, scale, team autonomy, compliance, cost) plus hard constraints (team size, ops maturity, budget, existing skills). Architecture without ranked drivers is taste.
2. **Measure current pain with evidence.** Deploy frequency, lead time, change failure rate, recovery time, and incidents from the last quarter; deploy coupling (how often components must release together); scaling limits observed in metrics. For a new system, estimate peak load and growth.
3. **Check pattern cost.** For each abstraction or service, ask what named pain it removes and what it costs (new deployable, network hop, eventual consistency, on-call surface). Count indirection layers and unused extension points: `rg -n 'interface \{|abstract class|Factory|Singleton' --glob '!vendor/**' | wc -l` is a rough smell detector, not a gate.
4. **Classify build-vs-buy.** Is this capability a differentiator (core) or commodity (context)? Estimate 3-year TCO including people and exit, not just license price. Check data export, lock-in, compliance, and vendor/OSS health.
5. **Decide:** architecture choice or pattern review -> Root cause and Solutions; vendor risk or shared-database distributed mess -> Stop the bleeding.

## Stop the bleeding

- **Stop adding deployables and patterns without ownership.** A new service needs an owner, runbook, dashboards, alerts, on-call path, CI/CD, and data lifecycle. Until those exist, put the code in the modular monolith. Freeze "we might need it later" abstractions.
- **Distributed monolith: stop the bleeding at the database.** If services share tables and deploy in lockstep, stop cross-service writes to the same tables, assign one owner per table, and put an API/contract between them. Until split is real, deploy them together and label them honestly.
- **Vendor lock-in in the critical path:** put the vendor SDK behind a port/adapter now, enable scheduled data export, and avoid proprietary formats for system-of-record data. Do not start a second vendor migration mid-incident.
- **Runaway pattern complexity:** delete unused factories, wrappers, and extension points while tests are green; collapse layers that only forward calls. Do not start a rewrite to escape complexity.
- **DANGER:** cutovers involving dual writes, data migration, or traffic shifting are hard to reverse once new writes land only in the new system. Take a backup, run dual-write/dual-read with reconciliation, keep a routing switch, and define the rollback window before cutover.

## Root cause and investigation

**Architecture is the set of decisions that are expensive to change later.** It is shaped by quality attributes, constraints, and team boundaries (Conway's law: systems tend to mirror communication structures). Before debating styles, identify which decisions are actually hard to reverse here: data ownership and schema, consistency model, sync vs async boundaries, deployment units, public API contracts, identity and tenancy, and vendor dependencies.

**Architecture styles: what they buy and what they cost.**

| Style | Use when | Main cost / failure mode |
| --- | --- | --- |
| Layered (presentation/domain/data) | Small team, CRUD-heavy app, fast start | Pass-through layers; domain coupled to DB; "package by layer" scattering |
| Hexagonal / ports and adapters | Domain logic outlives delivery mechanisms; multiple I/O channels; heavy testing needs | Mapping/boilerplate; over-engineering for simple CRUD |
| Clean / onion | Same goals as hexagonal with use-case layer | Extra layers and ceremony if applied mechanically |
| Modular monolith | Default for most products; single deployable, enforced module boundaries | Boundaries erode without lint/tests; one deploy blast radius |
| Microservices | Independent deploy/scale/ownership justified by team topology and load | Network failure, distributed data, contract/versioning, ops and on-call overhead |
| Event-driven / pub-sub | Async decoupling, fan-out, spiky load, multiple consumers | Eventual consistency, duplicates, ordering, schema evolution, harder debugging |
| CQRS | Read and write models have very different shapes/loads | Two paths to maintain, eventual consistency, projection lag |
| Event sourcing | Audit trail or temporal queries are core; rebuildable state is required | Event versioning, snapshots, GDPR deletion, steep learning curve |
| Saga | Multi-service workflow needing compensation instead of distributed transactions | Complex failure/compensation logic; partial states are normal |
| Serverless | Spiky/unpredictable traffic, glue jobs, small event handlers | Cold starts, runtime limits, local testing, per-invocation cost at steady load |

**Design patterns are vocabulary, not goals.** Use a pattern when its named pain exists, and prefer the smallest construct that works:
- **Strategy** replaces growing conditionals with interchangeable behavior; in Go a function value or small interface often suffices. Avoid a strategy + factory + registry when there are two cases.
- **Adapter** isolates a third-party SDK or legacy API behind your interface; essential for vendor exit and tests.
- **Factory / constructor** centralizes validation and invariant enforcement (e.g., `NewOrder` rejects invalid states). Avoid abstract factories with one product.
- **Observer / pub-sub** decouples producers from multiple consumers; in-process, prefer explicit callbacks/channels over a hidden global event bus.
- **Decorator / middleware** adds cross-cutting behavior (auth, logging, retries) without touching core logic; watch ordering and hidden interactions.
- **Repository / unit of work** abstracts persistence; useful for complex domain persistence and testing, but often a thin wrapper over an ORM or SQL that hides transaction semantics. In Go, a small consumer-side store interface is usually better than a generic repository hierarchy.
- **Circuit breaker, bulkhead, retry** belong at integration boundaries; they are reliability patterns, covered in the reliability page.
- **Dependency injection** means passing dependencies explicitly from a composition root; a DI framework is optional and rarely needed in Go.

**Anti-patterns to recognize early:** distributed monolith (shared DB, lockstep deploys), god service/object, anemic domain + procedural services everywhere, hidden global singletons, leaky vendor types across the codebase, speculative generality (interfaces with one implementation and no test seam), and resume-driven architecture.

**Build vs buy vs adopt vs compose.** Classify each capability:
- **Core / differentiator:** directly creates advantage or encodes unique business rules (pricing engine, risk model, core workflow). Build it, keep it small and owned.
- **Context / commodity:** everyone needs it, it does not differentiate (auth/SSO, payments, email/SMS, search, observability, feature flags, CI runners, databases). Buy SaaS or adopt a proven open-source/managed service; spend saved time on core.
- **Compose:** glue managed services and open-source components with thin adapters; most systems are here.

Evaluate options with a **3-year TCO**: subscription/license fees at current and 10x volume; implementation and integration engineering; migration and data backfill; ongoing operations (upgrades, patching, on-call, backups, DR); security/compliance audits; training; exit/migration cost; opportunity cost of engineers maintaining it. Then assess **lock-in**: can you export data in an open format without punitive egress fees? Is the API/protocol portable? Does identity/IAM tie you in? Are skills transferable? What are the termination, escrow, and SLA/RTO/RPO terms? Write an exit plan with a trigger and estimated cost.

For open-source adoption, check license compatibility (permissive MIT/Apache-2.0/BSD vs copyleft/AGPL/SSPL/BSL), release cadence, security response history, maintainer concentration/bus factor, funding and commercial backing, roadmap responsiveness, and community activity. Gather evidence:

```bash
gh api repos/OWNER/REPO --jq '{stars: .stargazers_count, pushed_at: .pushed_at, archived: .archived, license: .license.spdx_id, open_issues: .open_issues_count, forks: .forks_count}'
git ls-remote --tags https://github.com/OWNER/REPO.git | tail -8
go list -m -u all | head -30
go-licenses check ./... --disallowed_types=forbidden,restricted,unknown
go-licenses report ./... > licenses.csv
```
Expected: active `pushed_at` within the last few months, non-archived, a known license, regular tags; `go-licenses check` exits 0 when no disallowed license type is present, otherwise prints offending packages. For npm/Python, `npx license-checker --summary` and `pip-licenses --summary` give the same inventory view. Treat a single-maintainer project with no recent releases or unanswered security issues as a fork-or-avoid risk.

## Solutions

### Safe default

**1. Start with a modular monolith around domain boundaries.** One deployable, one database (or clearly separated schemas), packages organized by capability (`orders`, `billing`, `inventory`), each owning its tables and exposing a narrow API. Enforce dependency direction with lint/tests as described in the coupling page. Extract a service only when at least one concrete driver exists: independent scaling need, separate team ownership and release cadence, different availability/security/compliance boundary, or a runtime/technology constraint. The extraction should follow a strangler-fig or branch-by-abstraction path, not a rewrite.

**2. Put domain logic at the center (hexagonal/ports and adapters) without ceremony.** Domain packages contain pure logic and define the small interfaces they need (`Store`, `Clock`, `PaymentGateway`). Adapters (`postgres`, `httpapi`, `stripe`) implement them and are wired in `cmd/`. This keeps tests fast, makes vendor swaps possible, and preserves optionality if a module later becomes a service. Skip the ports-and-adapters layout for throwaway scripts and trivial CRUD; add layers when a second I/O mechanism or test seam actually appears.

**3. Use events deliberately, with delivery guarantees designed in.** When decoupling asynchronously, use a transactional outbox (write event + domain change in one DB transaction, relay to broker), idempotent consumers keyed by event ID, at-least-once delivery assumptions, schema versioning/backward compatibility, dead-letter queues with alerts, and trace propagation. Prefer a simple work queue for job distribution; use pub/sub only when multiple independent consumers need the same fact. Avoid events for request/response flows that need an immediate answer.

**4. Record decisions in ADRs.** For every architecture or build-vs-buy choice, write a short ADR (see the code review page for format): context and ranked drivers, options considered with TCO/risks, decision, consequences, and a revisit trigger (date, scale threshold, vendor event). Keep diagrams in `docs/architecture/` next to the code and update them when the system changes; a stale diagram is worse than none.

**5. Run build-vs-buy as a lightweight, evidence-based decision.**
- Write a one-page evaluation: requirement, core/context classification, 2-4 options (build, buy SaaS, managed OSS, self-hosted OSS, fork/compose), 3-year TCO table, lock-in/exit assessment, security/compliance fit, and a pilot plan with kill criteria.
- Time-box a proof of concept against real constraints (data volume, latency, SSO, backup/restore, cost at 10x) rather than sales demos. Check references and incident/status history.
- Default to buy/adopt for commodity capabilities and to build for the differentiating core. Prefer managed services when the team lacks 24/7 operational capacity; prefer self-hosted OSS when data residency, cost at scale, or customization demands it and the team can operate it.
- Wrap every vendor behind an adapter, require exportable data, and review the exit plan annually. Keep the decision in an ADR with the TCO spreadsheet or assumptions attached.

**6. Keep patterns proportional.** Introduce a pattern when the third concrete case appears or when a boundary needs isolation (external vendor, clock, network). Name it in the commit/PR/ADR so reviewers understand the intent. Delete abstractions that no longer earn their keep.

**Architecture review checklist (use in design review or a large PR).**
- The problem and ranked quality attributes are stated; the chosen option improves the top driver without wrecking the second.
- Module boundaries, data ownership, and the consistency model are explicit; no shared tables across deployables without a single owner.
- Failure modes are designed: timeouts, retries, partial failure, idempotency, backfill/rollback, and observability.
- Operational ownership is clear: who runs it, pages for it, patches it, backs it up, and pays the bill at 10x scale.
- Build-vs-buy decisions include 3-year TCO, lock-in/exit plan, and a pilot with kill criteria.
- Decision, alternatives, consequences, and revisit trigger are recorded in an ADR, and diagrams match the plan.

### Alternatives and trade-offs

- **Monolith vs modular monolith vs microservices vs serverless.** A plain monolith is fastest to start but boundaries erode; a modular monolith adds cheap enforcement and keeps most microservice benefits in-process. Microservices buy independent deploy/scale and team autonomy with network complexity, distributed data, and operational cost; choose them when team size and scaling genuinely require it, not by default. Serverless fits event-driven glue and spiky traffic; steady high-throughput workloads may be cheaper and simpler on long-running containers.
- **Request/response vs event-driven.** Sync calls are easier to reason about and debug but chain availability and latency; events decouple time and consumers but require idempotency, ordering decisions, schema evolution, and better observability. Many systems need both: sync for user-facing queries, events for side effects and integrations.
- **CQRS and event sourcing.** Adopt CQRS when read/write models diverge sharply or projections need independent scaling; adopt event sourcing when the audit log or ability to rebuild state is a core requirement. Both add significant complexity and operational burden; CRUD with a history table is enough for most systems.
- **Build vs buy variants.** Buying SaaS is fastest but has recurring cost and lock-in; managed open source balances portability and ops burden; self-hosted OSS minimizes license cost and maximizes control but requires patching, backups, scaling, and on-call; forking OSS gives control at the cost of ongoing merge burden; contributing upstream is cheapest long-term when the vendor accepts changes. Consider open-core licenses (BSL/SSPL) carefully — they may restrict your intended use or hosted offering.
- **Architecture documentation formats:** C4 model diagrams, arc42 sections, or a lightweight `docs/architecture/overview.md` plus ADRs. Choose the lightest format the team will actually maintain; heavy documentation that rots provides false confidence.

## Verify the fix

```bash
go build ./... && go test ./... -count=1
# boundary rules from the coupling page pass (import-linter / dependency-cruiser / architecture test)
gh api repos/OWNER/REPO --jq '{archived: .archived, pushed_at: .pushed_at, license: .license.spdx_id}'
go-licenses check ./... --disallowed_types=forbidden,restricted,unknown
go list -m -u all | head -20
```

Passing looks like: build and tests green; dependency rules pass; an ADR exists for the decision with options, drivers, TCO/risks, and a revisit trigger; new modules can be tested without external services; a vendor adapter can be swapped in tests; data export works (run an export drill, not just read the docs); license scan passes; the chosen architecture's key metric (deploy frequency, lead time, p99, cost per request) is measured before and after. For a build-vs-buy pilot, verify the kill criteria and cost model against the pilot's actual numbers.

## Rollback and aftercare

- **Service extraction or modularization:** keep the old path behind a routing switch or facade until the new path has run in production through a full business cycle (billing period, peak traffic, rollback drill). Roll back by switching routing or flags; do not delete old tables/code until the retention window passes.
- **Vendor migration/cutover:** dual-write or dual-read, reconcile counts, keep a read-only fallback and a documented switch-back window; preserve backups before any destructive step. **DANGER:** deleting old data or canceling the old contract before reconciliation completes is irreversible.
- **Pattern removal:** delete unused abstractions in small green-test commits; if an abstraction is public, deprecate it over a major version.
- **Aftercare:** update the ADR with the observed outcome and revisit date, update diagrams and onboarding docs, measure whether the driver was actually improved, and schedule an annual vendor/OSS health and exit-plan review.

## Common mistakes

- Choosing microservices for a small team or unproven scale, then rebuilding a distributed monolith with shared databases and lockstep deploys.
- Applying CQRS/event sourcing to ordinary CRUD and drowning in projections and event versioning.
- Implementing patterns to look sophisticated: abstract factories for one implementation, singletons hiding global state, wrapper layers that only forward calls.
- Buying the core differentiator and building commodity infrastructure (email, auth, CI) in-house.
- Comparing only license or subscription price while ignoring integration, operations, migration, and exit costs.
- Ignoring egress fees, proprietary data formats, and identity lock-in until renewal time.
- Adopting an archived or single-maintainer open-source project without a fork/exit plan or license review.
- Letting architecture diagrams and ADRs drift from reality; making decisions without ranked drivers or revisit triggers.
- Starting a full rewrite instead of extracting a module or strangling the legacy path incrementally.

## Official documentation

- [OWASP Top Ten](https://owasp.org/www-project-top-ten/) — security risk categories and mitigation guidance.
- [Semantic Versioning](https://semver.org/) — official SemVer specification.
- [Conventional Commits](https://www.conventionalcommits.org/en/v1.0.0/) — commit message convention and tooling interoperability.
- [RFC 2119](https://www.rfc-editor.org/rfc/rfc2119) — normative requirement keywords used in specifications.

## Related pages

- [Coupling, Cohesion, Boundaries, and Complexity](./theory-coupling-cohesion.md)
- [Refactoring, Legacy Code, and Technical Debt](./theory-refactoring-legacy-debt.md)
- [Reliability, Capacity, and Performance Trade-offs](./theory-reliability-performance.md)
- [CI/CD, SemVer Releases, and Supply-Chain Hygiene](./norms-ci-cd-release.md)
- [Code Review, Commit/PR Flow, and ADRs](./norms-code-review.md)
- [Engineering Manual Index](./INDEX.md)
