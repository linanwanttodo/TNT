import * as fs from "node:fs";
import * as path from "node:path";

import { engineServices } from "../engine/context.js";
import {
  isWithinWorkspace,
  resolveWithinWorkspace,
} from "../permissions/workspacePath.js";
import { TntError, TntErrorReason } from "../util/errors.js";
import { workspaceRoot as currentWorkspaceRoot } from "../util/workspaceScope.js";

import { throwIfAborted } from "./abort.js";
import { formatToolArgument } from "./formatters.js";
import { formatToolError } from "./toolOutput.js";
import { Tool, ToolRunContext, ToolRunResult } from "./types.js";

/**
 * Image generation is opt-in: off unless `TNT_IMAGE_GENERATION=1` (mirroring
 * the Code Mode switch). When enabled it reuses the session's OpenAI-compatible
 * chat endpoint and key, or an explicit TNT_IMAGE_API_BASE/KEY/MODEL pair.
 */
export function isImageGenerationEnabled(): boolean {
  const flag = process.env.TNT_IMAGE_GENERATION;
  return flag === "1" || (flag ?? "").toLowerCase() === "true";
}

const OPENAI_COMPATIBLE = new Set([
  "openai",
  "groq",
  "deepseek",
  "openrouter",
  "together",
  "mistral",
  "xai",
  "lmstudio",
  "ollama",
  "llama.cpp",
  "vllm",
  "sglang",
]);

export interface ImageModelConfig {
  provider?: string;
  apiBase?: string;
  apiKey?: string;
}

export interface ImageEndpoint {
  apiBase?: string;
  apiKey?: string;
  model: string;
}

export const IMAGE_NOT_CONFIGURED =
  "Image generation is not configured. Enable it with TNT_IMAGE_GENERATION=1 and either use an OpenAI-compatible chat model or set TNT_IMAGE_API_BASE and TNT_IMAGE_API_KEY (optionally TNT_IMAGE_MODEL).";

export function resolveImageEndpoint(
  env: NodeJS.ProcessEnv,
  chatModel?: ImageModelConfig,
): ImageEndpoint {
  const provider = chatModel?.provider?.toLowerCase();
  const explicitBase = env.TNT_IMAGE_API_BASE?.trim();
  const apiBase = (
    explicitBase ||
    (provider && OPENAI_COMPATIBLE.has(provider)
      ? chatModel?.apiBase
      : undefined) ||
    (provider === "openai" && chatModel?.apiKey
      ? "https://api.openai.com/v1"
      : undefined) ||
    (provider === "groq" && chatModel?.apiKey
      ? "https://api.groq.com/openai/v1"
      : undefined)
  )?.replace(/\/$/, "");
  // A chat key is only sent to the chat model's own endpoint; an explicit
  // image base is a different origin and needs its own key.
  const apiKey =
    env.TNT_IMAGE_API_KEY || (explicitBase ? undefined : chatModel?.apiKey);
  const model = env.TNT_IMAGE_MODEL?.trim() || "gpt-image-1";
  return { apiBase, apiKey, model };
}

export const generateImageDeps: {
  fetchFn: typeof fetch;
  env: () => NodeJS.ProcessEnv;
  modelState: () => Promise<{ model?: ImageModelConfig | null }>;
} = {
  fetchFn: (...args) => fetch(...args),
  env: () => process.env,
  modelState: async () => {
    try {
      return engineServices().model.getState() as {
        model?: ImageModelConfig | null;
      };
    } catch {
      return {};
    }
  },
};

function imageSaveError(message: string): TntError {
  return new TntError(TntErrorReason.Unspecified, message);
}

const IMAGE_EXTENSIONS: Record<string, string[]> = {
  "image/png": [".png"],
  "image/jpeg": [".jpg", ".jpeg"],
  "image/webp": [".webp"],
};

function writeGeneratedImage(
  bytes: Buffer,
  filepath?: string,
): string | undefined {
  if (!filepath) return undefined;
  const absolute = resolveWithinWorkspace(filepath);
  if (!absolute || !isWithinWorkspace(absolute)) {
    throw imageSaveError(
      `Generated images must be written inside the workspace: ${filepath}`,
    );
  }
  const mime = imageMime(bytes);
  const allowed = IMAGE_EXTENSIONS[mime] ?? [];
  const lower = absolute.toLowerCase();
  if (!allowed.some((extension) => lower.endsWith(extension))) {
    throw imageSaveError(
      `The generated image is ${mime}; use a filepath ending in ${allowed.join(" or ")}.`,
    );
  }
  fs.mkdirSync(path.dirname(absolute), { recursive: true });
  fs.writeFileSync(absolute, bytes);
  return path.relative(currentWorkspaceRoot(), absolute) || absolute;
}

function imageMime(bytes: Buffer): "image/png" | "image/jpeg" | "image/webp" {
  if (bytes.length >= 3 && bytes[0] === 0xff && bytes[1] === 0xd8) {
    return "image/jpeg";
  }
  if (
    bytes.length >= 12 &&
    bytes.subarray(8, 12).toString("latin1") === "WEBP"
  ) {
    return "image/webp";
  }
  return "image/png";
}

