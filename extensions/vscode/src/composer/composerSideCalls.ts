import type { ILLM, ModelDescription } from "core";
import { listVoiceModels, transcribeAudio } from "core/util/voice";
import { llmApiFor } from "../engine/VsCodeEngineHost";

/**
 * Composer side calls: voice transcription, transcript polish, prompt
 * optimization and next-step ghost suggestions.
 *
 * These are independent lightweight requests. They never enter the main
 * conversation history, so they cannot disturb the main thread's prompt
 * cache, and they prefer a fast model role (autocomplete / summarize)
 * over the chat model when one is configured.
 */

/** Whisper-compatible endpoints cap uploads around 25 MB. */
export const MAX_TRANSCRIPTION_BYTES = 25 * 1024 * 1024;
export const TRANSCRIPTION_TIMEOUT_MS = 60_000;

export interface ComposerSideCallDeps {
  /** Selected models by role from the loaded config. */
  selectedModelByRole: Partial<
    Record<"chat" | "autocomplete" | "summarize" | "apply" | "edit", ILLM>
  >;
  env?: NodeJS.ProcessEnv;
  fetchFn?: typeof fetch;
  /** Injectable for tests; defaults to the core local Whisper runtime. */
  localTranscribe?: (wavBase64: string, model: string) => Promise<string>;
  localModelDownloaded?: (model: string) => boolean;
  /** Injectable for tests. */
  transcriptionTimeoutMs?: number;
  maxTranscriptionBytes?: number;
}

function withTimeout<T>(
  promise: Promise<T>,
  timeoutMs: number,
  label: string,
): Promise<T> {
  return Promise.race([
    promise,
    new Promise<never>((_, reject) =>
      setTimeout(
        () => reject(new Error(`${label} timed out after ${timeoutMs}ms`)),
        timeoutMs,
      ),
    ),
  ]);
}

