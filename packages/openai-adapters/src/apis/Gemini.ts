// IMPORTANT: Import nativeFetch FIRST to preserve native fetch before any pollution
import { withNativeFetch } from "../util/nativeFetch.js";
import { GoogleGenAI } from "@google/genai";
import { OpenAI } from "openai/index";
import {
  ChatCompletion,
  ChatCompletionChunk,
  ChatCompletionCreateParams,
  ChatCompletionCreateParamsNonStreaming,
  ChatCompletionCreateParamsStreaming,
  Completion,
  CompletionCreateParamsNonStreaming,
  CompletionCreateParamsStreaming,
  CompletionUsage,
  CreateEmbeddingResponse,
  EmbeddingCreateParams,
  Model,
} from "openai/resources/index";

import { v4 as uuidv4 } from "uuid";
import { GeminiConfig } from "../types.js";
import {
  chatChunk,
  chatChunkFromDelta,
  customFetch,
  embedding,
  finishReasonFromProvider,
  normalizeUsage,
  usageChatChunk,
} from "../util.js";
import {
  convertOpenAIToolToGeminiFunction,
  GeminiChatContent,
  GeminiChatContentPart,
  GeminiToolFunctionDeclaration,
  mergeConsecutiveGeminiMessages,
} from "../util/gemini-types.js";
import { safeParseArgs } from "../util/parseArgs.js";
import {
  BaseLlmApi,
  CreateRerankResponse,
  FimCreateParamsStreaming,
  RerankCreateParams,
} from "./base.js";

interface GeminiToolCall
  extends OpenAI.Chat.Completions.ChatCompletionMessageFunctionToolCall {
  extra_content?: {
    google?: {
      thought_signature?: string;
    };
  };
}

interface GeminiToolDelta
  extends OpenAI.Chat.Completions.ChatCompletionChunk.Choice.Delta {
  extra_content?: {
    google?: {
      thought_signature?: string;
    };
  };
}

// The Google Gen AI SDK composes request URLs as <baseUrl>/<apiVersion>/...,
// while TNT stores both parts in a single apiBase such as
// "https://generativelanguage.googleapis.com/v1beta/". Splitting them keeps
// custom endpoints, proxies and gateways working without duplicating the
// version segment in the path.
export function splitGeminiApiBase(apiBase: string): {
  baseUrl: string;
  apiVersion?: string;
} {
  try {
    const url = new URL(apiBase);
    const segments = url.pathname.split("/").filter(Boolean);
    const versionIndex = segments.findIndex((s) =>
      /^v\d+(alpha|beta)?$/.test(s),
    );
    if (versionIndex === -1) {
      return { baseUrl: `${url.origin}${url.pathname.replace(/\/$/, "")}` };
    }
    // Keep any path prefix that precedes the version (gateways often proxy
    // under one), and hand the version to the SDK separately.
    const prefix = segments.slice(0, versionIndex).join("/");
    const origin = prefix ? `${url.origin}/${prefix}` : url.origin;
    return { baseUrl: origin, apiVersion: segments[versionIndex] };
  } catch {
    return { baseUrl: apiBase };
  }
}

// Reasoning is steered differently per model generation: the 3.x family
// takes a thinking level, the 2.5 family a token budget, and sending the
// wrong field is rejected. includeThoughts is what makes thought summaries
// come back as parts flagged `thought`, which the stream handler routes to
// reasoning_content instead of the answer text.
export function geminiThinkingConfig(
  model: string,
  reasoningEffort: string | undefined | null,
): Record<string, unknown> | undefined {
  if (!reasoningEffort) {
    return undefined;
  }
  if (/gemini-3/.test(model)) {
    const levelMap: Record<string, string> = {
      minimal: "MINIMAL",
      low: "LOW",
      medium: "MEDIUM",
      high: "HIGH",
      // xhigh/max have no equivalent; the highest level applies.
      xhigh: "HIGH",
      max: "HIGH",
    };
    const level = levelMap[reasoningEffort];
    return level ? { thinkingLevel: level, includeThoughts: true } : undefined;
  }
  const budgetMap: Record<string, number> = {
    minimal: 512,
    low: 2048,
    medium: 8192,
    high: 16384,
    xhigh: 24576,
    max: 32768,
  };
  const budget = budgetMap[reasoningEffort];
  return budget !== undefined
    ? { thinkingBudget: budget, includeThoughts: true }
    : undefined;
}

