import { afterEach, describe, expect, it } from "vitest";

import {
  CommandInputCancelledError,
  CommandInputService,
  CommandInputUnavailableError,
  type CommandInputRequestedEvent,
} from "./CommandInputService.js";

const services: CommandInputService[] = [];

function makeService(): CommandInputService {
  const service = new CommandInputService();
  services.push(service);
  return service;
}

afterEach(() => {
  for (const service of services.splice(0)) {
    service.cancelAll();
    service.removeAllListeners();
  }
});

describe("CommandInputService", () => {
  it("refuses immediately when no surface listens", async () => {
    const service = makeService();
    await expect(
      service.requestInput({ prompt: "Password:", masked: true }),
    ).rejects.toBeInstanceOf(CommandInputUnavailableError);
  });

  it("raises the request and resolves with the typed answer", async () => {
    const service = makeService();
    const requests: CommandInputRequestedEvent[] = [];
    const answered: string[] = [];
    service.on("inputRequested", (event) => requests.push(event));
    service.on("inputAnswered", (event) => answered.push(event.requestId));

    const pending = service.requestInput({
      prompt: "[sudo] password for lin:",
      masked: true,
      command: "sudo apt upgrade",
    });
    expect(requests).toHaveLength(1);
    expect(requests[0]).toMatchObject({
      prompt: "[sudo] password for lin:",
      masked: true,
      command: "sudo apt upgrade",
    });
    expect(service.getState().pendingInput?.requestId).toBe(
      requests[0].requestId,
    );

    expect(service.answerInput(requests[0].requestId, "s3cret")).toBe(true);
    await expect(pending).resolves.toBe("s3cret");
    expect(answered).toEqual([requests[0].requestId]);
    expect(service.getState().pendingInput).toBeNull();
    // A second answer cannot resolve a settled request.
    expect(service.answerInput(requests[0].requestId, "again")).toBe(false);
  });

  it("never exposes the answer in events or state", async () => {
    const service = makeService();
    const seen: string[] = [];
    service.on("inputRequested", (event) => seen.push(JSON.stringify(event)));
    service.on("inputAnswered", (event) => seen.push(JSON.stringify(event)));
    service.on("inputCancelled", (event) => seen.push(JSON.stringify(event)));

    const pending = service.requestInput({ prompt: "Password:", masked: true });
    const request = service.getState().pendingInput!;
    service.answerInput(request.requestId, "hunter2");
    await pending;

    expect(seen.join("\n")).not.toContain("hunter2");
    expect(JSON.stringify(service.getState())).not.toContain("hunter2");
  });

  it("cancel rejects with a cancellation error and clears state", async () => {
    const service = makeService();
    const cancelled: string[] = [];
    service.on("inputRequested", () => undefined);
    service.on("inputCancelled", (event) => cancelled.push(event.requestId));

    const pending = service.requestInput({
      prompt: "Proceed?",
      masked: false,
    });
    const request = service.getState().pendingInput!;
    expect(service.cancelInput(request.requestId)).toBe(true);

    await expect(pending).rejects.toBeInstanceOf(CommandInputCancelledError);
    expect(cancelled).toEqual([request.requestId]);
    expect(service.getState().pendingInput).toBeNull();
    expect(service.cancelInput(request.requestId)).toBe(false);
  });

  it("an aborted turn signal rejects the pending prompt", async () => {
    const service = makeService();
    service.on("inputRequested", () => undefined);
    const controller = new AbortController();

    const pending = service.requestInput(
      { prompt: "Password:", masked: true },
      controller.signal,
    );
    controller.abort();

    await expect(pending).rejects.toBeInstanceOf(CommandInputCancelledError);
  });

  it("shows a second prompt only after the first one settles", async () => {
    const service = makeService();
    const requested: string[] = [];
    service.on("inputRequested", (event) => requested.push(event.requestId));

    const first = service.requestInput({ prompt: "First:", masked: false });
    const second = service.requestInput({ prompt: "Second:", masked: false });
    expect(requested).toHaveLength(1);
    expect(service.getState().pendingInput?.prompt).toBe("First:");

    service.answerInput(requested[0], "one");
    await expect(first).resolves.toBe("one");
    expect(requested).toHaveLength(2);
    expect(service.getState().pendingInput?.prompt).toBe("Second:");

    service.answerInput(requested[1], "two");
    await expect(second).resolves.toBe("two");
    expect(service.getState().pendingInput).toBeNull();
  });

  it("cancels every pending prompt on cancelAll", async () => {
    const service = makeService();
    service.on("inputRequested", () => undefined);

    const first = service.requestInput({ prompt: "Proceed?", masked: false });
    const second = service.requestInput({ prompt: "Name:", masked: false });
    service.cancelAll();

    await expect(first).rejects.toBeInstanceOf(CommandInputCancelledError);
    await expect(second).rejects.toBeInstanceOf(CommandInputCancelledError);
  });
});
