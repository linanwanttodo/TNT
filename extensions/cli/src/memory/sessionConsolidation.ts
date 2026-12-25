import type { ModelConfig } from "@tnt/config-yaml";
import type { ChatHistoryItem } from "core/index.js";
import {
  buildDistillPrompt,
  extractRuleCandidates,
  parseDistilledMemories,
  planConsolidation,
  transcriptDigest,
  type MemoryCandidate,
  type SessionMessage,
} from "core/memory/consolidate.js";
import {
  applyConsolidationPlan,
  consolidationStateFile,
  modelCallsOn,
  recordModelCall,
  type ConsolidationRun,
} from "core/memory/consolidationStore.js";
import { memoryLocations } from "core/memory/locations.js";
import type { MemoryHeader } from "core/memory/memoryTypes.js";
import { todayIso } from "core/memory/retention.js";
import { scanMemoryDirs } from "core/memory/scan.js";
import { findLocation } from "core/memory/write.js";
import { resolveRoleModel } from "core/services/modelRouting.js";
import { env } from "core/util/env.js";
import { logger } from "core/util/log.js";
import {
  isMemoryAutoEnabled,
  isMemoryEnabled,
  isMemoryModelEnabled,
  memoryModelDailyLimit,
} from "core/utils/memoryState.js";

import { engineServices } from "../engine/context.js";

/**
 * Automatic memory consolidation: what a finished session taught, written into
 * the per-file memory store without the main model being asked to write it.
 *
 * Two passes feed one plan:
 *
 * - the rule pass is deterministic and free - it keeps what the user said in
 *   so many words ("remember that ...", "always ...");
 * - the model pass is an optional small-model side channel. It only runs when
 *   a model is configured for the `summarize` role (a different model from the
 *   conversation's), is switched on, and the daily call budget allows it.
 *
 * Both produce the same candidate shape, so dedupe, supersede and the journal
 * are one path. The run never blocks a turn: the Stop call site fires it and
 * ignores the promise.
 */
export interface DistillRequest {
  readonly system: string;
  readonly user: string;
}
export type DistillPort = (request: DistillRequest) => Promise<string>;

export interface ConsolidationDeps {
  readonly cwd: string;
  readonly home: string;
  readonly messages: readonly SessionMessage[];
  readonly sessionId?: string;
  readonly trigger: "background" | "manual";
  readonly distill?: DistillPort;
  readonly now?: Date;
}

export interface ConsolidationSummary {
  readonly runs: readonly ConsolidationRun[];
  readonly added: number;
  readonly updated: number;
  readonly superseded: number;
  readonly skipped: number;
  readonly modelUsed: boolean;
}

function contentText(content: unknown): string {
  if (typeof content === "string") return content;
  if (!Array.isArray(content)) return "";
  return content
    .map((part) =>
      typeof part === "string"
        ? part
        : part && typeof part === "object" && "text" in part
          ? String((part as { text?: unknown }).text ?? "")
          : "",
    )
    .filter(Boolean)
    .join("\n");
}

/**
 * The conversation as memory extraction sees it. Hidden items (model-only
 * notes) are left out, and a user message is what the user typed rather than
 * the hook notes the model also received - a session note is not something
 * the user asked to remember.
 */
export function sessionMessagesFromHistory(
  history: readonly ChatHistoryItem[],
): SessionMessage[] {
  const messages: SessionMessage[] = [];
  for (const item of history) {
    if (item.hidden) continue;
    const role = item.message?.role;
    if (role !== "user" && role !== "assistant") continue;
    const text =
      role === "user" &&
      typeof item.userText === "string" &&
      item.userText.trim()
        ? item.userText
        : contentText(item.message.content);
    if (!text.trim()) continue;
    messages.push({ role, text });
  }
  return messages;
}

function scopeHeaders(home: string, cwd: string): Map<string, MemoryHeader[]> {
  const byDir = new Map<string, MemoryHeader[]>();
  for (const location of memoryLocations({ home, cwd })) {
    let headers: readonly MemoryHeader[] = [];
    try {
      headers = scanMemoryDirs([location], { today: todayIso() }).headers;
    } catch {
      headers = [];
    }
    byDir.set(location.dir, [...headers]);
  }
  return byDir;
}