const DATA_URL_RE = /^data:([^;,]+)?(;base64)?,(.*)$/s;

export class GeminiApi implements BaseLlmApi {
  apiBase: string = "https://generativelanguage.googleapis.com/v1beta/";
  private genAI: GoogleGenAI;

  static maxStopSequences = 5;

  constructor(protected config: GeminiConfig) {
    this.apiBase = config.apiBase ?? this.apiBase;
    // Create GoogleGenAI with native fetch to avoid pollution
    // from Vercel AI SDK packages that can break stream handling
    //
    // The SDK builds request URLs as <baseUrl>/<apiVersion>/models/..., so a
    // configured apiBase is split into its origin and its version segment.
    // Passing the whole apiBase as baseUrl would duplicate the version in the
    // path, and omitting it entirely would send custom endpoints and gateways
    // to Google's official host.
    const { baseUrl, apiVersion } = splitGeminiApiBase(this.apiBase);
    this.genAI = withNativeFetch(
      () =>
        new GoogleGenAI({
          apiKey: this.config.apiKey,
          httpOptions: {
            baseUrl,
            ...(apiVersion ? { apiVersion } : {}),
          },
        }),
    );
  }

  private _oaiPartToGeminiPart(part: any): GeminiChatContentPart {
    switch (part?.type) {
      case "refusal":
        return { text: part.refusal };
      case "text":
        return { text: part.text };
      case "input_audio": {
        const format = part.input_audio?.format ?? "wav";
        const mimeType = format === "mp3" ? "audio/mpeg" : `audio/${format}`;
        return {
          inlineData: { mimeType, data: part.input_audio?.data ?? "" },
        };
      }
      case "file": {
        const fileData: string | undefined =
          part.file?.file_data ?? part.file?.fileData;
        const match = fileData?.match(DATA_URL_RE);
        if (match) {
          return {
            inlineData: {
              mimeType: match[1] ?? "application/octet-stream",
              data: match[3],
            },
          };
        }
        throw new Error(
          "Unsupported file part: only base64 data URLs can be sent inline",
        );
      }
      case "image_url":
      default: {
        const url: string = part?.image_url?.url ?? "";
        const match = url.match(DATA_URL_RE);
        if (match) {
          // The mime type comes from the data URL itself; assuming jpeg
          // mislabels png/webp/pdf payloads.
          return {
            inlineData: { mimeType: match[1] ?? "image/jpeg", data: match[3] },
          };
        }
        if (/^https?:\/\//.test(url)) {
          // Remote media is referenced, not inlined. The mime type is
          // inferred from the extension; unknown extensions default to
          // jpeg, which the API rejects loudly rather than silently.
          const ext = url.split("?")[0].split(".").pop()?.toLowerCase();
          const mimeByExt: Record<string, string> = {
            png: "image/png",
            jpg: "image/jpeg",
            jpeg: "image/jpeg",
            webp: "image/webp",
            gif: "image/gif",
            pdf: "application/pdf",
            mp3: "audio/mpeg",
            wav: "audio/wav",
            mp4: "video/mp4",
          };
          return {
            fileData: {
              fileUri: url,
              mimeType: (ext && mimeByExt[ext]) || "image/jpeg",
            },
          };
        }
        throw new Error(
          `Unsupported content part for this provider: ${part?.type ?? "unknown"}`,
        );
      }
    }
  }

