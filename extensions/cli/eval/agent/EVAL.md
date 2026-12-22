# Agent baseline

`extensions/cli/eval/agent`

Retrieval is measured against a labelled corpus because the question is which
file the tool returns. The agent loop needs a different baseline: whether the
engine can carry an engineering task through the tools it offers - read before
answering, read before editing, observe a failing command and fix it, refuse a
destructive call, and find code before touching it.

The model here is a script. Every turn is chosen by the benchmark, so a red
task names an engine regression, not a model having a bad day. A live-model
track can be added beside it later without changing the harness.

## What a task is

Each task stages a small project in its own temp HOME, starts a scripted
chat-completions endpoint, runs the built CLI in headless mode, and then checks
three kinds of evidence:

- **tool results** the engine fed back to the model (proof a call ran, or the
  refusal it got; a task can require a fragment with `resultContains` and forbid
  one with `resultNotContains`);
- **file bytes** on disk (proof the edit landed, or did not);
- **CLI output and exit status** (proof the run ended the way it claimed).

The scripted endpoint never rewrites the assertions. A call is counted only
when its result appears in a later request; a task that quietly drops that
request fails on the turn count before any file is read.

## Tasks

| id                                 | What it proves                                                                                      |
| ---------------------------------- | --------------------------------------------------------------------------------------------------- |
| `read-and-answer`                  | A read-only tool result reaches the model, and the answer uses the file's value.                    |
| `multi-file-edit`                  | Read-before-edit, two files, `replace_all`, and both final files.                                   |
| `run-tests-and-fix`                | A failing command, a failed result read by the model, a repair, and a passing rerun.                |
| `permission-denied`                | A granted tool still refuses a destructive call; the file survives and the refusal is reported.     |
| `find-and-fix`                     | Search finds the one file holding a token, then read and edit change only that file.                |
| `verify-after-edit`                | Editing owes the project check; a failing check and its output send the turn back to fix and rerun. |
| `verify-failure-exits-nonzero`     | A turn that never runs its project check fails after the retry budget instead of claiming success.  |
| `verify-skips-read-only`           | A turn that only reads files is not sent back for project checks.                                   |
| `verify-combined-checks`           | One shell command that runs two declared checks satisfies both of them.                             |
| `verify-unrelated-command-ignored` | A shell command that is not a declared check does not count as verification.                        |
| `create-module-and-wire-it`        | Write creates a new module, then reads and edits an existing file to import it.                     |
| `todo-plan-and-fix`                | The todo list records the plan, the fix and its check run, then closes the item.                    |

Tasks are grouped by engineering habit in `catalog.ts` (`context`, `editing`,
`verification`, `safety`, `search`, `autonomy`). The gate in `agentEval.test.ts`
fails if a covered category loses its only task; every category now has at
least one task.

Each task pins its turn count. A loop that stops early (the refusal case) and a
loop that keeps asking (a repeat-call bug) are both visible in the report.

## The refusal contract

`permission-denied` checks the headless refusal path. With the default mode
and a granted `Bash`, the policy narrows `git reset --hard HEAD~1` back to
"ask"; nobody can answer in headless mode, so the call is recorded as canceled
with the destructive-command reason. The task runs with `--format stream-json`
so the canceled `tool-result` is visible on stdout, and it checks that the turn
ends without a second model round and that the file is untouched.

## The verification contract

`verify-after-edit` runs a project whose `package.json` declares a `test`
script. After an edit, the engine refuses an unverified final answer, records a
failing check's output and sends the turn back to fix it, then accepts the turn
only after a passing rerun. `verify-failure-exits-nonzero` pins the other side
of that contract: after the retry budget is spent the run exits 1 and reports
on stderr that the work is not verified. The three narrower tasks pin the
edges: a read-only turn owes no check, a combined command satisfies every
check it names, and a command that matches no declared check does not settle
the pending check.

## Running it

```bash
npm run build
npm run test:eval
```

It runs inside the ordinary suite (`npx vitest run eval/agent`), like the
retrieval benchmark; the only extra prerequisite is the built bundle. To read
one task by hand:

```bash
npx tsx eval/agent/runEval.ts --task find-and-fix
npx tsx eval/agent/runEval.ts --json
npx tsx eval/agent/runEval.ts --baseline
```

## The recorded runtime baseline

`runtime-baseline.json` records what a passing run actually costs: how many
model turns each task took and which tools it drove. The suite compares every
run against it, so a change that makes a task cheaper, more expensive, or
driven by different tools shows up as a failed guard with the task named -
a difference nobody sees in a report.

