---
title: Scientific Debugging Method
domain: playbooks
tags: [debugging, methodology, hypothesis, bisect, minimal-repro, root-cause, troubleshooting]
symptoms:
  - "bug is hard to reproduce or happens intermittently"
  - "it works on my machine"
  - "tried everything and nothing works"
  - "flaky test / race condition"
  - "regression since last week or last deploy"
  - "need to find the root cause, not guess"
  - "调试 / 复现不了 / 偶发问题 / 二分定位"
risk: low
---

# Scientific Debugging Method

## When to use

Use this page for any non-obvious bug, flaky test, regression, or environment difference where guesses are not converging. It turns "I think it's X" into a repeatable loop: reproduce, observe, hypothesize, experiment, minimize, fix the root cause, and prove it with a test. For a machine where many things fail at once, start with [Nothing Works: Universal Triage and Error Finder](./nothing-works-triage.md). For an active outage, mitigate first via [Incident First 15 Minutes, Escalation, and Asking for Help](./incident-and-escalation.md).

## 30-second triage

Write these five lines before touching code. If a line is empty, that is your next task:

```text
Observed:  <expected vs actual, exact error text and exit code>
Scope:     <always/sometimes; which users, hosts, inputs, versions>
Since:     <date, commit, deploy, config change, or unknown>
Repro:     <exact command and pass/fail rate>
Tried:     <what you changed and what happened>
```

- **No reliable repro?** Make the failure reproducible before theorizing. A bug you cannot trigger is a bug you cannot verify fixed.
- **No "since"?** Check recent changes: `git log --oneline -20`, deploy history, package updates, certificate expiry, config diffs.
- **No error text?** Capture the full output and exit code; the last line of a trace is usually not the first error.

## Stop the bleeding

- **Stop changing things.** Multiple simultaneous edits destroy the ability to attribute cause and effect. Revert anything you changed "just to see" unless it produced a clear result.
- **Protect the working copy.** Never debug in a dirty tree with destructive commands. Use a scratch worktree or branch:

```sh
git status --short
git worktree add --detach /tmp/debug-wt HEAD
# or, if you must test without committing:
git stash push -m "wip before debugging"
```

- **Preserve the failing state.** Copy the failing log, core dump, request payload, or database row before restarting or cleaning up. Reproduce under `script` if the terminal output matters:

```sh
script -q -c "./repro.sh" /tmp/repro-output.txt
```

- **Write the failing test first** when the bug is in code you can test. A red test is the proof you need.
- **Timebox and switch tactics.** If two hypotheses failed and 30-60 minutes passed, change method (bisect, clean environment, pair) or ask for help using the report template in [Incident First 15 Minutes, Escalation, and Asking for Help](./incident-and-escalation.md).
- **DANGER:** do not debug on production with live traffic or live data when a local or staging reproduction is possible. If production is the only place it reproduces, capture evidence and change one safe variable at a time.

## Root cause and investigation

### Step 1: Read the error literally

- Read the **first** exception and the **full** stack trace, not just the last line. Note file, line, and error code.
- Check the actual exit code: `echo $?`. A wrapper script may hide the real failure.
- Get more detail from the right source:

```sh
journalctl -u <service> -n 100 --no-pager
bash -x ./script.sh                      # prints expanded commands; may expose secrets
strace -f -tt -s 200 -o /tmp/trace.log ./cmd   # syscalls, timestamps, return values
curl -v --max-time 10 https://example.com/path
```

### Step 2: Reproduce reliably

- Run the exact failing command from a clean shell and record the result.
- For flaky failures, measure the rate instead of guessing:

```sh
pass=0; fail=0
for i in $(seq 1 30); do
  if ./repro.sh >/tmp/repro-$i.log 2>&1; then pass=$((pass+1)); else fail=$((fail+1)); fi
done
echo "pass=$pass fail=$fail"
```

- Pin the environment in the repro: `git rev-parse --short HEAD`, runtime version (`python3 --version`, `node --version`, `java -version`, `go version`), OS/kernel (`uname -a`), container image digest (`docker image inspect --format '{{.Id}}' <image>`), and relevant env vars (redacted).

### Step 3: State hypotheses and test one at a time

Write the hypothesis as a prediction: "If X is the cause, then doing Y will make the failure disappear (or appear)." Pick the cheapest, most likely test first. Keep a log:

| # | Hypothesis | Experiment | Result | Conclusion |
| --- | --- | --- | --- | --- |
| 1 | New config value breaks parsing | Run with old config | Still fails | Rejected |
| 2 | Cache holds stale data | Run with empty cache dir | Passes | Supported |

