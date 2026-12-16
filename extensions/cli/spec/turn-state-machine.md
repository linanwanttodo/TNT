# Turn state machine

Every agent turn runs inside an explicit state machine
(`packages/engine/src/loop/turnStateMachine.ts`). The stream loop still owns
its request/response iteration, but each externally visible boundary is a
recorded transition: start, request, streaming, tool batch, permission and
question waits, compaction, completion, interrupt or failure.

## States

- `created` - no work yet; the log exists before the first event.
- `preparing` - turn started, snapshot and tools being prepared.
- `requesting` - waiting on the model request.
- `streaming` - receiving model output.
- `executing_tools` - running a tool batch.
- `awaiting_permission` - waiting for a permission decision.
- `awaiting_answer` - waiting for an AskQuestion answer.
- `compacting` - compacting history.
- `settling` - response finished, final event pending.
- `completed` / `interrupted` / `failed` - terminal states; no outgoing edge.

## Transitions

| from                  | trigger                | to                    |
| --------------------- | ---------------------- | --------------------- |
| `created`             | `start`                | `preparing`           |
| `preparing`           | `request_started`      | `requesting`          |
| `requesting`          | `first_chunk`          | `streaming`           |
| `requesting`          | `tool_batch_started`   | `executing_tools`     |
| `requesting`          | `response_complete`    | `settling`            |
| `streaming`           | `tool_batch_started`   | `executing_tools`     |
| `streaming`           | `response_complete`    | `settling`            |
| `streaming`           | `compaction_started`   | `compacting`          |
| `executing_tools`     | `permission_requested` | `awaiting_permission` |
| `executing_tools`     | `question_requested`   | `awaiting_answer`     |
| `executing_tools`     | `tool_batch_started`   | `executing_tools`     |
| `executing_tools`     | `request_started`      | `requesting`          |
| `executing_tools`     | `response_complete`    | `settling`            |
| `awaiting_permission` | `permission_resolved`  | `executing_tools`     |
| `awaiting_permission` | `tool_batch_started`   | `executing_tools`     |
| `awaiting_answer`     | `question_answered`    | `executing_tools`     |
| `awaiting_answer`     | `tool_batch_started`   | `executing_tools`     |
| `compacting`          | `compaction_finished`  | `requesting`          |
| `compacting`          | `response_complete`    | `settling`            |
| `settling`            | `turn_completed`       | `completed`           |
| any active state      | `turn_interrupted`     | `interrupted`         |
| any active state      | `turn_failed`          | `failed`              |
| any active state      | `crash_recovery`       | `failed`              |

An edge not in this table is rejected with `IllegalTurnTransitionError` and
leaves the state unchanged.

## Events and log

- Each transition emits a `turn.state` agent event carrying `from`, `to` and
  `trigger`; surfaces that only render semantic events can ignore it.
- Each transition is appended as one JSON object per line to
  `<session-root>/turns/<turnId>.jsonl` with `seq`, `timestamp`, `from`, `to`
  and `trigger`. Records are never rewritten except to drop a torn trailing
  line left by a crash.
- `replayTurnLogFile()` returns the last committed state and records. A turn
  constructed from a log with a torn tail repairs the tail, then `recover()`
  moves a non-terminal phase to `failed` with the `crash_recovery` trigger;
  a terminal log is left untouched.
- Controller mapping: `turn.started` -> `start`; before the stream call ->
  `request_started`; first content/reasoning delta -> `first_chunk`;
  `tool.started` -> `tool_batch_started`; `permission.requested` ->
  `permission_requested`; `question.requested`/`question.answered` ->
  `question_requested`/`question_answered`; compaction events ->
  `compaction_started`/`compaction_finished`; completion -> `response_complete`
  then `turn_completed`; truncation/abort -> `turn_interrupted`; stream error
  -> `turn_failed`.
