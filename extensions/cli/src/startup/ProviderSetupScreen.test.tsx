import { setLocale } from "core/i18n/index.js";
import { render } from "ink-testing-library";
import React from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  pressUntil,
  pressUntilMet,
  typeIntoField,
} from "../../test-utils/renderPress.js";
import { KeypressProvider } from "../ui/contexts/KeypressContext.js";

const loginOpenCodeMock = vi.hoisted(() => vi.fn());
vi.mock("core/auth/opencodeLogin.js", () => ({
  loginOpenCodeConsole: loginOpenCodeMock,
}));

import { ProviderSetupScreen } from "./ProviderSetupScreen.js";

const tick = (ms = 50) => new Promise((r) => setTimeout(r, ms));

const mounted: { unmount: () => void }[] = [];

beforeEach(() => {
  // Every assertion below names the English copy the screen prints.
  setLocale("en");
});

afterEach(() => {
  for (const tree of mounted) tree.unmount();
  mounted.length = 0;
});

function renderScreen(
  complete: (setup: unknown) => void | Promise<void> = () => {},
) {
  const onComplete = vi.fn(complete);
  const onCancel = vi.fn();
  // The screen reads keys through the app's parser, so the provider that
  // owns the parser has to be mounted, as it is in both real entry points.
  const tree = render(
    <KeypressProvider>
      <ProviderSetupScreen onComplete={onComplete} onCancel={onCancel} />
    </KeypressProvider>,
  );
  mounted.push(tree);
  return { tree, onComplete, onCancel };
}

/** One write, one wait: the screen moves on its own after the chunk. */
async function waitForFrame(
  tree: ReturnType<typeof render>,
  predicate: (frame: string) => boolean,
  // The screen renders on a timer, so the wait is a poll rather than a
  // promise. Under a loaded runner (the coverage floor runs the whole suite
  // in parallel) five seconds was not always enough for the next frame, and
  // the failure looked like a broken screen rather than a slow one.
  timeoutMs = 20_000,
) {
  const deadline = Date.now() + timeoutMs;
  while (!predicate(tree.lastFrame() ?? "")) {
    if (Date.now() >= deadline) {
      throw new Error(`timed out waiting for the next step`);
    }
    await new Promise((resolve) => setTimeout(resolve, 10));
  }
}

/**
 * Enter and the protocol digits set state absolutely, so a lost one is simply
 * sent again. Typed text appends, so it is typed through `typeIntoField`, which
 * clears the field before a retry instead of doubling what is in it.
 */