Ask "what would prove me wrong?" before running the experiment. A result that cannot fail is not an experiment.

### Step 4: Binary search the change space with git bisect

When the bug worked at some earlier point, find the exact commit that introduced it:

```sh
git bisect start
git bisect bad                  # current commit fails
git bisect good <good-ref>      # known-good tag, commit, or date
# test each checkout, then mark it:
git bisect good                 # this commit passes
git bisect bad                  # this commit fails
git bisect skip                 # cannot test this commit
git bisect reset                # return to your original branch
```

Automate it with a script (exit `0` = good, `1`-`124` = bad, `125` = skip):

```sh
git bisect start HEAD v1.4.0
git bisect run ./repro.sh
git bisect log > /tmp/bisect.log
git bisect reset
```

Git prints `<commit> is the first bad commit` followed by the commit summary; record that commit and its diff in the bug report or ticket.

Exit-code rules to remember: `0` means good; `1`-`124` means bad; `125` skips an untestable commit (for example a commit that does not compile); `126`/`127` are treated as bad but Git re-checks them against the known-good revision and aborts with `bogus exit code` if they repeat; `128`-`255` abort the bisect immediately (`bisect run failed: exit code ... is < 0 or >= 128`). The working tree must be clean (use `git stash` or a separate `git worktree`), and the repro must not depend on untracked files that only exist in your current checkout.

### Step 5: Binary search the environment and configuration

- Diff a working and broken environment: `diff -u working.env broken.env` (redact values first), `env | sort`, `which -a tool`, `tool --version`, `ulimit -a`, `locale`, `umask`.
- Disable half the config, plugins, or feature flags; if the bug disappears, the cause is in the disabled half.
- Run in a clean environment: `env -i HOME="$HOME" PATH=/usr/bin:/bin bash --noprofile --norc -i`; clean container `docker run --rm -it -v "$PWD":/work -w /work ubuntu:24.04 bash`; clean checkout `git worktree add --detach /tmp/clean-wt <ref>`.
- Inspect dynamic behavior: `strace -c ./cmd` (syscall summary), `ldd ./binary` (missing libraries), `file ./artifact` (wrong architecture), `stat` (timestamps/permissions).

### Step 6: Minimize the reproduction

Shrink until only the bug remains: remove half the input, half the code, half the config, half the dependencies. Keep the failure reproducible at every step. The result is a minimal reproducible example (MRE) that is fast to run, easy to share, and often reveals the cause by itself.

- Remove unrelated code with `git diff` or a scratch copy; do not delete from your real branch.
- Reduce data to the smallest record or payload that still fails.
- Strip network/database/external services or replace them with fixtures where possible.

### Step 7: Confirm the root cause and prove it

- Explain the failure mechanism in one or two sentences: "X happens because Y, which causes Z."
- Apply the smallest fix at the root cause, not at the symptom.
- Revert the fix locally and confirm the test fails again; restore the fix and confirm it passes. This proves the test covers the actual bug.

### Intermittent and "heisenbug" checklist

- **Concurrency:** race conditions, deadlocks, missing locks. Run race detectors (`go test -race ./...`, ThreadSanitizer, or stress loops with `-count=100`).
- **Time:** timezone, DST, clock skew, timers, cache TTL, token expiry, certificate validity (`date -u`, `timedatectl`).
- **State:** leftover cache, temp files, stale PID/lock files, migrations, global singletons, order-dependent tests.
- **Resources:** memory pressure, file descriptors (`ulimit -n`), connection pools, disk space, CPU throttling, retries.
- **Network:** DNS, proxy, packet loss, MTU, timeouts, load balancer stickiness (`mtr`, `curl -v`, `ss -ti`).
- **Randomness and data:** unseeded random, hash order, test data differences, unicode/locale, line endings.
- Add correlation IDs to logs, then filter one request across services instead of reading interleaved logs.

### "Works on my machine" checklist

Compare, do not assume: runtime and dependency versions; lockfiles; environment variables and config files; OS, kernel, architecture, libc; current directory and file paths; case sensitivity; line endings (CRLF vs LF); locale (`LC_ALL=C` as a test); timezone; user, umask, permissions; DNS and proxy; certificates and trust store; cached dependencies; container vs host; and whether the process was restarted after the last change.