  public _convertBody(
    oaiBody: ChatCompletionCreateParams,
    includeToolCallIds: boolean,
  ) {
    const generationConfig: any = {};
    const extra = oaiBody as any;

    if (oaiBody.top_p) {
      generationConfig.topP = oaiBody.top_p;
    }
    if (extra.top_k) {
      generationConfig.topK = extra.top_k;
    }
    if (oaiBody.temperature !== undefined && oaiBody.temperature !== null) {
      generationConfig.temperature = oaiBody.temperature;
    }
    const maxTokens = oaiBody.max_tokens ?? extra.max_completion_tokens;
    if (maxTokens) {
      generationConfig.maxOutputTokens = maxTokens;
    }
    if (oaiBody.presence_penalty != null) {
      generationConfig.presencePenalty = oaiBody.presence_penalty;
    }
    if (oaiBody.frequency_penalty != null) {
      generationConfig.frequencyPenalty = oaiBody.frequency_penalty;
    }
    if (oaiBody.seed != null) {
      generationConfig.seed = oaiBody.seed;
    }
    if (oaiBody.stop) {
      const stop = Array.isArray(oaiBody.stop) ? oaiBody.stop : [oaiBody.stop];
      generationConfig.stopSequences = stop
        .filter((x) => x.trim() !== "")
        .slice(0, GeminiApi.maxStopSequences);
    }
    const thinkingConfig = geminiThinkingConfig(
      oaiBody.model,
      oaiBody.reasoning_effort,
    );
    if (thinkingConfig) {
      generationConfig.thinkingConfig = thinkingConfig;
    }
    // Structured output: json_object and json_schema both map to a JSON
    // mime type, with the schema handed over as responseJsonSchema.
    const responseFormat = (oaiBody as any).response_format;
    if (responseFormat?.type === "json_object") {
      generationConfig.responseMimeType = "application/json";
    } else if (responseFormat?.type === "json_schema") {
      generationConfig.responseMimeType = "application/json";
      const schema = responseFormat.json_schema?.schema;
      if (schema) {
        generationConfig.responseJsonSchema = schema;
      }
    }

    const toolCallIdToNameMap = new Map<string, string>();
    oaiBody.messages.forEach((msg) => {
      if (msg.role === "assistant" && msg.tool_calls) {
        msg.tool_calls.forEach((call) => {
          if (call.type === "function" && "function" in call) {
            toolCallIdToNameMap.set(call.id, call.function.name);
          }
        });
      }
    });

    const contents = oaiBody.messages
      .map((msg) => {
        if (msg.role === "system" || (msg.role as string) === "developer") {
          return null; // Carried in systemInstruction instead
        }

        if (msg.role === "assistant" && msg.tool_calls?.length) {
          const parts: GeminiChatContentPart[] = [];
          // Assistant text alongside tool calls is part of the turn and
          // must survive the round trip.
          if (typeof msg.content === "string" && msg.content) {
            parts.push({ text: msg.content });
          } else if (Array.isArray(msg.content)) {
            for (const part of msg.content) {
              if (part.type === "text" && part.text) {
                parts.push({ text: part.text });
              }
            }
          }
          (msg.tool_calls as GeminiToolCall[]).forEach((toolCall, index) => {
            if (toolCall.type === "function" && "function" in toolCall) {
              let thoughtSignature: string | undefined;
              if (index === 0) {
                const rawSignature =
                  toolCall?.extra_content?.google?.thought_signature;
                if (
                  typeof rawSignature === "string" &&
                  rawSignature.length > 0
                ) {
                  thoughtSignature = rawSignature;
                } else {
                  // Fallback per https://ai.google.dev/gemini-api/docs/thought-signatures
                  // for histories that were not generated by this provider
                  // or are missing signatures.
                  thoughtSignature = "skip_thought_signature_validator";
                }
              }
              parts.push({
                functionCall: {
                  id: includeToolCallIds ? toolCall.id : undefined,
                  name: toolCall.function.name,
                  args: safeParseArgs(
                    toolCall.function.arguments,
                    `Call: ${toolCall.function.name} ${toolCall.id}`,
                  ),
                },
                ...(thoughtSignature && { thoughtSignature }),
              } as GeminiChatContentPart);
              return;
            }
            throw new Error(
              `Unsupported tool call type for this provider: ${toolCall.type}`,
            );
          });
          return { role: "model" as const, parts };
        }

        if (msg.role === "tool") {
          const functionName = toolCallIdToNameMap.get(msg.tool_call_id);
          return {
            role: "user" as const,
            parts: [
              {
                functionResponse: {
                  id: includeToolCallIds ? msg.tool_call_id : undefined,
                  name: functionName ?? "unknown",
                  response: {
                    content:
                      typeof msg.content === "string"
                        ? msg.content
                        : msg.content
                            .map((part: any) => part.text ?? "")
                            .join(""),
                  },
                },
              },
            ],
          };
        }

        if (!msg.content) {
          return null;
        }

        return {
          role:
            msg.role === "assistant" ? ("model" as const) : ("user" as const),
          parts:
            typeof msg.content === "string"
              ? [{ text: msg.content }]
              : (msg.content as any[]).map((part) =>
                  this._oaiPartToGeminiPart(part),
                ),
        };
      })
      .filter((c) => c !== null) as GeminiChatContent[];

    const mergedContents = mergeConsecutiveGeminiMessages(contents);

    // Every system/developer message goes into the instruction, in order;
    // content may be a string or text parts.
    const systemTexts = oaiBody.messages
      .filter(
        (msg) => msg.role === "system" || (msg.role as string) === "developer",
      )
      .map((msg) =>
        typeof msg.content === "string"
          ? msg.content
          : Array.isArray(msg.content)
            ? msg.content
                .map((part: any) => (part.type === "text" ? part.text : ""))
                .join("")
            : "",
      )
      .filter(Boolean);
    const finalBody: any = {
      generationConfig,
      contents: mergedContents,
      ...(systemTexts.length && {
        systemInstruction: { parts: [{ text: systemTexts.join("\n\n") }] },
      }),
    };

    if (oaiBody.tools?.length) {
      const functions: GeminiToolFunctionDeclaration[] = [];
      oaiBody.tools.forEach((tool) => {
        try {
          functions.push(convertOpenAIToolToGeminiFunction(tool));
        } catch (e) {
          console.warn(
            `Failed to convert tool to function definition. Skipping: ${JSON.stringify(tool, null, 2)}`,
          );
        }
      });

      if (functions.length) {
        finalBody.tools = [{ functionDeclarations: functions }];
      }
    }

    // tool_choice maps to functionCallingConfig: none forbids calls,
    // required/named force them (named also restricts the allowed set).
    const toolChoice: any = (oaiBody as any).tool_choice;
    if (toolChoice === "none") {
      finalBody.toolConfig = { functionCallingConfig: { mode: "NONE" } };
    } else if (toolChoice === "required") {
      finalBody.toolConfig = { functionCallingConfig: { mode: "ANY" } };
    } else if (toolChoice?.type === "function" && toolChoice.function?.name) {
      finalBody.toolConfig = {
        functionCallingConfig: {
          mode: "ANY",
          allowedFunctionNames: [toolChoice.function.name],
        },
      };
    } else if (toolChoice === "auto") {
      finalBody.toolConfig = { functionCallingConfig: { mode: "AUTO" } };
    }

    // Explicit context cache reference, when the caller supplies one.
    // Implicit prefix caching needs no opt-in and its hits are reported
    // through usageMetadata.cachedContentTokenCount.
    if (typeof extra.cachedContent === "string" && extra.cachedContent) {
      finalBody.cachedContent = extra.cachedContent;
    }

    return finalBody;
  }