/**
 * One consolidation pass over a set of messages. Pure logic lives in
 * `core/memory/consolidate.ts`; this function is the join: candidates, scopes,
 * the optional model call, and the write.
 */
export async function consolidateSession(
  deps: ConsolidationDeps,
): Promise<ConsolidationSummary> {
  const now = deps.now ?? new Date();
  const stateFile = consolidationStateFile(deps.home);
  const locations = memoryLocations({ home: deps.home, cwd: deps.cwd });
  const project = findLocation(locations, "project");
  const global = findLocation(locations, "global");

  let candidates: MemoryCandidate[] = extractRuleCandidates(deps.messages);
  let modelUsed = false;
  const headersByDir = scopeHeaders(deps.home, deps.cwd);

  if (deps.distill) {
    const headers = [...headersByDir.values()].flat();
    const transcript = transcriptDigest(deps.messages);
    const hasSubstance = deps.messages.some(
      (message) => message.role === "user" && message.text.trim().length >= 20,
    );
    if (transcript && hasSubstance) {
      try {
        const prompt = buildDistillPrompt({ transcript, existing: headers });
        const answer = await deps.distill({
          system: prompt.system,
          user: prompt.user,
        });
        recordModelCall(stateFile, todayIso(now));
        modelUsed = true;
        candidates = [...parseDistilledMemories(answer), ...candidates];
      } catch (error) {
        logger.debug("Memory distillation failed", { error });
      }
    }
  }

  const runs: ConsolidationRun[] = [];
  const source = modelUsed ? "model" : "rules";
  const groups: { location: typeof project; candidates: MemoryCandidate[] }[] =
    [
      {
        location: global,
        candidates: candidates.filter((candidate) => candidate.type === "user"),
      },
      {
        location: project,
        candidates: candidates.filter((candidate) => candidate.type !== "user"),
      },
    ];

  let skipped = 0;
  for (const group of groups) {
    if (!group.location || group.candidates.length === 0) continue;
    const existing = headersByDir.get(group.location.dir) ?? [];
    const plan = planConsolidation(group.candidates, existing);
    skipped += plan.skipped.length;
    const run = applyConsolidationPlan(plan, group.location, {
      stateFile,
      now,
      trigger: deps.trigger,
      source,
      ...(deps.sessionId ? { sessionId: deps.sessionId } : {}),
    });
    if (run) runs.push(run);
  }

  const writes = runs.flatMap((run) => run.writes);
  return {
    runs,
    added: writes.filter((write) => write.action === "add").length,
    updated: writes.filter((write) => write.action === "update").length,
    superseded: writes.filter((write) => write.action === "supersede").length,
    skipped,
    modelUsed,
  };
}

function modelNameOf(model: ModelConfig): string {
  return model.name ?? model.model;
}

/**
 * A port for the small-model pass, or undefined when it should not run: the
 * switch is off, no `summarize` role names a different model, or today's calls
 * are spent. Returning undefined is the common case and costs no request.
 */
function smallModelPort(): DistillPort | undefined {
  if (!isMemoryModelEnabled()) return undefined;
  let current: ReturnType<
    ReturnType<typeof engineServices>["model"]["getState"]
  >;
  try {
    current = engineServices().model.getState();
  } catch {
    return undefined;
  }
  if (!current.llmApi || !current.model) return undefined;
  const routed = resolveRoleModel(
    "summarize",
    { model: current.model, llmApi: current.llmApi },
    () => engineServices().model.getState(),
  );
  if (modelNameOf(routed.model) === modelNameOf(current.model))
    return undefined;
  const stateFile = consolidationStateFile(env.continueHome);
  if (modelCallsOn(stateFile, todayIso()) >= memoryModelDailyLimit()) {
    return undefined;
  }
  const llmApi = routed.llmApi as unknown as {
    chatCompletionNonStream(
      request: {
        model: string;
        messages: { role: "system" | "user"; content: string }[];
        max_tokens: number;
        stream: false;
      },
      signal?: AbortSignal,
    ): Promise<unknown>;
  };
  return async (request) => {
    const response = (await llmApi.chatCompletionNonStream(
      {
        model: routed.model.model,
        messages: [
          { role: "system", content: request.system },
          { role: "user", content: request.user },
        ],
        max_tokens: 600,
        stream: false,
      },
      AbortSignal.timeout(30_000),
    )) as { choices?: { message?: { content?: unknown } }[] };
    const content = response?.choices?.[0]?.message?.content;
    return typeof content === "string" ? content : "";
  };
}