const MAX_INLINE_BYTES = 3 * 1024 * 1024;
const MAX_DOWNLOAD_BYTES = 32 * 1024 * 1024;
const MAX_REDIRECTS = 5;
const GENERATION_TIMEOUT_MS = 120_000;

function isPrivateHost(hostname: string): boolean {
  let host = hostname.toLowerCase();
  if (host.startsWith("[") && host.endsWith("]")) host = host.slice(1, -1);
  if (host === "::" || host === "::1" || host === "0.0.0.0") return true;
  if (
    host === "localhost" ||
    host.endsWith(".localhost") ||
    host === "metadata.google.internal" ||
    host === "metadata" ||
    host === "instance-data"
  ) {
    return true;
  }
  const mapped = /^::ffff:(.+)$/.exec(host);
  const candidate = mapped ? mapped[1] : host;
  const v4 = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/.exec(candidate);
  if (v4) {
    const a = Number(v4[1]);
    const b = Number(v4[2]);
    return (
      a === 0 ||
      a === 10 ||
      a === 127 ||
      (a === 100 && b >= 64 && b <= 127) ||
      (a === 169 && b === 254) ||
      (a === 172 && b >= 16 && b <= 31) ||
      (a === 192 && b === 168)
    );
  }
  return /^(?:fc|fd|fe[89ab])[0-9a-f]?:/.test(host);
}

/**
 * Whether an image URL that an endpoint returned can be downloaded. The image
 * endpoint itself is operator-configured, so a same-origin URL is trusted as
 * much as the endpoint; every other download must be HTTPS and must not point
 * at loopback, private or link-local (metadata) addresses.
 */
export function imageUrlRefusal(
  raw: string,
  endpointBase: string,
): string | undefined {
  let url: URL;
  try {
    url = new URL(raw, `${endpointBase.replace(/\/$/, "")}/`);
  } catch {
    return "the image URL is not an absolute URL";
  }
  if (url.protocol !== "https:" && url.protocol !== "http:") {
    return `the image URL uses ${url.protocol.replace(":", "")}`;
  }
  let sameOrigin = false;
  try {
    sameOrigin = url.origin === new URL(endpointBase).origin;
  } catch {
    sameOrigin = false;
  }
  if (sameOrigin) return undefined;
  if (url.protocol !== "https:") {
    return "image URLs from another origin must use https";
  }
  if (isPrivateHost(url.hostname)) {
    return `the image URL points at the private or metadata address ${url.hostname}`;
  }
  return undefined;
}

async function downloadImage(
  rawUrl: string,
  endpointBase: string,
  fetchFn: typeof fetch,
): Promise<Response> {
  let target = rawUrl;
  for (let hop = 0; hop <= MAX_REDIRECTS; hop++) {
    const refusal = imageUrlRefusal(target, endpointBase);
    if (refusal) throw new Error(refusal);
    const response = await fetchFn(target, {
      redirect: "manual",
      signal: AbortSignal.timeout(GENERATION_TIMEOUT_MS),
    });
    if ([301, 302, 303, 307, 308].includes(response.status)) {
      const location = response.headers.get("location");
      if (!location) return response;
      await response.body?.cancel();
      target = new URL(location, target).toString();
      continue;
    }
    return response;
  }
  throw new Error("the image URL redirected too many times");
}

async function readBoundedBody(
  response: Response,
  limit: number,
): Promise<Buffer> {
  const declared = Number(response.headers.get("content-length"));
  if (Number.isFinite(declared) && declared > limit) {
    await response.body?.cancel();
    throw new Error(`the downloaded image is larger than ${limit} bytes`);
  }
  if (!response.body) {
    const bytes = Buffer.from(await response.arrayBuffer());
    if (bytes.length > limit) {
      throw new Error(`the downloaded image is larger than ${limit} bytes`);
    }
    return bytes;
  }
  const reader = response.body.getReader();
  const chunks: Buffer[] = [];
  let total = 0;
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    total += value.byteLength;
    if (total > limit) {
      await reader.cancel();
      throw new Error(`the downloaded image is larger than ${limit} bytes`);
    }
    chunks.push(Buffer.from(value));
  }
  return Buffer.concat(chunks);
}