  async chatCompletionNonStream(
    body: ChatCompletionCreateParamsNonStreaming,
    signal: AbortSignal,
  ): Promise<ChatCompletion> {
    let completion = "";
    let usage: CompletionUsage | undefined = undefined;
    let finishReason: ChatCompletion.Choice["finish_reason"] = "stop";
    const toolCalls = new Map<
      number,
      OpenAI.Chat.Completions.ChatCompletionMessageFunctionToolCall
    >();
    for await (const chunk of this.chatCompletionStream(
      { ...body, stream: true },
      signal,
    )) {
      const choice = chunk.choices[0];
      if (choice) {
        completion += choice.delta.content || "";
        if (choice.finish_reason) {
          finishReason = choice.finish_reason;
        }
        for (const delta of choice.delta.tool_calls ?? []) {
          const existing = toolCalls.get(delta.index);
          if (existing) {
            existing.function.arguments += delta.function?.arguments ?? "";
          } else if (delta.function?.name) {
            toolCalls.set(delta.index, {
              id: delta.id ?? uuidv4(),
              type: "function",
              function: {
                name: delta.function.name,
                arguments: delta.function?.arguments ?? "",
              },
            });
          }
        }
      }
      if (chunk.usage) {
        usage = chunk.usage;
      }
    }
    return {
      id: "",
      object: "chat.completion",
      model: body.model,
      created: Date.now(),
      choices: [
        {
          index: 0,
          logprobs: null,
          finish_reason: finishReason,
          message: {
            role: "assistant",
            content: completion || null,
            refusal: null,
            ...(toolCalls.size ? { tool_calls: [...toolCalls.values()] } : {}),
          } as ChatCompletion.Choice["message"],
        },
      ],
      usage,
    };
  }

