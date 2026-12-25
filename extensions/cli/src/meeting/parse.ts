/**
 * `/meeting` argument parsing, kept apart from the host so the grammar is
 * testable without a room or a model.
 *
 *   /meeting <topic...> [--members a,b,acp:kernel] [--rounds N]
 *                       [--budget USD] [--tokens N] [--shared] [--wait]
 *   /meeting say <text...> [--wait]   host interjection (@name targets)
 *   /meeting review [--wait]          cross-review round
 *   /meeting summary [--wait]         summary round, ends the meeting
 *   /meeting status                   member states + unprinted reports
 *   /meeting stop [member]            stop the meeting, or one member
 *   /meeting merge <member>           preview merging the member branch
 *   /meeting merge <member> --confirm apply the previewed merge
 *   /meeting permissions              permission questions waiting on you
 *   /meeting approve <id> [option]    answer a permission question
 *   /meeting deny <id>                refuse a permission question
 *
 * Member specs are native role names, or `acp:<kernelId>` for an external
 * agent kernel from the registry. Members write in isolated worktrees by
 * default when the workspace is a git checkout; `--shared` opts out.
 *
 * Flags may appear anywhere in a start command; whatever is not a flag is
 * the topic. A topic that literally starts with a subcommand word is
 * reachable by quoting it into a longer topic (`/meeting stop the presses`
 * is a stop, `/meeting about stopping` is a topic) - the same trade every
 * subcommand grammar makes.
 */

/** Read-only-leaning default panel: map, check, look outside. */
export const DEFAULT_MEETING_MEMBERS = [
  "explore",
  "verification",
  "research",
] as const;

export const DEFAULT_MAX_ROUNDS = 6;
/** A meeting multiplies cost by members x rounds; the cap is a seatbelt. */
export const MAX_ROUNDS_LIMIT = 20;
export const MAX_MEMBERS_LIMIT = 8;

export type MeetingCommand =
  | {
      kind: "start";
      topic: string;
      members: string[];
      maxRounds: number;
      maxUsd?: number;
      maxTokens?: number;
      isolate: boolean;
      wait: boolean;
    }
  | { kind: "say"; text: string; wait: boolean }
  | { kind: "review"; wait: boolean }
  | { kind: "summary"; wait: boolean }
  | { kind: "status" }
  | { kind: "stop"; member?: string }
  | { kind: "merge"; member: string; confirm: boolean }
  | { kind: "permissions" }
  | { kind: "approve"; requestId: string; optionId?: string }
  | { kind: "deny"; requestId: string }
  | { kind: "error"; detail: string };

const SUBCOMMANDS = new Set([
  "say",
  "review",
  "summary",
  "status",
  "stop",
  "merge",
  "permissions",
  "approve",
  "deny",
]);

function parsePositiveInt(raw: string, flag: string): number | string {
  const value = Number(raw);
  if (!Number.isInteger(value) || value < 1) {
    return `${flag} needs a positive whole number, got "${raw}"`;
  }
  return value;
}

function parseSubcommand(first: string, rest: string[]): MeetingCommand {
  const wait = rest.includes("--wait");
  const body = rest.filter((token) => token !== "--wait");
  switch (first) {
    case "stop":
      return body[0]
        ? { kind: "stop", member: body.join(" ") }
        : { kind: "stop" };
    case "review":
      return { kind: "review", wait };
    case "summary":
      return { kind: "summary", wait };
    case "merge": {
      const confirm = body.includes("--confirm");
      const member = body.filter((token) => token !== "--confirm").join(" ");
      if (!member)
        return { kind: "error", detail: "merge needs a member name" };
      return { kind: "merge", member, confirm };
    }
    case "permissions":
      return { kind: "permissions" };
    case "approve": {
      if (!body[0])
        return { kind: "error", detail: "approve needs a request id" };
      return { kind: "approve", requestId: body[0], optionId: body[1] };
    }
    case "deny": {
      if (!body[0]) return { kind: "error", detail: "deny needs a request id" };
      return { kind: "deny", requestId: body[0] };
    }
    case "say": {
      const text = body.join(" ").trim();
      if (!text) return { kind: "error", detail: "say needs a message" };
      return { kind: "say", text, wait };
    }
    default:
      return { kind: "status" };
  }
}

interface StartDraft {
  members?: string[];
  maxRounds: number;
  maxUsd?: number;
  maxTokens?: number;
}

/** Apply one `--flag value`; returns an error detail, or undefined. */
function applyFlag(
  draft: StartDraft,
  flag: string,
  value: string,
): string | undefined {
  switch (flag) {
    case "--members": {
      draft.members = value
        .split(",")
        .map((name) => name.trim())
        .filter(Boolean);
      if (draft.members.length === 0) {
        return "--members needs at least one role";
      }
      if (draft.members.length > MAX_MEMBERS_LIMIT) {
        return `--members allows at most ${MAX_MEMBERS_LIMIT} members`;
      }
      return undefined;
    }
    case "--rounds": {
      const parsed = parsePositiveInt(value, flag);
      if (typeof parsed === "string") return parsed;
      if (parsed > MAX_ROUNDS_LIMIT) {
        return `--rounds allows at most ${MAX_ROUNDS_LIMIT}`;
      }
      draft.maxRounds = parsed;
      return undefined;
    }
    case "--tokens": {
      const parsed = parsePositiveInt(value, flag);
      if (typeof parsed === "string") return parsed;
      draft.maxTokens = parsed;
      return undefined;
    }
    case "--budget": {
      const parsed = Number(value);
      if (!Number.isFinite(parsed) || parsed <= 0) {
        return `--budget needs a positive USD amount, got "${value}"`;
      }
      draft.maxUsd = parsed;
      return undefined;
    }
    default:
      return `unknown flag ${flag}`;
  }
}

export function parseMeetingCommand(args: string[]): MeetingCommand {
  const tokens = args.filter((arg) => arg.length > 0);
  if (tokens.length === 0) return { kind: "status" };

  const [first, ...rest] = tokens;
  if (first && SUBCOMMANDS.has(first)) return parseSubcommand(first, rest);

  const draft: StartDraft = { maxRounds: DEFAULT_MAX_ROUNDS };

  let wait = false;
  let isolate = true;
  const topicTokens: string[] = [];

  for (let i = 0; i < tokens.length; i++) {
    const token = tokens[i]!;
    const [flag, inlineValue] = token.startsWith("--")
      ? token.split(/=(.*)/s, 2)
      : [undefined, undefined];
    if (!flag) {
      topicTokens.push(token);
      continue;
    }
    if (flag === "--wait" || flag === "--shared" || flag === "--isolate") {
      if (inlineValue !== undefined) {
        return { kind: "error", detail: `${flag} does not take a value` };
      }
      if (flag === "--wait") wait = true;
      else isolate = flag === "--isolate";
      continue;
    }
    const value = inlineValue ?? tokens[++i];
    if (value === undefined || value.startsWith("--")) {
      return { kind: "error", detail: `${flag} needs a value` };
    }
    const detail = applyFlag(draft, flag, value);
    if (detail) return { kind: "error", detail };
  }

  const topic = topicTokens.join(" ").trim();
  if (!topic) return { kind: "error", detail: "a topic is required" };
  return {
    kind: "start",
    topic,
    members: draft.members ?? [...DEFAULT_MEETING_MEMBERS],
    maxRounds: draft.maxRounds,
    maxUsd: draft.maxUsd,
    maxTokens: draft.maxTokens,
    isolate,
    wait,
  };
}
