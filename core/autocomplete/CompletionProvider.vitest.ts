import { describe, expect, it, vi } from "vitest";

import { CompletionProvider } from "./CompletionProvider.js";
import type { FimHostSettings } from "./fimSettings.js";

vi.mock("./util/AutocompleteLruCache.js", () => ({
  default: class {
    static async get() {
      return new this();
    }
    async get() {
      return undefined;
    }
    async put() {}
    async close() {}
  },
}));

vi.mock("./snippets/index.js", () => ({
  getAllSnippetsWithoutRace: async () => ({
    rootPathSnippets: [],
    importDefinitionSnippets: [],
    ideSnippets: [],
    recentlyEditedRangeSnippets: [],
    recentlyVisitedRangesSnippets: [],
    diffSnippets: [],
    clipboardSnippets: [],
    recentlyOpenedFileSnippets: [],
    staticSnippet: [],
  }),
}));

function buildProvider(options: {
  hostSettings?: FimHostSettings;
  modelAutocompleteOptions?: Record<string, unknown>;
  streamFim?: () => AsyncGenerator<string>;
}) {
  const streamFim = vi.fn(
    options.streamFim ??
      async function* () {
        yield "1 + 1";
      },
  );
  const llm = {
    model: "fim-test-model",
    title: "fim-test-model",
    providerName: "test",
    underlyingProviderName: "test",
    completionOptions: {},
    autocompleteOptions: options.modelAutocompleteOptions,
    promptTemplates: undefined,
    supportsFim: () => true,
    streamFim,
  } as any;

  const configHandler = {
    loadConfig: async () => ({
      config: {
        tabAutocompleteOptions: {
          useCache: false,
          transform: false,
          debounceDelay: 30,
          maxPromptTokens: 1024,
        },
      },
    }),
  } as any;

  const ide = {
    onDidChangeActiveTextEditor: () => {},
    getWorkspaceDirs: async () => [],
    readFile: async () => "const x = ",
    getRepoName: async () => "repo",
    getUniqueId: async () => "unique",
    getIdeInfo: async () => ({ ideType: "vscode" }),
  } as any;

  const provider = new CompletionProvider(
    configHandler,
    ide,
    async () => llm,
    () => {},
    async () => [],
    options.hostSettings ? () => options.hostSettings : undefined,
  );
  return { provider, streamFim };
}

function input(completionId: string) {
  return {
    completionId,
    filepath: "file:///test.ts",
    pos: { line: 0, character: 10 },
    manuallyPassFileContents: "const x = ",
  } as any;
}

describe("CompletionProvider debounce and cancellation", () => {
  it("rapid consecutive triggers only send one request", async () => {
    const { provider, streamFim } = buildProvider({});
    const controller = new AbortController();
    const outcomes = await Promise.all(
      [0, 1, 2, 3, 4].map((i) =>
        provider.provideInlineCompletionItems(
          input(`rapid-${i}`),
          controller.signal,
        ),
      ),
    );
    expect(streamFim).toHaveBeenCalledTimes(1);
    expect(outcomes.filter(Boolean)).toHaveLength(1);
    expect(outcomes[4]?.completion).toContain("1 + 1");
  });

  it("cancelling during debounce sends nothing and returns undefined", async () => {
    const { provider, streamFim } = buildProvider({});
    const controller = new AbortController();
    const pending = provider.provideInlineCompletionItems(
      input("cancel-debounce"),
      controller.signal,
    );
    controller.abort();
    await expect(pending).resolves.toBeUndefined();
    expect(streamFim).not.toHaveBeenCalled();
  });

  it("cancelling during streaming returns undefined", async () => {
    const controller = new AbortController();
    const { provider } = buildProvider({
      streamFim: async function* () {
        yield "1 + ";
        controller.abort();
        yield "1";
      },
    });
    const outcome = await provider.provideInlineCompletionItems(
      input("cancel-stream"),
      controller.signal,
      true,
    );
    expect(outcome).toBeUndefined();
  });

  it("host settings override config, model options override host", async () => {
    const { provider } = buildProvider({
      hostSettings: { debounceDelayMs: 0, maxPromptTokens: 2048 },
      modelAutocompleteOptions: { maxPromptTokens: 4096 },
    });
    const outcome = await provider.provideInlineCompletionItems(
      input("priority"),
      new AbortController().signal,
      true,
    );
    expect(outcome?.debounceDelay).toBe(0);
    expect(outcome?.maxPromptTokens).toBe(4096);
  });
});