  private async *processStreamResponse(
    response: AsyncIterable<any>,
    model: string,
    signal?: AbortSignal,
  ): AsyncGenerator<ChatCompletionChunk> {
    let usage: CompletionUsage | undefined = undefined;
    let finishReason: string | undefined;
    let sawToolCall = false;
    // Parallel calls in one turn each need their own index, or downstream
    // merging collapses them into a single call.
    let toolCallIndex = 0;

    for await (const chunk of response) {
      if (signal?.aborted) {
        throw signal.reason ?? new Error("Aborted");
      }
      if (chunk.usageMetadata) {
        // promptTokenCount already includes the cached prefix, so it maps
        // straight through; cached and thinking parts ride along.
        usage = normalizeUsage(chunk.usageMetadata);
      }
      const blockReason = chunk?.promptFeedback?.blockReason;
      if (blockReason) {
        throw new Error(
          `Request blocked by provider safety filter: ${blockReason}`,
        );
      }

      const candidate = chunk?.candidates?.[0];
      if (candidate?.finishReason) {
        finishReason = candidate.finishReason;
      }
      const contentParts = candidate?.content?.parts;
      if (contentParts) {
        for (const part of contentParts) {
          if (part.text !== undefined) {
            const thoughtSignature = (part as any)?.thoughtSignature;
            if (thoughtSignature) {
              yield chatChunkFromDelta({
                model,
                delta: {
                  role: "assistant",
                  extra_content: {
                    google: { thought_signature: thoughtSignature },
                  },
                } as GeminiToolDelta,
              });
            }
            if (part.thought) {
              // Thought summaries are reasoning, not answer text.
              yield chatChunkFromDelta({
                model,
                delta: { reasoning_content: part.text } as any,
              });
            } else if (part.text) {
              yield chatChunk({ content: part.text, model });
            }
          } else if (part.functionCall) {
            sawToolCall = true;
            const thoughtSignature = (part as any)?.thoughtSignature;
            yield chatChunkFromDelta({
              model,
              delta: {
                tool_calls: [
                  {
                    index: toolCallIndex++,
                    id: (part.functionCall as any).id ?? uuidv4(),
                    type: "function",
                    function: {
                      name: part.functionCall.name ?? "",
                      arguments: JSON.stringify(part.functionCall.args ?? {}),
                    },
                    ...(thoughtSignature && {
                      extra_content: {
                        google: { thought_signature: thoughtSignature },
                      },
                    }),
                  },
                ],
              },
            });
          }
        }
      }
    }

    yield chatChunkFromDelta({
      model,
      delta: {},
      // MAX_TOKENS is a truncation, not a finish: keep the candidate's own
      // reason instead of letting the stream end as an implied "stop". A
      // plain STOP after function calls is a tool-call turn.
      finish_reason:
        finishReasonFromProvider(finishReason, sawToolCall) ??
        (sawToolCall ? "tool_calls" : "stop"),
    });
    if (usage) {
      yield usageChatChunk({ model, usage });
    }
  }

