import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, beforeEach, describe, expect, it } from "vitest";

import {
  canTransition,
  createTurnStateMachine,
  IllegalTurnTransitionError,
  replayTurnLogFile,
  TurnStateMachine,
} from "./turnStateMachine.js";

let dir: string;

beforeEach(() => {
  dir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-turn-fsm-"));
});

afterEach(() => {
  fs.rmSync(dir, { recursive: true, force: true });
});

function logFile(name = "turn.jsonl"): string {
  return path.join(dir, name);
}

describe("turn state machine", () => {
  it("walks a complete turn and emits one state event per transition", () => {
    const transitions: string[] = [];
    const machine = createTurnStateMachine({
      sessionId: "s",
      turnId: "t",
      logFile: logFile(),
      onTransition: (record) =>
        transitions.push(`${record.from}->${record.to}:${record.trigger}`),
    });

    machine.transition("start");
    machine.transition("request_started");
    machine.transition("first_chunk");
    machine.transition("tool_batch_started");
    machine.transition("request_started");
    machine.transition("response_complete");
    machine.transition("turn_completed");

    expect(machine.state).toBe("completed");
    expect(machine.isTerminal).toBe(true);
    expect(transitions).toEqual([
      "created->preparing:start",
      "preparing->requesting:request_started",
      "requesting->streaming:first_chunk",
      "streaming->executing_tools:tool_batch_started",
      "executing_tools->requesting:request_started",
      "requesting->settling:response_complete",
      "settling->completed:turn_completed",
    ]);
  });

  it("rejects an illegal transition without changing state", () => {
    const machine = createTurnStateMachine({
      sessionId: "s",
      turnId: "t",
      logFile: logFile(),
    });
    machine.transition("start");

    expect(() => machine.transition("first_chunk")).toThrow(
      IllegalTurnTransitionError,
    );
    expect(machine.state).toBe("preparing");
    expect(() => machine.transition("turn_completed")).toThrow();
    expect(machine.state).toBe("preparing");
    expect(canTransition("completed", "start")).toBe(false);
    expect(canTransition("created", "start")).toBe(true);
    expect(canTransition("preparing", "start")).toBe(false);
  });

  it("tracks permission and question waits as transitions", () => {
    const machine = createTurnStateMachine({
      sessionId: "s",
      turnId: "t",
      logFile: logFile(),
    });
    machine.transition("start");
    machine.transition("request_started");
    machine.transition("tool_batch_started");
    machine.transition("permission_requested");
    expect(machine.state).toBe("awaiting_permission");
    machine.transition("permission_resolved");
    expect(machine.state).toBe("executing_tools");
    machine.transition("question_requested");
    expect(machine.state).toBe("awaiting_answer");
    machine.transition("question_answered");
    expect(machine.state).toBe("executing_tools");
  });

  it("replays the log to the same final state", () => {
    const file = logFile();
    const machine = createTurnStateMachine({
      sessionId: "s",
      turnId: "t",
      logFile: file,
    });
    machine.transition("start");
    machine.transition("request_started");
    machine.transition("first_chunk");
    machine.transition("turn_interrupted");

    const replay = replayTurnLogFile(file);
    expect(replay.truncated).toBe(false);
    expect(replay.state).toBe("interrupted");
    expect(replay.records.map((record) => record.seq)).toEqual([1, 2, 3, 4]);

    const rebuilt = createTurnStateMachine({
      sessionId: "s",
      turnId: "t",
      logFile: file,
    });
    expect(rebuilt.state).toBe("interrupted");
    expect(rebuilt.isTerminal).toBe(true);
  });

  it("recovers a torn tail left by a crash and closes the turn as failed", () => {
    const file = logFile();
    const machine = createTurnStateMachine({
      sessionId: "s",
      turnId: "t",
      logFile: file,
    });
    machine.transition("start");
    machine.transition("request_started");
    machine.transition("first_chunk");
    fs.appendFileSync(file, '{"seq":4,"from":"streaming","to":"exec');

    const replay = replayTurnLogFile(file);
    expect(replay.truncated).toBe(true);
    expect(replay.state).toBe("streaming");

    const recovered = new TurnStateMachine({
      sessionId: "s",
      turnId: "t",
      logFile: file,
    });
    expect(recovered.state).toBe("streaming");
    expect(recovered.recover()).toBe("failed");
    expect(recovered.isTerminal).toBe(true);

    const after = replayTurnLogFile(file);
    expect(after.state).toBe("failed");
    expect(after.records.at(-1)?.trigger).toBe("crash_recovery");
  });

  it("ignores a recovery call on a terminal log", () => {
    const file = logFile();
    const machine = createTurnStateMachine({
      sessionId: "s",
      turnId: "t",
      logFile: file,
    });
    machine.transition("start");
    machine.transition("request_started");
    machine.transition("first_chunk");
    machine.transition("response_complete");
    machine.transition("turn_completed");

    expect(machine.recover()).toBe("completed");
    expect(replayTurnLogFile(file).records).toHaveLength(5);
  });
});