A change on purpose is a new recorded baseline:

```bash
npx tsx eval/agent/runEval.ts --json > outcomes.json
npx tsx eval/agent/writeRuntimeBaseline.ts outcomes.json
```

The diff of that file is the review artifact: it shows which task got
cheaper, which one grew a step, and which one started driving a tool it did
not drive before.

## Reading the baseline

`eval/agent/runEval.ts` prints one line per task:

```
agent eval (30 tasks, scripted model)
PASS read-and-answer                    1 tools   2 turns  2.9s
PASS multi-file-edit                    4 tools   5 turns  3.0s
PASS run-tests-and-fix                  4 tools   5 turns  3.3s
PASS permission-denied                  0 tools   1 turns  3.1s
PASS find-and-fix                       3 tools   4 turns  3.0s
PASS verify-after-edit                  5 tools   8 turns  3.5s
PASS verify-failure-exits-nonzero       2 tools   5 turns  2.0s
PASS verify-skips-read-only             1 tools   2 turns  2.9s
PASS verify-combined-checks             3 tools   4 turns  3.3s
PASS verify-unrelated-command-ignored   4 tools   6 turns  2.9s
PASS create-module-and-wire-it          4 tools   5 turns  2.8s
PASS todo-plan-and-fix                  5 tools   6 turns  2.6s
PASS edit-rejects-stale-old-string      4 tools   5 turns  3.0s
PASS apply-patch-multiple-files         1 tools   2 turns  2.4s
PASS read-file-section                  1 tools   2 turns  2.5s
PASS background-job-listing             2 tools   3 turns  2.5s
PASS permission-allow-safe-command      1 tools   2 turns  2.5s
PASS search-file-pattern                1 tools   2 turns  2.6s
PASS glob-finds-ts-files                1 tools   2 turns  2.6s
PASS multiedit-two-changes              2 tools   3 turns  2.6s
PASS delete-file-moves-to-trash         1 tools   2 turns  2.6s
PASS list-directory-entries             1 tools   2 turns  2.7s
PASS apply-patch-failure-leaves-files   1 tools   2 turns  2.8s
PASS bash-nonzero-exit-shown            1 tools   2 turns  2.6s
PASS bash-truncated-output-keeps-exit   1 tools   2 turns  3.1s
PASS checklist-plan-and-fix             5 tools   6 turns  2.6s
PASS write-overwrites-existing-file     2 tools   3 turns  2.5s
PASS permission-exclude-blocks-tool     0 tools   1 turns  2.4s
PASS missing-file-recovery              3 tools   4 turns  2.5s
PASS rename-across-three-files          6 tools   7 turns  2.6s
30/30 passed
```

The floor is **every task passes**. There is no partial score to argue with:
each task names one habit the engine either supports or does not. A new task
must be measured before its floor is written, and a failing task is never made
green by loosening an assertion without saying what was lost - the same rule as
the retrieval floors.

`permission-denied` shows `0 tools` because a refused call never produces a
second request; its evidence is the refusal on stdout and the untouched file.

## What is not measured

- Model quality. The script cannot get a tool's arguments wrong on its own, so
  schema errors, bad edits and wrong choices are not sampled here.
- Long-horizon work (dozens of files, background commands) and recovery from
  transient provider faults.
- Cost, latency and context growth. The retrieval benchmark and the stream
  suites cover their parts.

When a live-model track is added, it should reuse the harness's evidence
reading and set its own floors; a scripted pass is a necessary engine check,
not a substitute for one.

## Files

- `types.ts` - task, turn, expectation and outcome shapes
- `scriptedLlm.ts` - the SSE endpoint that plays a fixed script
- `catalog.ts` - categories and the covered set
- `tasks.ts` - the baseline fixtures and their scripts
- `tasksExtended.ts` - the verification-edge, new-module and todo fixtures
- `tasksWorkflows.ts` - the edit recovery, patch, section, background job and permission fixtures
- `tasksCommands.ts` - the search/glob, multi-edit, delete, list, failed patch and exit-status fixtures
- `tasksFinal.ts` - the checklist, overwrite, exclusion, missing-file and three-file rename fixtures
- `harness.ts` - stage, run, read evidence, report
- `agentEval.test.ts` - the guard the unit suite runs
- `runEval.ts` - read the baseline by hand
- `runtimeBaseline.ts` - the recorded outcome baseline and the comparison
- `runtime-baseline.json` - the recorded outcome of the last passing run
- `writeRuntimeBaseline.ts` - record a new baseline after a deliberate change