export const generateImageTool: Tool = {
  name: "GenerateImage",
  displayName: "GenerateImage",
  description: `Generate one image from a prose prompt through an OpenAI-compatible images endpoint and return it inline.
Off by default: the operator enables it with TNT_IMAGE_GENERATION=1 and configures a compatible endpoint. An optional filepath writes a .png, .jpg or .webp copy matching the returned image inside the workspace; the image is returned either way.`,
  parameters: {
    type: "object",
    required: ["prompt"],
    properties: {
      prompt: {
        type: "string",
        description: "What the image should contain, described in prose",
      },
      size: {
        type: "string",
        description: 'Optional image dimensions such as "1024x1024"',
      },
      filepath: {
        type: "string",
        description:
          "Optional workspace path ending in .png, .jpg or .webp to save a copy; the image is returned inline with or without it",
      },
    },
  },
  readonly: false,
  isBuiltIn: true,
  interruptible: "signal",
  preprocess: async (args) => {
    const prompt = typeof args?.prompt === "string" ? args.prompt.trim() : "";
    return {
      args: { ...args, prompt },
      preview: [
        {
          type: "text",
          content: `Will generate an image for ${formatToolArgument(prompt)}`,
        },
      ],
    };
  },
  run: async (
    args: { prompt: string; size?: string; filepath?: string },
    context?: ToolRunContext,
  ): Promise<ToolRunResult> => {
    throwIfAborted(context?.signal);
    const prompt = typeof args.prompt === "string" ? args.prompt.trim() : "";
    if (!prompt) {
      return formatToolError({
        what: "prompt is empty",
        why: "an image request needs a description of what to draw",
        nextStep: "pass a non-empty prompt",
      });
    }
    const env = generateImageDeps.env();
    if (!isImageGenerationEnabled()) {
      return formatToolError({
        what: "image generation is disabled",
        why: "GenerateImage is opt-in and off by default",
        nextStep: "set TNT_IMAGE_GENERATION=1 to enable it for this run",
      });
    }
    const modelState = await generateImageDeps.modelState();
    const chatModel = modelState.model as ImageModelConfig | null | undefined;
    const endpoint = resolveImageEndpoint(env, chatModel ?? undefined);
    if (!endpoint.apiBase) {
      return formatToolError({
        what: "no image endpoint is configured",
        why: IMAGE_NOT_CONFIGURED,
        nextStep:
          "configure an OpenAI-compatible chat model, or set TNT_IMAGE_API_BASE/TNT_IMAGE_API_KEY/TNT_IMAGE_MODEL",
      });
    }
    const body: Record<string, unknown> = {
      model: endpoint.model,
      prompt,
      n: 1,
    };
    if (typeof args.size === "string" && args.size.trim()) {
      body.size = args.size.trim();
    }
    const fetchFn = generateImageDeps.fetchFn;
    try {
      const response = await fetchFn(`${endpoint.apiBase}/images/generations`, {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          ...(endpoint.apiKey
            ? { Authorization: `Bearer ${endpoint.apiKey}` }
            : {}),
        },
        body: JSON.stringify(body),
        signal: AbortSignal.timeout(GENERATION_TIMEOUT_MS),
      });
      if (!response.ok) {
        const detail = (await response.text()).slice(0, 300);
        return formatToolError({
          what: `image generation failed (${response.status})`,
          why: detail || response.statusText,
          nextStep:
            "check that the configured endpoint supports /images/generations and that the model name is valid",
        });
      }
      const json = (await response.json()) as {
        data?: Array<{ b64_json?: string; url?: string }>;
      };
      const item = json.data?.[0];
      let bytes: Buffer | undefined;
      if (item?.b64_json) {
        bytes = Buffer.from(item.b64_json, "base64");
      } else if (item?.url) {
        let imageResponse: Response;
        try {
          imageResponse = await downloadImage(
            item.url,
            endpoint.apiBase,
            fetchFn,
          );
        } catch (error) {
          return formatToolError({
            what: "refused to download the generated image",
            why: error instanceof Error ? error.message : String(error),
            nextStep:
              "configure an endpoint that returns b64_json, or one whose image URLs are on the same origin",
          });
        }
        if (!imageResponse.ok) {
          return formatToolError({
            what: `downloading the generated image failed (${imageResponse.status})`,
            why: "the endpoint returned an image URL that could not be fetched",
            nextStep:
              "retry the generation, or configure an endpoint that returns b64_json",
          });
        }
        try {
          bytes = await readBoundedBody(imageResponse, MAX_DOWNLOAD_BYTES);
        } catch (error) {
          return formatToolError({
            what: "the generated image download was rejected",
            why: error instanceof Error ? error.message : String(error),
            nextStep:
              "retry the generation, or configure an endpoint that returns b64_json",
          });
        }
      }
      if (!bytes || bytes.length === 0) {
        return formatToolError({
          what: "the image endpoint returned no image data",
          why: "the response contained neither b64_json nor a fetchable url",
          nextStep:
            "check the endpoint and model; some models use different response fields",
        });
      }
      const saved = writeGeneratedImage(bytes, args.filepath);
      const mimeType = imageMime(bytes);
      const summary = `Generated an image for ${formatToolArgument(prompt)} (${bytes.length} bytes, model ${endpoint.model})${saved ? `, saved to ${saved}` : ""}.`;
      if (bytes.length > MAX_INLINE_BYTES) {
        return `${summary} The image is too large to attach inline (limit 3 MB); use the saved file instead.`;
      }
      return {
        content: summary,
        images: [{ mimeType, data: bytes.toString("base64") }],
      };
    } catch (error) {
      return formatToolError({
        what: "image generation request failed",
        why: error instanceof Error ? error.message : String(error),
        nextStep:
          "check network access and the configured TNT_IMAGE_API_BASE, then retry",
      });
    }
  },
};