let inFlight = false;
interface SessionCursor {
  readonly length: number;
  readonly head: string;
}
const cursors = new Map<string, SessionCursor>();
const modelSessions = new Set<string>();

function historyHead(history: readonly ChatHistoryItem[]): string {
  const first = history[0];
  if (!first) return "";
  const content = first.message?.content;
  const text =
    typeof content === "string"
      ? content
      : Array.isArray(content)
        ? content
            .map((part) =>
              part && typeof part === "object" && "text" in part
                ? String((part as { text?: unknown }).text ?? "")
                : "",
            )
            .join("\n")
        : "";
  return `${first.message?.role ?? ""}:${text.slice(0, 200)}`;
}

/**
 * Called at the end of a turn. Cheap when there is nothing to do: the rule
 * pass is a few regexes over the new user messages, and the model pass is
 * gated before any request is built. It never throws into the caller.
 */
export async function consolidateMemoryAfterTurn(): Promise<
  ConsolidationSummary | undefined
> {
  if (inFlight) return undefined;
  if (!isMemoryEnabled() || !isMemoryAutoEnabled()) return undefined;
  let services: ReturnType<typeof engineServices>;
  try {
    services = engineServices();
    if (!services.chatHistory.isReady()) return undefined;
  } catch {
    return undefined;
  }
  const sessionId = services.chatHistory.getSessionId?.()?.trim() || undefined;
  const history = services.chatHistory.getHistory();
  const head = historyHead(history);
  // Without a session id the cursor is scoped to the conversation itself, so
  // switching sessions in one process never skips the new conversation's
  // opening messages.
  const cursorKey = sessionId ? `id:${sessionId}` : `history:${head}`;
  const previous = cursors.get(cursorKey);
  const start =
    previous && previous.head === head && previous.length <= history.length
      ? previous.length
      : 0;
  const messages = sessionMessagesFromHistory(history.slice(start));
  if (!messages.some((message) => message.role === "user")) {
    cursors.set(cursorKey, { length: history.length, head });
    return undefined;
  }

  inFlight = true;
  try {
    const modelKey = sessionId ?? cursorKey;
    const distill = modelSessions.has(modelKey) ? undefined : smallModelPort();
    const summary = await consolidateSession({
      cwd: process.cwd(),
      home: env.continueHome,
      messages,
      ...(sessionId ? { sessionId } : {}),
      trigger: "background",
      ...(distill ? { distill } : {}),
    });
    if (summary.modelUsed) modelSessions.add(modelKey);
    cursors.set(cursorKey, { length: history.length, head });
    return summary;
  } catch (error) {
    logger.debug("Memory consolidation failed", { error });
    return undefined;
  } finally {
    inFlight = false;
  }
}

/** The manual `/memory consolidate` path: the same pass, run now. */
export async function consolidateMemoryNow(options?: {
  readonly cwd?: string;
  readonly history?: readonly ChatHistoryItem[];
  readonly sessionId?: string;
}): Promise<ConsolidationSummary | undefined> {
  let history = options?.history;
  let sessionId = options?.sessionId;
  try {
    const services = engineServices();
    history ??= services.chatHistory.getHistory();
    sessionId ??= services.chatHistory.getSessionId?.();
  } catch {
    // A caller that passed its own history needs no engine.
  }
  if (!history) return undefined;
  const messages = sessionMessagesFromHistory(history);
  const distill = smallModelPort();
  return consolidateSession({
    cwd: options?.cwd ?? process.cwd(),
    home: env.continueHome,
    messages,
    trigger: "manual",
    ...(sessionId ? { sessionId } : {}),
    ...(distill ? { distill } : {}),
  });
}

export function resetConsolidationState(): void {
  inFlight = false;
  cursors.clear();
  modelSessions.clear();
}