**macOS / Windows notes:** macOS `script` syntax differs (`script -q /tmp/out ./repro.sh`), `log show --last 10m` replaces `journalctl`, and `sample <pid> 5` captures stacks. On Windows use PowerShell (`$LASTEXITCODE`, `Get-Content`), `Get-WinEvent` for logs, and WSL or Git Bash when a repro script assumes Unix tools; `git bisect run` needs a script Windows can execute directly (`.cmd`, `.ps1`, or a shell script run via Git Bash).

## Solutions

### Safe default

Run the loop in order and keep the log:

1. **Reproduce** with an exact command and record pass/fail rate.
2. **Observe** the full error, logs, versions, and recent changes.
3. **Hypothesize** one cause at a time; predict the outcome first.
4. **Experiment** with the cheapest test; change one variable; record the result.
5. **Bisect** commits (`git bisect run`) or configuration if the change space is large.
6. **Minimize** the repro until the cause is obvious or isolated.
7. **Fix the root cause**, add a regression test, and verify red → green.

Example: an API returns `500` after a deploy. Reproduce with `curl -i` and grab the request ID; `journalctl -u api --since "10 min ago"` shows `column "currency" does not exist`; `git log -p -S currency` finds the migration commit; the migration ran in staging but not production; apply the migration, add a startup check that compares schema version, and add an integration test that runs migrations before the suite.

### Alternatives and trade-offs

- **Pair debugging or rubber-duck explanation.** Explaining the problem line by line to another person (or out loud) often exposes the wrong assumption; costs another person's time.
- **Debugger (`gdb`, `dlv`, `pdb`, `node inspect`).** Best for inspecting state and stepping through logic; slower for timing/race bugs and awkward in production.
- **Temporary instrumentation.** Add structured logs or metrics around the suspect path; fastest in distributed systems; remember to remove or lower the level afterward.
- **Record-replay (`rr`) or deterministic simulation.** Excellent for hard race conditions; setup cost and platform limits.
- **Rebuild the environment from scratch.** Rules out local corruption quickly; can destroy evidence and may not reproduce if the bug is in production config.
- **Revert first, understand later.** The right choice during user impact; still write the failing test afterward so the bug does not return.

## Verify the fix

- The regression test fails on the unfixed code and passes on the fixed code.
- The original reproduction passes repeatedly (for flaky bugs, run the loop 20-30 times or the full stress test).
- The full test suite passes; no new warnings or errors in logs.
- The exact user-visible path works, not just the unit test.
- You can state the root cause in one sentence and why the fix addresses it.

## Rollback and aftercare

- Remove temporary debug logs, flags, breakpoints, added ports, and scratch files; delete worktrees (`git worktree remove /tmp/debug-wt`) and end bisect (`git bisect reset`).
- Clean up sensitive traces: `/tmp/trace.log` may contain tokens or payloads; remove them or redact before sharing.
- Keep the regression test and link it to the bug report or commit message.
- Add monitoring or an assertion for the failure mode if it could recur silently.
- Update the runbook if the fix involved a non-obvious operational step.

## Common mistakes

- **Changing several things at once.** You learn nothing about which change mattered.
- **Fixing the symptom.** Catching the exception, adding a retry, or increasing a timeout hides the cause and creates a new failure mode.
- **Skipping the reproduction.** Without a repro, you cannot know the bug is fixed.
- **Trusting intuition over evidence.** "It must be the cache" is a hypothesis, not a conclusion.
- **Ignoring the last change.** Most regressions come from recent changes, but verify instead of assuming.
- **Not reading the full error.** The first error in the log is usually the cause; the last is often fallout.
- **Leaving debug code behind.** Verbose logs, disabled auth, open profiler ports, or temporary `sleep`s become incidents.
- **Stopping at the first working fix.** If you cannot explain why it worked, it may break again.

## Official documentation

- [Google SRE Book](https://sre.google/sre-book/table-of-contents/) — incident response, postmortems, monitoring and capacity practice.
- [OWASP Top Ten](https://owasp.org/www-project-top-ten/) — security incident and vulnerability context.
- [RFC 2119](https://www.rfc-editor.org/rfc/rfc2119) — normative requirement keywords for runbooks and specs.
- [Official documentation hub](../official-docs/INDEX.md) — curated official links for every domain.

## Related pages

- [Nothing Works: Universal Triage and Error Finder](./nothing-works-triage.md)
- [Incident First 15 Minutes, Escalation, and Asking for Help](./incident-and-escalation.md)
- [Performance Debugging](./performance-debugging.md)
- [git manual](../git/INDEX.md) · [dev manual](../dev/INDEX.md) · [linux manual](../linux/INDEX.md) · [engineering manual](../engineering/INDEX.md)
