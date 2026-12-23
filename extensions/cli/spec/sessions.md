# Session files

Status: v2 store implemented 2026-10-23. The legacy flat JSON session is still
read and is migrated on the first write.

## Layout

```
~/.tnt/sessions/<filesystem-name>/
  session.jsonl      # source of truth: header + append-only records
  meta.json          # derived cache for listing; rebuildable from the log
  lock               # writer lease (pid + writer id)
  tool-results/      # oversized tool results
  cache-breaks/      # prefix diff reports
  block-overflow/    # lines the terminal could not show
```

The directory name is the session id when it is filesystem-safe. An id with
`:` (delegated runs) or another unsafe character gets a short content hash so
two ids cannot address the same directory. The real id lives in the header and
in `meta.json`.

`~/.tnt/sessions/sessions.json` is no longer written. It is read only to find
legacy flat files.

## Records

The first line is a header:

```json
{
  "type": "session",
  "version": 2,
  "sessionId": "…",
  "createdAt": "…",
  "cwd": "…",
  "title": "…",
  "source": "cli"
}
```

Every later line is one record:

| Type            | Meaning                                                                 |
| --------------- | ----------------------------------------------------------------------- |
| `message`       | one `ChatHistoryItem`, with a stable `messageId` and `parentId`         |
| `message-patch` | replacement for a message with the same `messageId` (tool state/result) |
| `compaction`    | the visible history after a compaction; earlier bodies stay in the log  |
| `session-info`  | title, mode, model title, usage, goal, output style, prompt profile     |
| `rewind`        | truncate the visible history to a message id, or clear it               |
| `checkout`      | continue from another entry of the tree; optional branch summary        |
| `snapshot`      | last-resort replacement for a diverged/reordered history                |

The log is append-only. A tool result updates its assistant message through a
`message-patch`; a compaction appends a `compaction` record instead of deleting
the messages that were folded away. Loading applies the records in order and
returns the same `Session.history` the live process holds.

## Session tree

`message` records carry a `parentId`, so the log is a tree even though the
projection is one chain: a divergence (an edit after a rewind) appends the new
tail and leaves the abandoned turns in the log as their own branch.

`load` projects the chain only. `readTree` replays the whole log into nodes
without holding every body, which is what `/tree` lists; `pathTo` returns the
entries at one node, and `checkout` moves the conversation there.

A `checkout` record names the entry the conversation continues from, and the
projection rebuilds the history from the tree instead of truncating. The branch
summary a switch writes is an ordinary `message` record whose parent is the
target and whose id the checkout names in `branch`, so the summary is both a
tree node and part of the next request. One switch therefore costs one record
plus, at most, one summary; neither branch is copied and the transcript is not
rewritten.

A node sits behind the last compaction on its chain: `historyAt` keeps the
summary and what it kept, and drops the turns the summary replaced.

`readTree` reads the whole transcript rather than the tail past `snapshot.json`,
because the snapshot carries only the visible chain. Sessions still in the
legacy flat-file format are listed as a chain whose ids are positions
(`msg-legacy-<n>`); the first branch of such a session migrates it, as any other
write does.

## Write path

`ChatHistoryService` is the only writer. It already updates history immutably,
so `updateSessionHistory` can diff the next array against the last projection:
new tail messages become `message` records, changed messages become
`message-patch` records, and a shorter history becomes `rewind` (or a
`snapshot` when the prefix does not match). A compaction is recognised by the
`conversationSummary`/`compactionCheckpoint` item and becomes a `compaction`
record.

`meta.json` is written atomically after the log append. A crash between the two
leaves a valid log with an older cache; listing notices the transcript's newer
mtime and rebuilds the cache.

## Listing and loading

`session/list` and `tnt ls` read `meta.json` instead of opening every
transcript. The cache carries the title, cwd, assistant count, entry count,
first-user-message preview, source, parent link and timestamps. A missing or
stale cache is rebuilt from the header and records.

A corrupt transcript fails closed: the loader raises a `SessionStoreError`
instead of fabricating an empty session. The CLI reports "could not open" and
does not overwrite the file. Malformed trailing lines from a partial append are
skipped.

## Leases

A live writer holds `<session>/lock` (`wx` create, pid + writer id). A second
process gets a clear "already open" error instead of last-writer-wins. A lock
whose pid is gone is stale and is replaced. `session/close` and process exit
release the lease; `session/delete` removes the directory, which removes the
lock too.

## Delete

`session/delete` (and `clearSession`) stop any worker first, then remove the
whole session directory: transcript, metadata, lock, tool results, cache-break
reports and overflow files. Legacy flat files and their old sidecar directories
are removed as well. The legacy index row is filtered best-effort; the source of
truth is the directory.

## Migration

A missing v2 directory falls back to `<id>.json`. The first save writes the v2
log and renames the legacy file to `<id>.json.legacy`. Legacy `sessions.json`
rows remain readable until their flat file is gone.

## Hook contract

`transcript_path` in hook input points at the v2 `session.jsonl` when it exists,
otherwise at the legacy `.json` file. The path is stable for the session.

## Isolation between sessions

One process can serve more than one conversation. The IDE extension host runs
many sessions in one process, and the ACP supervisor starts one worker process
per session. Every store keyed by a session id therefore has to answer for one
session only.

A host names the conversation a turn belongs to with `runWithEngineServices`:
the services it supplies carry the session id, and that id is what the stores
below read. The CLI serves one conversation per process and names it with its
session singleton.

Scoped to the session:

- The task board lists the todos, background jobs, team tasks and delegated
  runs of the session it was asked for. `buildTaskBoard` filters the background
  job service, the subagent ledger and the team-run ledger by that id, and the
  board UI cancels a job with the id of the session that owns it.
- The permission audit trail and the session approval store stamp the session
  the running turn names, so a decision, the approval it belongs to and the
  trail it leaves in stay in one session's filter. A delegated run answers for
  the conversation that spawned it: its approvals and its audit entries belong
  to that conversation, while the run keeps its own session id for the task
  board, background jobs and the subagent ledger.
- The current team run is per session: opening a run in one session does not
  make it the current run of another session in the same process.

Process-wide on purpose, or with a limit that is written down:

- The background job service is one instance per process. Every job carries the
  id of the session that started it, and the model-facing read, refresh and
  cancel paths filter by that id; the unscoped access is the human's own job
  UI and the teardown path.
- The subagent ledger is one file (`subagent-runs.json`) for every session, and
  every entry carries the id of the session that owns the run. The in-process
  read is filtered by that id. The cross-process write is not merged yet: two
  worker processes writing the file at the same time can overwrite each other's
  entries.
- The measured context numbers are keyed by the prompt cache key. A hosted turn
  names the key of its own conversation, so the numbers it measures stay with
  that conversation and two hosted sessions in one process do not read each
  other's.
- File checkpoints are written under the CLI's current session id. The rewind
  that restores them is a CLI surface and reads the same id, so the two agree;
  a hosted session that edits files shares the CLI's checkpoint file.

## Known limits

- One writer per session; concurrent turns are serialized by the lease, not
  merged.
- A `snapshot` record duplicates the visible history when a rewind/reorder
  cannot be expressed as an append. It is rare and keeps correctness over
  compactness.
- `sessions.json` is not repaired; old rows disappear from listings when their
  file is gone.
- Two processes writing the subagent ledger at the same time can overwrite each
  other's entries; the file is per state root, not per session.
