import {
  backgroundSubagentRunCount,
  clearBackgroundSubagentRegistry,
  registerBackgroundSubagentRun,
} from "core/subagent/backgroundRuns.js";
import {
  afterEach,
  describe,
  expect,
  it,
  vi,
  type MockedFunction,
} from "vitest";

import { messageQueue, type QueuedMessage } from "../stream/messageQueue.js";

import { TurnRunnerService, type RunTurn } from "./TurnRunnerService.js";

// Short intervals so idle loops expire quickly between tests.
const fastOptions = { pollIntervalMs: 5, idleTimeoutMs: 50 };

const liveRunners: TurnRunnerService[] = [];

function createRunner() {
  const runner = new TurnRunnerService(fastOptions);
  liveRunners.push(runner);
  return runner;
}

afterEach(async () => {
  messageQueue.clearMessages();
  clearBackgroundSubagentRegistry();
  for (const runner of liveRunners) {
    await vi.waitFor(() => expect(runner.isRunning()).toBe(false));
  }
  liveRunners.length = 0;
});

describe("TurnRunnerService", () => {
  it("drains an enqueued message when the runner is idle", async () => {
    const runner = createRunner();
    await messageQueue.enqueueMessage("first prompt");

    const runTurn: MockedFunction<RunTurn> = vi.fn(
      async (_message: QueuedMessage, _signal: AbortSignal) => {},
    );
    runner.startDraining(runTurn);

    await vi.waitFor(() => expect(runTurn).toHaveBeenCalledTimes(1));
    const [queued, signal] = runTurn.mock.calls[0];
    expect(queued.message).toBe("first prompt");
    expect(signal instanceof AbortSignal).toBe(true);
  });

  it("keeps draining messages enqueued during a running turn", async () => {
    const runner = createRunner();
    let releaseFirst: () => void = () => {};
    const firstTurn = new Promise<void>((resolve) => {
      releaseFirst = resolve;
    });

    await messageQueue.enqueueMessage("first prompt");
    const runTurn: MockedFunction<RunTurn> = vi
      .fn()
      .mockImplementationOnce(() => firstTurn)
      .mockResolvedValue(undefined);
    runner.startDraining(runTurn);

    await vi.waitFor(() => expect(runTurn).toHaveBeenCalledTimes(1));
    await messageQueue.enqueueMessage("second prompt");
    releaseFirst();

    await vi.waitFor(() => expect(runTurn).toHaveBeenCalledTimes(2));
    expect(runTurn.mock.calls[1][0].message).toBe("second prompt");
    expect(runner.isRunning()).toBe(true);
  });

  it("requestStop aborts the running turn and the runner goes idle", async () => {
    const runner = createRunner();
    let observedAborted: boolean | undefined;
    const runTurn: RunTurn = vi.fn(
      (_message: QueuedMessage, signal: AbortSignal) =>
        new Promise<void>((_resolve, reject) => {
          signal.addEventListener("abort", () => {
            observedAborted = signal.aborted;
            reject(new Error("aborted"));
          });
        }),
    );

    await messageQueue.enqueueMessage("stoppable prompt");
    runner.startDraining(runTurn);
    await vi.waitFor(() => expect(runTurn).toHaveBeenCalledTimes(1));

    runner.requestStop();

    expect(observedAborted).toBe(true);
    await vi.waitFor(() => expect(runner.isRunning()).toBe(false));
  });

  it("requestStop is a no-op when no turn is running", () => {
    const runner = createRunner();
    expect(() => runner.requestStop()).not.toThrow();
    expect(runner.isRunning()).toBe(false);
  });

  it("startDraining is idempotent while a loop is live", async () => {
    const runner = createRunner();
    await messageQueue.enqueueMessage("only prompt");
    const runTurn: MockedFunction<RunTurn> = vi.fn(
      async (_message: QueuedMessage, _signal: AbortSignal) => {},
    );

    runner.startDraining(runTurn);
    runner.startDraining(runTurn);
    runner.startDraining(runTurn);

    await vi.waitFor(() => expect(runTurn).toHaveBeenCalledTimes(1));
    expect(runner.isRunning()).toBe(true);

    await messageQueue.enqueueMessage("follow-up");
    await vi.waitFor(() => expect(runTurn).toHaveBeenCalledTimes(2));
    expect(runTurn.mock.calls.map(([message]) => message.message)).toEqual([
      "only prompt",
      "follow-up",
    ]);
  });

  it("requestStop notifies registered listeners and unsubscribing removes them", async () => {
    const runner = createRunner();
    const listener = vi.fn();
    const unsubscribe = runner.onStopRequest(listener);

    await messageQueue.enqueueMessage("interruptible prompt");
    runner.startDraining(
      (_message, signal) =>
        new Promise<void>((_resolve, reject) => {
          signal.addEventListener("abort", () => reject(new Error("aborted")));
        }),
    );
    await vi.waitFor(() => expect(runner.isRunning()).toBe(true));

    runner.requestStop();

    expect(listener).toHaveBeenCalledTimes(1);
    await vi.waitFor(() => expect(runner.isRunning()).toBe(false));

    unsubscribe();
    await messageQueue.enqueueMessage("second prompt");
    runner.startDraining(async () => {});
    await vi.waitFor(() => expect(runner.isRunning()).toBe(true));

    runner.requestStop();
    expect(listener).toHaveBeenCalledTimes(1);
  });

  it("requestStop drops queued messages so no new turn starts after a stop", async () => {
    const runner = createRunner();
    const ran: string[] = [];
    await messageQueue.enqueueMessage("first prompt");
    runner.startDraining(
      (message, signal) =>
        new Promise<void>((_resolve, reject) => {
          ran.push(message.message);
          signal.addEventListener("abort", () => {
            ran.push("first-aborted");
            reject(new Error("aborted"));
          });
        }),
    );
    await vi.waitFor(() => expect(ran).toEqual(["first prompt"]));
    await messageQueue.enqueueMessage("second queued");

    runner.requestStop();

    await vi.waitFor(() => expect(runner.isRunning()).toBe(false));
    expect(ran).toEqual(["first prompt", "first-aborted"]);
  });

  it("requestStop stops the session's background runs, even with no turn running", () => {
    const runner = createRunner();
    const stopMine = vi.fn(() => true);
    const stopTheirs = vi.fn(() => true);
    registerBackgroundSubagentRun("run-1", "session-1", stopMine);
    registerBackgroundSubagentRun("run-2", "session-2", stopTheirs);

    // No turn in flight: this is the cross-turn case, where the run was
    // dispatched turns ago and only the registry still knows about it.
    runner.requestStop("session-1");

    expect(stopMine).toHaveBeenCalledTimes(1);
    expect(stopTheirs).not.toHaveBeenCalled();
    expect(backgroundSubagentRunCount("session-2")).toBe(1);

    runner.requestStop();
    expect(stopTheirs).toHaveBeenCalledTimes(1);
    expect(backgroundSubagentRunCount()).toBe(0);
  });
});