const OPENAI_COMPATIBLE_PROVIDERS = new Set([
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

export function pickFastModel(deps: ComposerSideCallDeps): ILLM | undefined {
  const roles = deps.selectedModelByRole;
  return roles.autocomplete ?? roles.summarize ?? roles.apply ?? roles.chat;
}

function toModelDescription(llm: ILLM): ModelDescription {
  return {
    title: llm.title ?? llm.model,
    provider: llm.providerName,
    underlyingProviderName: (llm as { underlyingProviderName?: string })
      .underlyingProviderName,
    model: llm.model,
    apiKey: llm.apiKey,
    apiBase: llm.apiBase,
    contextLength: llm.contextLength,
    completionOptions: llm.completionOptions,
    requestOptions: llm.requestOptions,
  } as ModelDescription;
}

/** Stream one short side-call completion as plain text chunks. */
export async function* streamSideCall(
  deps: ComposerSideCallDeps,
  system: string,
  user: string,
  signal: AbortSignal,
): AsyncGenerator<string, void> {
  const llm = pickFastModel(deps);
  if (!llm) {
    throw new Error("No model is configured for composer side calls.");
  }
  const api = llmApiFor(toModelDescription(llm));
  const stream = api.chatCompletionStream(
    {
      model: llm.model,
      stream: true,
      temperature: 0.2,
      messages: [
        { role: "system", content: system },
        { role: "user", content: user },
      ],
    } as never,
    signal,
  );
  for await (const chunk of stream) {
    const delta = (chunk as { choices?: { delta?: { content?: string } }[] })
      .choices?.[0]?.delta?.content;
    if (delta) {
      yield delta;
    }
  }
}

export async function collectSideCall(
  deps: ComposerSideCallDeps,
  system: string,
  user: string,
  signal: AbortSignal,
): Promise<string> {
  let out = "";
  for await (const chunk of streamSideCall(deps, system, user, signal)) {
    out += chunk;
  }
  return out.trim();
}

export interface TranscriptionEndpoint {
  url: string;
  apiKey?: string;
  model: string;
}

/**
 * Resolve a Whisper-compatible transcription endpoint. Explicit env
 * configuration wins; otherwise reuse the chat model's endpoint when it
 * looks OpenAI-compatible. Returns undefined when nothing usable exists
 * so the UI can say "configure transcription" instead of pretending.
 */
export function resolveTranscriptionEndpoint(
  deps: ComposerSideCallDeps,
): TranscriptionEndpoint | undefined {
  const env = deps.env ?? process.env;
  const model = env.TNT_TRANSCRIPTION_MODEL || "whisper-1";
  if (env.TNT_TRANSCRIPTION_API_BASE) {
    return {
      url: `${env.TNT_TRANSCRIPTION_API_BASE.replace(/\/$/, "")}/audio/transcriptions`,
      apiKey: env.TNT_TRANSCRIPTION_API_KEY,
      model,
    };
  }
  const llm = deps.selectedModelByRole.chat;
  if (!llm) {
    return undefined;
  }
  const provider = llm.providerName?.toLowerCase();
  const apiBase = llm.apiBase?.replace(/\/$/, "");
  if (apiBase && provider && OPENAI_COMPATIBLE_PROVIDERS.has(provider)) {
    return {
      url: `${apiBase}/audio/transcriptions`,
      apiKey: llm.apiKey,
      // Groq serves Whisper under its own model id; the generic
      // "whisper-1" default would 404 there even with an explicit base.
      model:
        env.TNT_TRANSCRIPTION_MODEL ||
        (provider === "groq" ? "whisper-large-v3-turbo" : "whisper-1"),
    };
  }
  if (provider === "openai" && llm.apiKey) {
    return {
      url: "https://api.openai.com/v1/audio/transcriptions",
      apiKey: llm.apiKey,
      model,
    };
  }
  if (provider === "groq" && llm.apiKey) {
    return {
      url: "https://api.groq.com/openai/v1/audio/transcriptions",
      apiKey: llm.apiKey,
      model: env.TNT_TRANSCRIPTION_MODEL || "whisper-large-v3-turbo",
    };
  }
  return undefined;
}

export const TRANSCRIPTION_NOT_CONFIGURED =
  "Voice transcription is not configured. Use an OpenAI-compatible chat model, set TNT_TRANSCRIPTION_API_BASE / TNT_TRANSCRIPTION_API_KEY (Whisper-compatible endpoint), or set TNT_VOICE_LOCAL_MODEL to a local Whisper model id to download and run on-device.";

const DEFAULT_LOCAL_MODEL = "Xenova/whisper-base";

async function tryLocalTranscribe(
  deps: ComposerSideCallDeps,
  audioBase64: string,
): Promise<{ text?: string; error?: string } | undefined> {
  const env = deps.env ?? process.env;
  const explicit = env.TNT_VOICE_LOCAL_MODEL;
  const downloaded =
    deps.localModelDownloaded ??
    ((model: string) =>
      listVoiceModels().some((m) => m.id === model && m.downloaded));
  // Never silently download hundreds of MB: local transcription runs
  // when the user opted in via env, or the model is already on disk.
  const model =
    explicit ||
    (downloaded(DEFAULT_LOCAL_MODEL) ? DEFAULT_LOCAL_MODEL : undefined);
  if (!model) {
    return undefined;
  }
  try {
    const run =
      deps.localTranscribe ??
      (async (wavBase64: string, modelId: string) =>
        (
          await transcribeAudio({
            wavBase64,
            sampleRate: 16000,
            model: modelId,
          })
        ).text);
    return {
      text: await withTimeout(
        run(audioBase64, model),
        deps.transcriptionTimeoutMs ?? TRANSCRIPTION_TIMEOUT_MS,
        "Local transcription",
      ),
    };
  } catch (e) {
    return {
      error: `Local transcription failed: ${e instanceof Error ? e.message : String(e)}`,
    };
  }
}

export async function transcribeSegment(
  deps: ComposerSideCallDeps,
  audioBase64: string,
  mimeType: string,
): Promise<{ text?: string; error?: string }> {
  const env = deps.env ?? process.env;
  // Reject oversize audio before decoding it: base64 expands by 4/3, so
  // the encoded length alone bounds the decoded size.
  const maxBytes = deps.maxTranscriptionBytes ?? MAX_TRANSCRIPTION_BYTES;
  if (audioBase64.length > Math.ceil((maxBytes * 4) / 3) + 4) {
    return {
      error: `Recording is too large to transcribe (limit ${Math.round(maxBytes / (1024 * 1024))} MB). Record a shorter segment.`,
    };
  }
  // Explicit API endpoint wins; then on-device Whisper; then the chat
  // model's OpenAI-compatible endpoint.
  if (!env.TNT_TRANSCRIPTION_API_BASE) {
    const local = await tryLocalTranscribe(deps, audioBase64);
    if (local) {
      return local;
    }
  }
  const endpoint = resolveTranscriptionEndpoint(deps);
  if (!endpoint) {
    return { error: TRANSCRIPTION_NOT_CONFIGURED };
  }
  const fetchFn = deps.fetchFn ?? fetch;
  const bytes = Buffer.from(audioBase64, "base64");
  if (bytes.length === 0) {
    return { text: "" };
  }
  const form = new FormData();
  const ext = mimeType.includes("wav")
    ? "wav"
    : mimeType.includes("webm")
      ? "webm"
      : "audio";
  form.append(
    "file",
    new Blob([bytes], { type: mimeType || "audio/wav" }),
    `segment.${ext}`,
  );
  form.append("model", endpoint.model);
  form.append("response_format", "json");
  try {
    const response = await fetchFn(endpoint.url, {
      method: "POST",
      headers: endpoint.apiKey
        ? { Authorization: `Bearer ${endpoint.apiKey}` }
        : undefined,
      body: form,
      signal: AbortSignal.timeout(
        deps.transcriptionTimeoutMs ?? TRANSCRIPTION_TIMEOUT_MS,
      ),
    });
    if (!response.ok) {
      const detail = (await response.text()).slice(0, 300);
      return {
        error: `Transcription failed (${response.status}): ${detail}`,
      };
    }
    const json = (await response.json()) as { text?: string };
    return { text: (json.text ?? "").trim() };
  } catch (e) {
    return {
      error: `Transcription request failed: ${e instanceof Error ? e.message : String(e)}`,
    };
  }
}

const POLISH_SYSTEM =
  "You clean up dictated text. Fix punctuation, spacing and obvious speech-recognition errors, remove filler words, and keep the original meaning and language. Output only the cleaned text, nothing else.";

export function polishVoiceText(
  deps: ComposerSideCallDeps,
  text: string,
  signal: AbortSignal,
): AsyncGenerator<string, void> {
  return streamSideCall(deps, POLISH_SYSTEM, text, signal);
}

export function optimizePromptText(
  deps: ComposerSideCallDeps,
  text: string,
  mode: string | undefined,
  signal: AbortSignal,
): AsyncGenerator<string, void> {
  const system = [
    "Rewrite the user's draft into a clear, high-quality prompt for a coding agent.",
    "Keep the original intent and language. Make the goal, scope, constraints and expected output explicit where the draft implies them; do not invent requirements the draft does not imply.",
    mode ? `The agent is in "${mode}" mode.` : "",
    // ⟦<nonce>:n⟧ tokens stand for @mentions/images the GUI re-inserts
    // after the rewrite; dropping one moves that attachment to the end.
    // Cite an actual token from the draft so the model copies the exact
    // shape (nonce included) instead of normalizing it to ⟦0⟧.
    (() => {
      const token = text.match(/⟦[0-9a-z]+:\d+⟧/)?.[0];
      return token
        ? `Tokens like ${token} stand for attached files, mentions or images: keep each such token exactly once, character for character, in a sensible position, and never invent new ones.`
        : "";
    })(),
    "Output only the rewritten prompt, no preamble or explanation.",
  ]
    .filter(Boolean)
    .join(" ");
  return streamSideCall(deps, system, text, signal);
}

const SUGGEST_SYSTEM =
  "Given the last user request and the assistant's reply, predict the single most likely next instruction the user would type. Output only that instruction, in the user's language, at most 80 characters, no quotes, no explanation. If nothing obvious follows, output nothing.";

export async function suggestNextStep(
  deps: ComposerSideCallDeps,
  lastUserText: string,
  lastAssistantText: string,
): Promise<{ suggestion?: string }> {
  if (!pickFastModel(deps)) {
    return {};
  }
  try {
    const text = await collectSideCall(
      deps,
      SUGGEST_SYSTEM,
      `User: ${lastUserText.slice(0, 2000)}\n\nAssistant: ${lastAssistantText.slice(0, 4000)}`,
      AbortSignal.timeout(15_000),
    );
    const suggestion = text.replace(/^["'`]|["'`]$/g, "").trim();
    return suggestion ? { suggestion: suggestion.slice(0, 120) } : {};
  } catch {
    // Ghost text is best-effort: fail silently.
    return {};
  }
}