  /**generates stream from @google/genai sdk */
  private async generateStream(
    genAI: GoogleGenAI,
    model: string,
    convertedBody: ReturnType<typeof this._convertBody>,
    signal?: AbortSignal,
  ) {
    // Use native fetch temporarily for stream operation to get proper ReadableStream
    // The withNativeFetch wrapper restores native fetch, makes the call, then reverts
    return withNativeFetch(() =>
      genAI.models.generateContentStream({
        model,
        contents: convertedBody.contents,
        config: {
          systemInstruction: convertedBody.systemInstruction,
          tools: convertedBody.tools,
          toolConfig: convertedBody.toolConfig,
          cachedContent: convertedBody.cachedContent,
          ...(signal ? { abortSignal: signal } : {}),
          ...convertedBody.generationConfig,
        },
      }),
    );
  }

  async *chatCompletionStream(
    body: ChatCompletionCreateParamsStreaming,
    signal: AbortSignal,
  ): AsyncGenerator<ChatCompletionChunk> {
    const convertedBody = this._convertBody(body, true);
    const response = await this.generateStream(
      this.genAI,
      body.model,
      convertedBody,
      signal,
    );
    yield* this.processStreamResponse(response, body.model, signal);
  }

  async *streamWithGenAI(
    genAI: GoogleGenAI,
    body: ChatCompletionCreateParamsStreaming,
    signal?: AbortSignal,
  ): AsyncGenerator<ChatCompletionChunk> {
    const convertedBody = this._convertBody(body, true);
    const response = await this.generateStream(
      genAI,
      body.model,
      convertedBody,
      signal,
    );
    yield* this.processStreamResponse(response, body.model, signal);
  }

  completionNonStream(
    _body: CompletionCreateParamsNonStreaming,
  ): Promise<Completion> {
    throw new Error("Method not implemented.");
  }
  completionStream(
    body: CompletionCreateParamsStreaming,
  ): AsyncGenerator<Completion> {
    throw new Error("Method not implemented.");
  }
  fimStream(
    body: FimCreateParamsStreaming,
  ): AsyncGenerator<ChatCompletionChunk> {
    throw new Error("Method not implemented.");
  }
  async rerank(body: RerankCreateParams): Promise<CreateRerankResponse> {
    throw new Error("Method not implemented.");
  }

  async embed(body: EmbeddingCreateParams): Promise<CreateEmbeddingResponse> {
    const inputs = Array.isArray(body.input) ? body.input : [body.input];
    const modelPath = body.model.startsWith("models/")
      ? body.model
      : `models/${body.model}`;
    const response = await customFetch(this.config.requestOptions)(
      new URL(`${modelPath}:batchEmbedContents`, this.apiBase),
      {
        method: "POST",
        body: JSON.stringify({
          requests: inputs.map((input) => ({
            model: modelPath,
            content: { role: "user", parts: [{ text: String(input) }] },
            ...(body.dimensions
              ? { outputDimensionality: body.dimensions }
              : {}),
          })),
        }),
        headers: {
          "x-goog-api-key": this.config.apiKey ?? "",
          "Content-Type": "application/json",
        },
      },
    );

    if (!response.ok) {
      throw new Error(
        `Embedding request failed: ${response.status} ${await response.text()}`,
      );
    }
    const data = (await response.json()) as any;
    const embeddings = data.embeddings ?? data.batchEmbedContents ?? [];
    return embedding({
      model: body.model,
      data: embeddings.map((entry: any) => entry.values),
    });
  }

  async list(): Promise<Model[]> {
    const response = await customFetch(this.config.requestOptions)(
      new URL("models", this.apiBase),
      {
        method: "GET",
        headers: { "x-goog-api-key": this.config.apiKey ?? "" },
      },
    );
    if (!response.ok) {
      throw new Error(
        `Model list request failed: ${response.status} ${await response.text()}`,
      );
    }
    const data = (await response.json()) as any;
    return (data.models ?? []).map((model: any) => ({
      id: String(model.name ?? "").replace(/^models\//, ""),
      object: "model" as const,
      created: 0,
      owned_by: "google",
    }));
  }
}

function mapFinishReason(
  reason: string,
): ChatCompletionChunk.Choice["finish_reason"] {
  switch (reason) {
    case "MAX_TOKENS":
      return "length";
    case "SAFETY":
    case "BLOCKLIST":
    case "PROHIBITED_CONTENT":
    case "SPII":
    case "RECITATION":
      return "content_filter";
    case "STOP":
    default:
      return "stop";
  }
}
