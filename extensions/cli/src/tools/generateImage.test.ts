import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";

import { serviceContainer } from "core/services/ServiceContainer.js";
import { SERVICE_NAMES } from "core/services/types.js";
import {
  generateImageDeps,
  generateImageTool,
  isImageGenerationEnabled,
  resolveImageEndpoint,
} from "core/tools/generateImage.js";
import { getAllAvailableTools } from "core/tools/registry.js";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

const originalEnv = { ...process.env };
const originalFetch = generateImageDeps.fetchFn;
const originalModelState = generateImageDeps.modelState;

let dir: string;

beforeEach(() => {
  dir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-image-"));
  serviceContainer.registerValue(SERVICE_NAMES.MODEL, {
    model: { name: "test-model" },
  } as never);
  serviceContainer.registerValue(SERVICE_NAMES.MCP, {
    connections: [],
    tools: [],
  } as never);
});

afterEach(() => {
  process.env = { ...originalEnv };
  generateImageDeps.fetchFn = originalFetch;
  generateImageDeps.modelState = originalModelState;
  fs.rmSync(dir, { recursive: true, force: true });
});

describe("image generation configuration", () => {
  it("is disabled by default", () => {
    expect(isImageGenerationEnabled()).toBe(false);
  });

  it("reuses an OpenAI-compatible chat endpoint and key", () => {
    const endpoint = resolveImageEndpoint(
      {},
      {
        provider: "openai",
        apiBase: "https://api.openai.com/v1/",
        apiKey: "k",
      },
    );
    expect(endpoint).toEqual({
      apiBase: "https://api.openai.com/v1",
      apiKey: "k",
      model: "gpt-image-1",
    });
  });

  it("keeps an explicit image base's key separate from the chat key", () => {
    const endpoint = resolveImageEndpoint(
      { TNT_IMAGE_API_BASE: "http://localhost:9000/v1/" },
      {
        provider: "openai",
        apiBase: "https://api.openai.com/v1",
        apiKey: "chat-key",
      },
    );
    expect(endpoint.apiBase).toBe("http://localhost:9000/v1");
    expect(endpoint.apiKey).toBeUndefined();
  });
});

describe("GenerateImage", () => {
  it("stays out of the offered tools until the opt-in is set", async () => {
    const off = (await getAllAvailableTools(false, true)).map((t) => t.name);
    expect(off).not.toContain("GenerateImage");

    process.env.TNT_IMAGE_GENERATION = "1";
    const on = (await getAllAvailableTools(false, true)).map((t) => t.name);
    expect(on).toContain("GenerateImage");
  });

  it("refuses to run while disabled", async () => {
    const result = await generateImageTool.run!({ prompt: "a red cube" });
    expect(String(result)).toContain("disabled");
  });

  it("calls the images endpoint and returns the image inline", async () => {
    process.env.TNT_IMAGE_GENERATION = "1";
    process.env.TNT_IMAGE_API_BASE = "https://example.test/v1";
    process.env.TNT_IMAGE_API_KEY = "secret";
    process.env.TNT_IMAGE_MODEL = "dall-e-3";
    const png = Buffer.from("89504e470d0a1a0a", "hex");
    const calls: Array<{ url: string; init: any }> = [];
    generateImageDeps.fetchFn = (async (url: any, init: any) => {
      calls.push({ url: String(url), init });
      return new Response(
        JSON.stringify({ data: [{ b64_json: png.toString("base64") }] }),
        { status: 200, headers: { "Content-Type": "application/json" } },
      );
    }) as typeof fetch;

    const result = await generateImageTool.run!({ prompt: "a red cube" });

    expect(calls[0].url).toBe("https://example.test/v1/images/generations");
    expect(calls[0].init.headers.Authorization).toBe("Bearer secret");
    expect(JSON.parse(calls[0].init.body)).toMatchObject({
      model: "dall-e-3",
      prompt: "a red cube",
      n: 1,
    });
    expect(typeof result).toBe("object");
    if (typeof result === "string") return;
    expect(result.images?.[0].mimeType).toBe("image/png");
    expect(result.images?.[0].data).toBe(png.toString("base64"));
  });

  it("downloads a url response and writes the requested workspace file", async () => {
    process.env.TNT_IMAGE_GENERATION = "1";
    process.env.TNT_IMAGE_API_BASE = "https://example.test/v1";
    const png = Buffer.from("89504e470d0a1a0a", "hex");
    let call = 0;
    generateImageDeps.fetchFn = (async (url: any) => {
      call++;
      if (String(url).endsWith("/images/generations")) {
        return new Response(
          JSON.stringify({ data: [{ url: "https://cdn.example.test/x.png" }] }),
          { status: 200, headers: { "Content-Type": "application/json" } },
        );
      }
      return new Response(png, { status: 200 });
    }) as typeof fetch;

    const originalCwd = process.cwd();
    process.chdir(dir);
    try {
      const result = await generateImageTool.run!({
        prompt: "a cat",
        filepath: "out/cat.png",
      });
      expect(call).toBe(2);
      const content = (
        typeof result === "string" ? result : result.content
      ).replace(/\\/g, "/");
      expect(content).toContain("saved to out/cat.png");
      expect(fs.existsSync(path.join(dir, "out/cat.png"))).toBe(true);
      expect(fs.readFileSync(path.join(dir, "out/cat.png"))).toEqual(png);
    } finally {
      process.chdir(originalCwd);
    }
  });

  it("reports a failed endpoint clearly", async () => {
    process.env.TNT_IMAGE_GENERATION = "1";
    process.env.TNT_IMAGE_API_BASE = "https://example.test/v1";
    generateImageDeps.fetchFn = (async () =>
      new Response("model not found", { status: 404 })) as typeof fetch;

    const result = await generateImageTool.run!({ prompt: "a cat" });

    expect(String(result)).toContain("image generation failed (404)");
    expect(String(result)).toContain("model not found");
  });
});