describe("ProviderSetupScreen", () => {
  it("collects protocol, base URL, key and model in one box", async () => {
    const { tree, onComplete } = renderScreen();

    await pressUntil(tree, "6", (frame) => frame.includes("❯ 6)"));
    await pressUntil(tree, "\r", (frame) => frame.includes("Base URL"));
    // The URL is prefilled for the preset: the reader sees it and presses
    // Enter to accept, or types to replace it.
    expect(tree.lastFrame() ?? "").toContain("http://localhost:11434/v1/");

    // Clear the prefilled URL and type a custom one.
    tree.stdin.write("\u0015"); // Ctrl+U clears the field.
    await tick(50);
    tree.stdin.write("http://127.0.0.1:8080/v1");
    await tick(50);
    await pressUntil(tree, "\r", (frame) => frame.includes("API key"));

    await typeIntoField(tree, "sk-local-key", (frame) =>
      frame.includes("*".repeat("sk-local-key".length)),
    );
    expect(tree.lastFrame() ?? "").not.toContain("sk-local-key");
    await pressUntil(tree, "\r", (frame) => frame.includes("Model name"));

    await typeIntoField(tree, "qwen2.5-coder");
    await pressUntilMet(tree, "\r", () => onComplete.mock.calls.length > 0);

    expect(onComplete).toHaveBeenCalledWith({
      protocol: "openai-compatible",
      apiBase: "http://127.0.0.1:8080/v1",
      apiKey: "sk-local-key",
      model: "qwen2.5-coder",
    });
  });

  it("requires an explicit protocol choice", async () => {
    const { tree } = renderScreen();

    await pressUntil(tree, "\r", (frame) =>
      frame.includes("Choose a protocol before continuing"),
    );
  });

  // The hint under the list tells the reader to pick with the arrows. The
  // screen used to keep the arrow choice only in React state, while Enter read
  // the synchronous ref the digit keys write, so the instructed path always
  // answered "Choose a protocol before continuing."
  it("selects a protocol with the arrow keys", async () => {
    const { tree } = renderScreen();

    // The first row is the custom endpoint, so one step down lands on it.
    await pressUntil(tree, "\u001b[B", (frame) => frame.includes("❯ 1)"));
    await pressUntil(tree, "\u001b[B", (frame) => frame.includes("❯ 2)"));
    await pressUntil(tree, "\r", (frame) => frame.includes("Base URL"));
    expect(tree.lastFrame() ?? "").not.toContain(
      "Choose a protocol before continuing",
    );
  });

  it("keeps the key step open when the key is empty", async () => {
    const { tree, onComplete } = renderScreen();

    await pressUntil(tree, "2", (frame) => frame.includes("❯ 2)"));
    await pressUntil(tree, "\r", (frame) => frame.includes("Base URL"));
    await pressUntil(tree, "\r", (frame) => frame.includes("API key"));
    await pressUntil(tree, "\r", (frame) =>
      frame.includes("API key is required"),
    );

    expect(onComplete).not.toHaveBeenCalled();

    await typeIntoField(tree, "sk-test", (frame) =>
      frame.includes("*".repeat("sk-test".length)),
    );
    await pressUntil(tree, "\r", (frame) => frame.includes("Model name"));
    await pressUntilMet(tree, "\r", () => onComplete.mock.calls.length > 0);

    expect(onComplete).toHaveBeenCalledWith(
      expect.objectContaining({ apiKey: "sk-test", model: "gpt-4.1" }),
    );
  });

  it("cancels on Escape", async () => {
    const { tree, onCancel, onComplete } = renderScreen();

    await pressUntilMet(tree, "\u001b", () => onCancel.mock.calls.length > 0);

    expect(onCancel).toHaveBeenCalledOnce();
    expect(onComplete).not.toHaveBeenCalled();
  });

  // The report that started this fix: at the API-key step Escape did nothing,
  // because the screen read keys with a parser that could not see Escape once
  // the terminal had negotiated a richer keyboard protocol. Escape has to
  // cancel from every step, including the middle of a field.
  it("cancels on Escape from the API-key step", async () => {
    const { tree, onCancel, onComplete } = renderScreen();

    await pressUntil(tree, "2", (frame) => frame.includes("❯ 2)"));
    await pressUntil(tree, "\r", (frame) => frame.includes("Base URL"));
    await pressUntil(tree, "\r", (frame) => frame.includes("API key"));

    tree.stdin.write("\u001b");
    await pressUntilMet(tree, "\u001b", () => onCancel.mock.calls.length > 0);

    expect(onCancel).toHaveBeenCalledOnce();
    expect(onComplete).not.toHaveBeenCalled();
  });

  it("takes typed text and Enter delivered in one read", async () => {
    const { tree } = renderScreen();

    await pressUntil(tree, "2", (frame) => frame.includes("❯ 2)"));
    await pressUntil(tree, "\r", (frame) => frame.includes("Base URL"));

    tree.stdin.write("http://127.0.0.1:9000/v1\r");
    await waitForFrame(tree, (frame) => frame.includes("API key"));
  });

  // The reported failure: the model was not saved and the screen closed with
  // nothing on it. A rejected write now leaves the box and the reason on it.
  it("keeps the box open and shows why saving failed", async () => {
    const { tree, onComplete } = renderScreen(async () => {
      throw new Error("provider rejected the key");
    });

    await pressUntil(tree, "6", (frame) => frame.includes("❯ 6)"));
    await pressUntil(tree, "\r", (frame) => frame.includes("Base URL"));
    await pressUntil(tree, "\r", (frame) => frame.includes("API key"));
    await typeIntoField(tree, "sk-test", (frame) =>
      frame.includes("*".repeat("sk-test".length)),
    );
    await pressUntil(tree, "\r", (frame) => frame.includes("Model name"));
    await typeIntoField(tree, "qwen2.5-coder");

    const frame = await pressUntil(tree, "\r", (next) =>
      next.includes("Saving the model failed"),
    );

    expect(onComplete).toHaveBeenCalledWith(
      expect.objectContaining({ model: "qwen2.5-coder" }),
    );
    expect(frame).toContain("provider rejected the key");
  });

  it("skips the API key step for the OpenCode Zen free tier", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(
        async () =>
          new Response(JSON.stringify({ data: [{ id: "big-pickle" }] }), {
            status: 200,
          }),
      ),
    );
    try {
      const { tree, onComplete } = renderScreen();
      await pressUntil(tree, "9", (frame) => frame.includes("❯ 9)"));
      await pressUntil(tree, Array(8).fill("\u001b[B"), (frame) =>
        frame.includes("❯ 17)"),
      );
      await pressUntil(tree, "\r", (frame) => frame.includes("Base URL"));
      await pressUntil(tree, "\r", (frame) => frame.includes("Model name"));

      await typeIntoField(tree, "big-pickle");
      await pressUntilMet(tree, "\r", () => onComplete.mock.calls.length > 0);

      expect(onComplete).toHaveBeenCalledWith({
        protocol: "opencode-zen-preset",
        apiBase: "https://opencode.ai/zen/v1",
        apiKey: "",
        model: "big-pickle",
      });
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it("starts the OpenCode Go device login on an empty key", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(
        async () =>
          new Response(JSON.stringify({ data: [{ id: "kimi-k3" }] }), {
            status: 200,
          }),
      ),
    );
    loginOpenCodeMock.mockImplementation(
      async (options?: {
        onDeviceCode?: (info: {
          userCode: string;
          verificationUrl: string;
        }) => void;
      }) => {
        options?.onDeviceCode?.({
          userCode: "CODE-1",
          verificationUrl: "https://opencode.ai/console/device",
        });
        await new Promise((resolve) => setTimeout(resolve, 20));
        return {
          accessToken: "token-1",
          refreshToken: "refresh-1",
          expiresAt: Date.now() + 3600_000,
          server: "https://opencode.ai/console",
        };
      },
    );
    try {
      const { tree, onComplete } = renderScreen();
      await pressUntil(tree, "9", (frame) => frame.includes("❯ 9)"));
      await pressUntil(tree, Array(9).fill("\u001b[B"), (frame) =>
        frame.includes("❯ 18)"),
      );
      await pressUntil(tree, "\r", (frame) => frame.includes("Base URL"));
      await pressUntil(tree, "\r", (frame) =>
        frame.includes("sign in with OpenCode Go"),
      );
      await pressUntil(tree, "\r", (frame) => frame.includes("Model name"));

      await typeIntoField(tree, "kimi-k3");
      await pressUntilMet(tree, "\r", () => onComplete.mock.calls.length > 0);

      expect(loginOpenCodeMock).toHaveBeenCalledOnce();
      expect(onComplete).toHaveBeenCalledWith(
        expect.objectContaining({
          protocol: "opencode-go-preset",
          apiKey: "token-1",
          model: "kimi-k3",
        }),
      );
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it("takes a bare newline as Enter", async () => {
    const { tree } = renderScreen();

    await pressUntil(tree, "2", (frame) => frame.includes("❯ 2)"));
    // A single stdin write can be swallowed on a loaded Windows runner. Re-send
    // the bare newline through the same delivery loop the other cases use: the
    // assertion stays "a lone \n acts as Enter", not "a burst of keys does".
    await pressUntil(tree, "\n", (frame) => frame.includes("Base URL"), {
      attempts: 5,
    });
  });
});
