import type { ChatHistoryItem, Session } from "core/index.js";
import type { PermissionMode } from "core/permissions/types.js";

import type { OutputFormat } from "../config/outputFormat.js";
import { engineServices } from "../engine/context.js";

import {
  createSession,
  getSessionPromptProfile,
  loadOrCreateSessionById,
  type CreateSessionOptions,
} from "./index.js";

/**
 * The system prompt a host wants seeded at the head of the session history.
 *
 * The stream rebuilds the same prompt for every request; a host that snapshots
 * the session (`tnt serve` and its `/state`) needs the exact text up front.
 * Building it here means the seed and the request cannot diverge.
 */
export interface SystemMessageSeed {
  mode: PermissionMode;
  rules?: string[];
  format?: OutputFormat;
  headless?: boolean;
  /** A stored profile; an unknown one falls back to the default. */
  profile?: string;
}

export interface PrepareTurnOptions {
  /** An already open session; one is created or loaded when absent. */
  session?: Session;
  sessionId?: string;
  initialHistory?: ChatHistoryItem[];
  create?: CreateSessionOptions;
  /** Seed a system message when the history has none. */
  seedSystemMessage?: SystemMessageSeed;
  /** Initialize the engine's chat history service with the session. */
  initializeChatHistory?: boolean;
  /** The caller's request history, when it already applied compaction. */
  history?: ChatHistoryItem[];
}

export interface PreparedTurn {
  session: Session;
  /** The system message at the head, if the session has one. */
  systemMessage?: string;
  /** The history to send: the session's, without the leading system item. */
  history: ChatHistoryItem[];
  /** True when the session already carried a non-system message. */
  resumed: boolean;
}

/** The text of a leading system item, without mutating the history. */
export function leadingSystemMessage(
  history: readonly ChatHistoryItem[],
): string | undefined {
  const first = history[0];
  if (first?.message?.role !== "system") return undefined;
  const content = first.message.content as
    string | Array<{ type?: string; text?: string }>;
  if (typeof content === "string") return content;
  return content
    .filter((part) => part.type === "text")
    .map((part) => part.text ?? "")
    .join("\n");
}

/** Drop the leading system item: the stream injects the prompt itself. */
export function requestHistory(
  history: readonly ChatHistoryItem[],
): ChatHistoryItem[] {
  return history[0]?.message?.role === "system"
    ? history.slice(1)
    : (history as ChatHistoryItem[]);
}

/**
 * One entry point for opening a session and shaping its first request.
 *
 * The surfaces had grown four different answers to "what does the model see
 * first": headless used the service history, serve seeded a system message and
 * then stripped it again for each request, ACP seeded nothing, and the TUI
 * depended on whichever array the hook happened to hold. They all call this
 * now, so the same conversation produces the same system prompt and history.
 */
export async function prepareTurn(
  options: PrepareTurnOptions = {},
): Promise<PreparedTurn> {
  let session = options.session;
  if (!session) {
    const history = options.initialHistory ?? [];
    session = options.sessionId
      ? loadOrCreateSessionById(
          options.sessionId,
          history,
          options.create ?? {},
        )
      : createSession(history, undefined, options.create ?? {});
  }

  let systemMessage = leadingSystemMessage(session.history);
  if (!systemMessage && options.seedSystemMessage) {
    const seed = options.seedSystemMessage;
    const [{ isPromptProfile }, { constructSystemMessage }] = await Promise.all(
      [
        import("core/prompt/promptProfiles.js"),
        import("../agent/systemMessage.js"),
      ],
    );
    const stored = getSessionPromptProfile();
    const profile =
      seed.profile && isPromptProfile(seed.profile)
        ? seed.profile
        : stored && isPromptProfile(stored)
          ? stored
          : undefined;
    systemMessage = await constructSystemMessage(
      seed.mode,
      seed.rules,
      seed.format,
      seed.headless,
      profile,
    );
    if (systemMessage) {
      session.history.unshift({
        message: { role: "system", content: systemMessage },
        contextItems: [],
      });
    }
  }

  if (options.initializeChatHistory) {
    const chatHistory = engineServices().chatHistory as {
      initialize?: (
        session: Session,
        isRemoteMode?: boolean,
      ) => Promise<unknown>;
    };
    if (chatHistory && typeof chatHistory.initialize === "function") {
      try {
        await chatHistory.initialize(session, false);
      } catch {
        // The request still runs from the array when the service refuses.
      }
    }
  }

  const history = options.history ?? session.history;
  return {
    session,
    systemMessage,
    history: requestHistory(history),
    resumed: history.some((item) => item.message.role !== "system"),
  };
}
