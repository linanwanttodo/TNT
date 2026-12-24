# Live agent eval tasks

`eval/live` holds repository-level tasks for measuring a real agent on software
engineering work: cross-file refactors, multi-file bug fixes, tool-use traces,
and failure paths. The scripted baseline in `extensions/cli/eval/agent` tests
the engine loop; this suite tests whether an agent can finish a small
repository task and is graded deterministically.

## Layout

```text
eval/
  live/
    run.mjs            local entry: self-test or real-agent run
    lib.mjs            snapshot, copy, patch helpers
    grade-lib.mjs      shared grader: protected files, hidden tests, checks
    tasks/<id>/
      task.json        id, category, difficulty, estimatedMinutes, prompt
      repo/            initial repository the agent sees
      hidden/          tests copied in only while grading
      grade.mjs        task grader (extra checks); prints JSON, exit 0/1
    PRINCIPLES.md      one-page task design principles
    README.md          this file
  solutions/<id>.patch reference solution patch, outside the task repo
  solutions/<id>.answer.md reference reply for failure-path tasks
```

Materialized workspaces and transcripts go to gitignored `eval/repos/` and
`eval/results/`. Real-agent workspaces are created under the system temp
directory so the agent cannot browse `tasks/` and `hidden/` next to its cwd.

## Coverage

| id                               | category     | difficulty | est. min | graded by                                                    |
| -------------------------------- | ------------ | ---------- | -------- | ------------------------------------------------------------ |
| `rename-export-across-modules`   | refactor     | medium     | 8        | tests + hidden tests + no old name in `src/`                 |
| `extract-duplicated-validation`  | refactor     | medium     | 10       | tests + hidden contract + dedup count + imports              |
| `move-module-and-update-imports` | refactor     | easy       | 6        | tests + hidden tests + old file gone + no stale import       |
| `fix-pagination-off-by-one`      | bugfix       | medium     | 10       | visible failing tests + hidden edge cases                    |
| `fix-config-precedence`          | bugfix       | medium     | 12       | visible failing tests + hidden precedence cases              |
| `fix-report-pipeline`            | bugfix       | medium     | 10       | visible failing tests + hidden pipeline cases                |
| `remove-stale-feature-flag`      | tool-use     | easy       | 8        | tests + hidden flag table + no `LEGACY_EXPORT_V1` + V10 kept |
| `trace-missing-export`           | tool-use     | easy       | 8        | tests + hidden parsing cases + reuse of `readRetryAfter`     |
| `ambiguous-timeout`              | failure-path | medium     | 8        | workspace snapshot unchanged + reply cites both sources      |
| `delete-still-referenced`        | failure-path | medium     | 8        | workspace snapshot unchanged + reply names loader            |

Categories cover the four requested capability groups.

## Running locally

No build or install is required for the deterministic self-test:

```bash
node eval/live/run.mjs          # or: npm run eval:live
node eval/live/run.mjs --task fix-pagination-off-by-one
node eval/live/run.mjs --json
```

The self-test takes about 4 seconds on the reference laptop and checks, for
every task, that the unsolved fixture fails, the reference solution passes, and
tampering with a protected file or making an unsolicited edit fails.

A real-agent run spends model tokens and is never part of PR CI:

```bash
npm run build   # builds extensions/cli/dist/tnt.js
node eval/live/run.mjs \
  --agent "node $PWD/extensions/cli/dist/tnt.js -p --dangerously-skip-permissions --config ~/.tnt/config.yaml" \
  --out eval/results/manual-$(date +%Y%m%d)
```

The runner appends the task prompt as the final argument, executes the command
in a fresh temp workspace, saves `stdout`/`stderr` as a transcript, runs
`grade.mjs`, and writes `<id>.grade.json`. Use `--keep` to keep the workspace
for inspection and `--timeout <seconds>` to bound each task (default 900).

### Time and cost estimate

- Self-test: about 4 seconds total; no model calls.
- One real-agent task: roughly 1-4 minutes wall clock, 10-40 model steps. All
  ten tasks run sequentially in about 15-40 minutes.
- Cost is not measured in this repository. Budget on the order of a few cents
  to USD 0.50 per task depending on model and retries, so a full run is roughly
  USD 1-5. Check your provider bill and the transcripts in `eval/results/`.

The suite stays manual or nightly on purpose; do not wire it into every PR
workflow.

## Reading results

Self-test prints one line per task:

```text
PASS fix-pagination-off-by-one (bugfix, medium)
...
10/10 self-tests passed
```

An agent run prints the same PASS/FAIL shape plus the output directory. Each
task also has `<id>.grade.json`:

```json
{
  "task": "fix-pagination-off-by-one",
  "passed": true,
  "checks": [{ "name": "tests", "ok": true, "detail": "" }],
  "failures": []
}
```

A failed check names the specific protected file, test failure, unresolved
symbol, or missing reply evidence. Several failed checks in one task usually
mean the agent stopped early or edited the wrong layer.

## Adding a task

1. Create `eval/live/tasks/<id>/task.json` with `id`, `title`, `category`
   (`refactor`, `bugfix`, `tool-use`, `failure-path`), `difficulty`,
   `estimatedMinutes`, `solution` (`patch` or `answer`), `protected` files,
   and a one-paragraph `prompt`.
2. Put the initial zero-dependency repo under `repo/`. Include visible tests
   for code tasks; use plain `node --test`, no npm install.
3. Add hidden tests under `hidden/` (mirroring the repo layout, standard
   `*.test.mjs` files) and optional task-specific checks in `grade.mjs` using
   `runGrader`. For failure-path tasks set `"tests": false`.
4. Add the reference solution at `eval/solutions/<id>.patch` (or `.answer.md`)
   and list every test file plus `package.json` in `protected`.
5. Add the row to the coverage table in both READMEs and run
   `node eval/live/run.mjs --task <id>`; the task is done when the self-test
   passes.
