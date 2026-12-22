import {
  bashCommandMatches,
  bashCommandMatchesAnySegment,
  hasConfigDefinedGitCommand,
} from "./bashCommandRule";
import { hasDangerousAllowPrefix } from "./dangerousCommandPrefixes";
import {
  DESTRUCTIVE_COMMAND_NOTICE,
  isDestructiveCommand,
} from "./destructiveCommands";
import { isDocumentPath } from "./documentPath";
import { isReadOnlyCommand } from "./readOnlyCommand";
import type {
  PermissionCheckResult,
  PermissionPolicy,
  PermissionToolInfo,
  ToolCallRequest,
  ToolPermissionPolicy,
  ToolPermissions,
  ToolPolicyVerdict,
} from "./types";
import {
  defaultWorkspaceBoundary,
  isWithinAttachmentsDir,
  type WorkspaceBoundary,
} from "./workspacePath";

export type { PermissionToolInfo, ToolPolicyVerdict };

export interface PermissionCheckContext {
  /** Host tool catalog; absent tools simply get no dynamic evaluation. */
  catalog?: (toolName: string) => PermissionToolInfo | undefined;
  boundary?: WorkspaceBoundary;
  /** Extracts file paths from an ApplyPatch-style patch argument. */
  patchPaths?: (patch: string) => string[];
}

/**
 * The message the model reads when a read-only mode refuses a command. It
 * names the mode so the model stops retrying and asks the user to switch,
 * instead of rewording the same write.
 */
export const READ_ONLY_MODE_DENIAL =
  "Blocked: this mode is read-only, and the command can modify the project. Ask the user to switch to agent mode to run it.";

/**
 * The message the model reads when a documentation-only mode refuses a write.
 * It names the accepted extensions so the model files its plan correctly
 * instead of renaming the same file and retrying.
 */
export const DOCUMENT_ONLY_MODE_DENIAL =
  "Blocked: this mode may only write documentation files (.md, .mdx, .markdown, .rst, .txt). Ask the user to switch to agent mode to change code.";

/**
 * The message the model reads when an allow rule matched a git call whose
 * expansion lives in config. Neither a shape rule nor an exact line contains
 * what the alias or external subcommand runs, so the human reads this call.
 */
export const GIT_ALIAS_ALLOW_NOTICE =
  "This git subcommand is defined by config (an alias or an external git program), so an allow rule cannot answer for what it expands to. Approve this call to run it, or use the built-in subcommand it stands for.";

/**
 * The message the model reads when an allow rule matched a command that starts
 * another program. The rule approved the command shape, and the program decides
 * what happens next, so the human stays in front of this one call.
 */
export const DANGEROUS_ALLOW_NOTICE =
  "This command starts a program that can run arbitrary code, so an allow rule for its first word cannot answer for what it does. Approve this call to run it, or narrow the rule to the exact command.";

/**
 * The message the model reads when a read-only tool's own analysis says this
 * call leaves the area the tool can prove safe. An allow rule for the tool does
 * not extend to that call.
 */
export const TOOL_NARROWED_ALLOW_NOTICE =
  "This call reaches outside the area this read-only tool can search without a decision from you, so it needs approval despite an allow rule for the tool. Approve it to run it, or keep the call inside the workspace.";

/**
 * The message that explains a write the policy allows but the workspace does not
 * contain. It names both the destination and the root so the model can move the
 * file rather than reword the same call, and it reads the same way as the note in
 * front of a permission prompt and as the refusal a headless run returns.
 */
export function outsideWorkspaceNotice(
  filePath: unknown,
  boundary: WorkspaceBoundary = defaultWorkspaceBoundary,
): string {
  const named =
    typeof filePath === "string" && filePath.trim() !== ""
      ? filePath
      : "the path this call names";
  return `Outside the workspace: ${named} is not inside ${boundary.root()}. A write into another directory is the user's own decision, so approve this one or keep the write inside the workspace.`;
}

/**
 * File paths named by an ApplyPatch-style patch: the `*** Add/Update/
 * Delete File:` sections (and `*** Move to:` destinations) of the
 * patch grammar the tool accepts. This is the core fallback so a
 * host that supplies no extractor (the VS Code engine did not) still
 * gets working ApplyPatch rules instead of dead ones.
 */
export function extractPatchPaths(patch: string): string[] {
  const paths: string[] = [];
  for (const line of patch.split("\n")) {
    const match =
      /^\*\*\* (?:Add|Update|Delete) File:\s*(.+?)\s*$/.exec(line) ??
      /^\*\*\* Move to:\s*(.+?)\s*$/.exec(line);
    if (match && match[1] !== "") paths.push(match[1]);
  }
  return paths;
}

/** Patch paths from the host extractor, falling back to the core one. */
function resolvePatchPaths(
  patch: string,
  patchPaths?: (patch: string) => string[],
): string[] {
  if (patchPaths) {
    try {
      const extracted = patchPaths(patch);
      if (extracted.length > 0) return extracted;
    } catch {
      // Fall through to the core extractor.
    }
  }
  return extractPatchPaths(patch);
}

/**
 * Every file a write call names. `Write` and `Edit` put one path in an argument,
 * while `ApplyPatch` carries its paths inside the patch text - so a policy check
 * that read only the argument would judge a patch that rewrites someone else's
 * directory as a workspace-bound write, which is a dead rule. A patch this cannot
 * read names nothing, and naming no destination is not the same as staying inside.
 */
function writtenPaths(
  toolArguments: any,
  patchPaths?: (patch: string) => string[],
): string[] {
  const single = toolArguments?.filepath ?? toolArguments?.file_path;
  if (typeof single === "string" && single.trim() !== "") {
    return [single];
  }

  if (typeof toolArguments?.patch === "string") {
    return resolvePatchPaths(toolArguments.patch, patchPaths);
  }

  return [];
}

/**
 * Checks if a tool name matches a pattern.
 * Supports wildcards (*) for pattern matching.
 * Also handles special Bash command patterns like "Bash(ls*)"
 */
export function matchesToolPattern(
  toolName: string,
  pattern: string,
  toolArguments?: Record<string, any>,
  permission?: PermissionPolicy,
): boolean {
  if (pattern === "*") return true;
  if (pattern === toolName) return true;

  // Handle special Bash command patterns like "Bash(ls*)"
  const bashCommandMatch = pattern.match(/^Bash\((.+)\)$/);
  if (bashCommandMatch) {
    // Check if this is a bash/terminal tool
    const isBashTool = toolName === "Bash";
    if (isBashTool && toolArguments?.command) {
      const commandPattern = bashCommandMatch[1].trim();
      // Allow rules must cover every segment; restrictive rules fire
      // on any matching segment (see bashCommandMatchesAnySegment).
      return permission === "allow" || permission === undefined
        ? bashCommandMatches(String(toolArguments.command), commandPattern)
        : bashCommandMatchesAnySegment(
            String(toolArguments.command),
            commandPattern,
          );
    }
    return false;
  }

  // Handle regular wildcard patterns like "external_*"
  if (pattern.includes("*") || pattern.includes("?")) {
    // Escape all regex metacharacters except * and ?
    const escaped = pattern.replace(/[.+^${}()|[\]\\]/g, "\\$&");
    // Convert * and ? to their regex equivalents
    const regexPattern = escaped.replace(/\*/g, ".*").replace(/\?/g, ".");
    const regex = new RegExp(`^${regexPattern}$`);
    return regex.test(toolName);
  }

  return false;
}

/** Argument keys whose value is a filesystem path a rule scopes. */
const PATH_ARGUMENT_KEYS = new Set([
  "filepath",
  "file_path",
  "path",
  "dirpath",
]);

function globMatches(pattern: string, value: string): boolean {
  const escaped = pattern.replace(/[.+^${}()|[\]\\]/g, "\\$&");
  const regex = new RegExp(
    `^${escaped.replace(/\*/g, ".*").replace(/\?/g, ".")}$`,
  );
  return regex.test(value);
}

function toPosix(value: string): string {
  return value.replace(/\\/g, "/");
}

/**
 * Lexically normalize a path pattern: collapse `.` and `..` segments
 * that precede any glob, so `src/../outside/**` means what it names
 * (`outside/**`) instead of matching the raw string `src/../outside`.
 */
function normalizePathPattern(pattern: string): string {
  const posix = toPosix(pattern.trim());
  const absolute = posix.startsWith("/") || /^[A-Za-z]:\//.test(posix);
  const stack: string[] = [];
  for (const segment of posix.split("/")) {
    if (segment === "" || segment === ".") continue;
    if (
      segment === ".." &&
      stack.length > 0 &&
      stack[stack.length - 1] !== ".." &&
      !/[*?]/.test(stack[stack.length - 1])
    ) {
      stack.pop();
      continue;
    }
    stack.push(segment);
  }
  const joined = stack.join("/");
  if (absolute) {
    return posix.startsWith("/") ? `/${joined}` : joined;
  }
  return joined === "" ? "." : joined;
}

/** The literal leading segments of a pattern, before the first glob. */
function staticPrefixSegments(pattern: string): string[] {
  const segments: string[] = [];
  for (const segment of pattern.split("/")) {
    // A leading empty segment is the root marker of an absolute pattern;
    // it is not one of the literal segments the prefix names.
    if (segment === "") continue;
    if (/[*?]/.test(segment)) break;
    segments.push(segment);
  }
  return segments;
}

/**
 * Match a path rule against the location a path argument actually
 * names. The candidate is resolved first — `..` collapsed, symlinks
 * (including dangling ones) followed — and the pattern is normalized
 * the same way, so `Write(src/**)` cannot be traversed into
 * `src/../outside` or through a symlinked directory (external audit
 * #16). An explicitly absolute pattern (`Write(/tmp/**)`) or an
 * explicitly escaping one (`Write(../shared/**)`) still matches the
 * outside location it names; only the disguised forms stop matching.
 */
function pathRuleMatches(
  candidate: string,
  pattern: string,
  boundary: WorkspaceBoundary,
): boolean {
  if (candidate.trim() === "" || pattern.trim() === "") return false;
  const normalized = normalizePathPattern(pattern);
  const candidateAbsolute = toPosix(boundary.resolvePath(candidate));

  if (normalized.startsWith("/") || /^[A-Za-z]:\//.test(normalized)) {
    // Resolve symlinks in the pattern's literal prefix too, so a rule
    // written through a link and a candidate resolved past it agree.
    const staticSegments = staticPrefixSegments(normalized);
    let absolutePattern = normalized;
    if (staticSegments.length > 0) {
      const prefix = normalized.startsWith("/")
        ? `/${staticSegments.join("/")}`
        : staticSegments.join("/");
      const rest = normalized
        .split("/")
        .slice(staticSegments.length + (normalized.startsWith("/") ? 1 : 0));
      absolutePattern = [toPosix(boundary.resolvePath(prefix)), ...rest].join(
        "/",
      );
    }
    return globMatches(absolutePattern, candidateAbsolute);
  }

  if (normalized === ".." || normalized.startsWith("../")) {
    return boundary
      .relativePaths(candidate)
      .some((relative) => globMatches(normalized, relative));
  }

  // A pattern whose first segment is a glob (`*.ts`, `**/*.ts`,
  // `**/src/**`) claims no anchored directory, so it matches the
  // resolved location wherever it is. Only a literal first segment
  // anchors the rule inside the workspace.
  const firstSegment = normalized.split("/")[0];
  if (/[*?]/.test(firstSegment)) {
    return (
      globMatches(normalized, candidateAbsolute) ||
      boundary
        .relativePaths(candidate)
        .some((relative) => globMatches(normalized, relative))
    );
  }

  // A relative pattern whose literal prefix is a symlink out of the
  // workspace names that outside location; judge it there.
  const staticSegments = staticPrefixSegments(normalized);
  if (staticSegments.length > 0) {
    const prefixRelative = boundary.relativePaths(staticSegments.join("/"))[0];
    if (
      prefixRelative !== undefined &&
      (prefixRelative === ".." || prefixRelative.startsWith("../"))
    ) {
      const rest = normalized.split("/").slice(staticSegments.length);
      const absolutePattern = [
        toPosix(boundary.resolvePath(staticSegments.join("/"))),
        ...rest,
      ].join("/");
      return globMatches(absolutePattern, candidateAbsolute);
    }
  }

  return boundary
    .relativePaths(candidate)
    .some(
      (relative) =>
        relative !== ".." &&
        !relative.startsWith("../") &&
        globMatches(normalized, relative),
    );
}

export interface MatchesArgumentsContext {
  boundary?: WorkspaceBoundary;
  toolName?: string;
  patchPaths?: (patch: string) => string[];
}

function resolveArgumentValue(
  args: Record<string, any>,
  key: string,
): { value: any; sourceKey: string } {
  // Path rules were written against both spellings over the years; the
  // argument the tool actually received answers for either key.
  const alias =
    key === "file_path"
      ? "filepath"
      : key === "filepath"
        ? "file_path"
        : undefined;
  let value = args[key] ?? (alias ? args[alias] : undefined);
  let sourceKey =
    args[key] !== undefined
      ? key
      : alias && args[alias] !== undefined
        ? alias
        : key;
  if (value === undefined && key === "pattern") {
    // Scoped "always" rules for tools without a known argument key are
    // stored under `pattern` (see generatePolicyRule); the value the
    // user approved may live under any of the usual argument names.
    for (const name of [
      "filepath",
      "file_path",
      "path",
      "dirpath",
      "url",
      "query",
    ]) {
      if (args[name] !== undefined) {
        value = args[name];
        sourceKey = name;
        break;
      }
    }
  }
  return { value, sourceKey };
}

function isPatchArgumentsRule(
  key: string,
  pattern: unknown,
  args: Record<string, any>,
  context: MatchesArgumentsContext,
): pattern is string {
  return (
    typeof pattern === "string" &&
    (key === "patch" ||
      (key === "pattern" &&
        (context.toolName === "ApplyPatch" || typeof args.patch === "string")))
  );
}

function matchesPatchArguments(
  args: Record<string, any>,
  pattern: string,
  permission: PermissionPolicy | undefined,
  context: MatchesArgumentsContext,
  boundary: WorkspaceBoundary,
): boolean {
  if (typeof args.patch !== "string") return false;
  const paths = resolvePatchPaths(args.patch, context.patchPaths);
  if (paths.length === 0) {
    return permission !== "allow";
  }
  return permission === "allow"
    ? paths.every((file) => pathRuleMatches(file, pattern, boundary))
    : paths.some((file) => pathRuleMatches(file, pattern, boundary));
}

function matchesArgumentPattern(argValue: unknown, pattern: unknown): boolean {
  if (
    typeof pattern === "string" &&
    (pattern.includes("*") || pattern.includes("?"))
  ) {
    const stringValue = String(argValue ?? "");
    const escaped = pattern.replace(/[.+^${}()|[\]\\]/g, "\\$&");
    const regexPattern = escaped.replace(/\*/g, ".*").replace(/\?/g, ".");
    return new RegExp(`^${regexPattern}$`).test(stringValue);
  }
  return argValue === pattern;
}

/**
 * Checks if tool call arguments match the specified patterns.
 * Supports glob patterns with * and ? wildcards. Path patterns match
 * the resolved location (see pathRuleMatches), and an ApplyPatch
 * pattern matches the files the patch names: every one for an allow
 * rule, any one for a restrictive rule.
 */
export function matchesArguments(
  args: Record<string, any>,
  patterns?: Record<string, any>,
  permission?: PermissionPolicy,
  context: MatchesArgumentsContext = {},
): boolean {
  if (!patterns) return true;
  const boundary = context.boundary ?? defaultWorkspaceBoundary;

  for (const [key, pattern] of Object.entries(patterns)) {
    const { value: argValue, sourceKey: argSourceKey } = resolveArgumentValue(
      args,
      key,
    );

    // A legacy policy that decomposed a Bash shape rule into a command
    // glob still gets segment-level matching, never whole-string glob:
    // `git status*` must not approve `git status && rm -rf /`.
    if (key === "command" && typeof pattern === "string" && permission) {
      const matches =
        permission === "allow"
          ? bashCommandMatches(String(argValue ?? ""), pattern)
          : bashCommandMatchesAnySegment(String(argValue ?? ""), pattern);
      if (!matches) {
        return false;
      }
      continue;
    }

    if (pattern === "*") continue; // Wildcard matches anything

    // ApplyPatch rules scope the files inside the patch text, under
    // the `patch` key now and the legacy `pattern` key before. An
    // allow must cover every named file; a restrictive rule fires
    // when any named file matches. A patch naming no readable file
    // never satisfies an allow, and a restrictive rule fires rather
    // than guess the patch is harmless. No patch argument at all is
    // a listing probe, which no scoped rule matches.
    if (isPatchArgumentsRule(key, pattern, args, context)) {
      if (
        !matchesPatchArguments(args, pattern, permission, context, boundary)
      ) {
        return false;
      }
      continue;
    }

    // Path rules judge the resolved location, not the raw argument:
    // `src/../outside` is outside, whatever it starts with.
    if (typeof pattern === "string" && PATH_ARGUMENT_KEYS.has(argSourceKey)) {
      if (
        typeof argValue !== "string" ||
        !pathRuleMatches(argValue, pattern, boundary)
      ) {
        return false;
      }
      continue;
    }

    if (!matchesArgumentPattern(argValue, pattern)) return false;
  }

  return true;
}

function pathSubjectValues(
  args: Record<string, any>,
  patchPaths?: (patch: string) => string[],
): { values: string[]; patchPresent: boolean } {
  const values = new Set<string>();
  for (const key of ["filepath", "file_path", "path", "dirpath"]) {
    const value = args[key];
    if (typeof value === "string" && value.trim() !== "") values.add(value);
  }
  if (Array.isArray(args.paths)) {
    for (const value of args.paths) {
      if (typeof value === "string" && value.trim() !== "") values.add(value);
    }
  }
  const patchPresent = typeof args.patch === "string";
  if (patchPresent) {
    for (const value of resolvePatchPaths(args.patch, patchPaths)) {
      if (value.trim() !== "") values.add(value);
    }
  }
  return { values: [...values], patchPresent };
}

function domainSubjectValues(
  toolName: string,
  args: Record<string, any>,
): string[] {
  if (toolName === "Fetch" && typeof args.url === "string") {
    try {
      const hostname = new URL(args.url).hostname.toLowerCase();
      return hostname === "" ? [] : [hostname];
    } catch {
      return [];
    }
  }
  if (toolName === "WebSearch" && Array.isArray(args.domains)) {
    return args.domains
      .filter(
        (value: unknown): value is string =>
          typeof value === "string" && value.trim() !== "",
      )
      .map((value: string) => value.trim().toLowerCase());
  }
  return [];
}

/**
 * Typed rules (`command:`, `path:`, `domain:`) match a subject rather than a
 * tool name. The existing matchers are reused so a typed rule cannot be weaker
 * than its tool-scoped equivalent: command rules keep Bash segment and
 * redirection safety, path rules keep workspace resolution and symlink checks,
 * and an allow must cover every subject while a restrictive rule fires on any.
 */
function matchesSubjectRule(
  policy: ToolPermissionPolicy,
  toolCall: ToolCallRequest,
  boundary: WorkspaceBoundary,
  patchPaths?: (patch: string) => string[],
): boolean {
  const subject = policy.subject;
  const pattern = policy.subjectPattern;
  if (!subject || !pattern) return false;
  const args = toolCall.arguments ?? {};

  if (subject === "command") {
    if (
      toolCall.name !== "Bash" ||
      typeof args.command !== "string" ||
      args.command.trim() === ""
    ) {
      return false;
    }
    return policy.permission === "allow"
      ? bashCommandMatches(args.command, pattern)
      : bashCommandMatchesAnySegment(args.command, pattern);
  }

  if (subject === "path") {
    const { values, patchPresent } = pathSubjectValues(args, patchPaths);
    if (values.length === 0) {
      return policy.permission !== "allow" && patchPresent;
    }
    const matches = values.map((value) =>
      pathRuleMatches(value, pattern, boundary),
    );
    return policy.permission === "allow"
      ? matches.every(Boolean)
      : matches.some(Boolean);
  }

  if (subject === "domain") {
    const values = domainSubjectValues(toolCall.name, args);
    if (values.length === 0) return false;
    const normalizedPattern = pattern.toLowerCase();
    const matches = values.map((value) =>
      globMatches(normalizedPattern, value),
    );
    return policy.permission === "allow"
      ? matches.every(Boolean)
      : matches.some(Boolean);
  }

  return false;
}

function matchesPolicy(
  policy: ToolPermissionPolicy,
  toolCall: ToolCallRequest,
  boundary: WorkspaceBoundary,
  patchPaths?: (patch: string) => string[],
): boolean {
  if (policy.subject) {
    return matchesSubjectRule(policy, toolCall, boundary, patchPaths);
  }
  return (
    matchesToolPattern(
      toolCall.name,
      policy.tool,
      toolCall.arguments,
      policy.permission,
    ) &&
    matchesArguments(
      toolCall.arguments,
      policy.argumentMatches,
      policy.permission,
      {
        boundary,
        toolName: toolCall.name,
        patchPaths,
      },
    )
  );
}

/**
 * Converts CLI's PermissionPolicy to core's ToolPolicy
 */
function permissionPolicyToToolPolicy(
  permission: PermissionPolicy,
): ToolPolicyVerdict {
  switch (permission) {
    case "allow":
      return "allowedWithoutPermission";
    case "ask":
      return "allowedWithPermission";
    case "exclude":
      return "disabled";
    default:
      return "allowedWithPermission";
  }
}

/**
 * An allow rule answers for the command it matched, not for the program that
 * command starts. Where the matched command begins with an interpreter, a
 * runner or a shell, the allow is turned back into an ask unless the rule is
 * the explicit bypass override.
 *
 * A destructive command goes back to the human on the same terms: a rule or a
 * session approval written for an earlier call does not answer for a history
 * rewrite or a deletion the request did not name.
 */
function narrowDangerousAllow(
  toolCall: ToolCallRequest,
  matchedPolicy: ToolPermissionPolicy | undefined,
  permission: PermissionPolicy,
  boundary: WorkspaceBoundary = defaultWorkspaceBoundary,
): PermissionPolicy {
  if (permission !== "allow" || matchedPolicy?.allowUnsafeCalls) {
    return permission;
  }
  if (toolCall.name !== "Bash") {
    return permission;
  }
  if (isDestructiveCommand(toolCall.arguments?.command, boundary)) {
    return "ask";
  }
  if (hasConfigDefinedGitCommand(toolCall.arguments?.command)) {
    return "ask";
  }
  return hasDangerousAllowPrefix(toolCall.arguments?.command)
    ? "ask"
    : permission;
}

/** The notice that explains why an allow was narrowed. */
function narrowedAllowNotice(
  command: unknown,
  boundary: WorkspaceBoundary = defaultWorkspaceBoundary,
): string {
  if (isDestructiveCommand(command, boundary))
    return DESTRUCTIVE_COMMAND_NOTICE;
  if (hasConfigDefinedGitCommand(command)) return GIT_ALIAS_ALLOW_NOTICE;
  return DANGEROUS_ALLOW_NOTICE;
}

/**
 * The reason attached to the result. A narrowing always explains itself; a
 * config-defined git call that fell to the default "ask" because a shape rule
 * deliberately refuses to cover it still owes the human that reason, so the
 * prompt says why the rule did not answer for the alias.
 */
function resultReason(
  command: unknown,
  basePermission: PermissionPolicy,
  narrowed: PermissionPolicy,
  boundary: WorkspaceBoundary = defaultWorkspaceBoundary,
): string | undefined {
  if (narrowed !== basePermission) {
    return narrowedAllowNotice(command, boundary);
  }
  return narrowed === "ask" && hasConfigDefinedGitCommand(command)
    ? GIT_ALIAS_ALLOW_NOTICE
    : undefined;
}

/**
 * A read-only tool has no write to ask about, so its own
 * `allowedWithPermission` says this call leaves what the tool can prove safe.
 * An allow rule for the tool then becomes an ask; the bypass rule remains the
 * explicit override.
 */
function narrowReadOnlyAllow(
  tool: PermissionToolInfo | undefined,
  matchedPolicy: ToolPermissionPolicy | undefined,
  basePermission: PermissionPolicy,
  evaluatedPolicy: ToolPolicyVerdict,
): PermissionPolicy {
  if (
    basePermission !== "allow" ||
    evaluatedPolicy !== "allowedWithPermission"
  ) {
    return basePermission;
  }
  if (tool?.readonly !== true || matchedPolicy?.allowUnsafeCalls) {
    return basePermission;
  }
  return "ask";
}

/**
 * A documentation-only policy narrows "allow" to the files a planning
 * session may touch. A tool listing probe carries no path, and refusing
 * there would drop the tool from the request, so only a real call is judged.
 */
function documentOnlyVerdict(
  matchedPolicy: ToolPermissionPolicy | undefined,
  toolCall: ToolCallRequest,
  patchPaths?: (patch: string) => string[],
): PermissionCheckResult | undefined {
  if (!matchedPolicy?.docsOnly) return undefined;
  const targets = writtenPaths(toolCall.arguments, patchPaths);
  const hasArguments =
    typeof toolCall.arguments === "object" &&
    toolCall.arguments !== null &&
    Object.keys(toolCall.arguments).length > 0;

  // A real call must name a documentation file. An argument shape that
  // carries no recognisable path is refused rather than assumed harmless.
  const nonDocument = targets.filter((file) => !isDocumentPath(file));
  if (hasArguments && (targets.length === 0 || nonDocument.length > 0)) {
    return {
      permission: "exclude",
      matchedPolicy,
      reason: DOCUMENT_ONLY_MODE_DENIAL,
    };
  }
  return undefined;
}

/**
 * A write that lands outside the workspace is not the same decision as one
 * inside it, so an allow policy does not get to make it alone: the call is
 * escalated to the human, and a run with no human refuses. Only a real call is
 * judged, because the tool listing probe carries no path and escalating there
 * would drop the write tools from the request entirely.
 */
function workspaceOnlyVerdict(
  matchedPolicy: ToolPermissionPolicy | undefined,
  toolCall: ToolCallRequest,
  boundary: WorkspaceBoundary,
  patchPaths?: (patch: string) => string[],
): PermissionCheckResult | undefined {
  if (!matchedPolicy?.workspaceOnly) return undefined;
  const targets = writtenPaths(toolCall.arguments, patchPaths);
  const hasArguments =
    typeof toolCall.arguments === "object" &&
    toolCall.arguments !== null &&
    Object.keys(toolCall.arguments).length > 0;

  const outside = targets.filter((file) => !boundary.isWithin(file));
  if (hasArguments && (targets.length === 0 || outside.length > 0)) {
    return {
      permission: "ask",
      matchedPolicy,
      reason: outsideWorkspaceNotice(outside[0], boundary),
    };
  }
  return undefined;
}

/**
 * Evaluates a tool call request against a set of permission policies.
 * Returns the permission for the first matching policy.
 */
export function checkToolPermission(
  toolCall: ToolCallRequest,
  permissions: ToolPermissions,
  context: PermissionCheckContext = {},
): PermissionCheckResult {
  const boundary = context.boundary ?? defaultWorkspaceBoundary;
  const policies = permissions.policies;

  // The FIRST matching policy wins, which is what makes an allow-all override
  // work: listing the star rule first lets it beat every rule below it. Callers
  // that append a star last therefore get a fallback, not an override.
  let basePermission: PermissionPolicy = "ask";
  let matchedPolicy = undefined;

  for (const policy of policies) {
    if (matchesPolicy(policy, toolCall, boundary, context.patchPaths)) {
      basePermission = policy.permission;
      matchedPolicy = policy;
      break;
    }
  }

  // A deny/exclude verdict is final (audit #16): no narrowing below —
  // read-only allow, docs-only, workspace-only, dynamic evaluation —
  // may widen it back into an allow or an ask. This is what makes a
  // GUI-disabled Bash tool actually disabled for read-only commands.
  if (basePermission === "exclude") {
    return { permission: "exclude", matchedPolicy };
  }

  // The attachment store is read back by design: a pasted image reaches the
  // model as `[Image: <path>]` under ~/.tnt/attachments and the model Reads
  // it. That read never prompts, even under a user rule that asks for Read
  // generally - but an explicit exclude of Read still wins, and no other
  // tool inherits the allowance.
  if (
    toolCall.name === "Read" &&
    isWithinAttachmentsDir(
      toolCall.arguments?.filepath ?? toolCall.arguments?.file_path,
      boundary,
    )
  ) {
    return { permission: "allow", matchedPolicy };
  }

  // A documentation-only policy narrows "allow" to the files a planning
  // session may touch. A tool listing probe carries no path, and refusing
  // there would drop the tool from the request, so only a real call is judged.
  const documentVerdict = documentOnlyVerdict(
    matchedPolicy,
    toolCall,
    context.patchPaths,
  );
  if (documentVerdict) return documentVerdict;

  // A write that lands outside the workspace is not the same decision as one
  // inside it, so an allow policy does not get to make it alone: the call is
  // escalated to the human, and a run with no human refuses. Only a real call is
  // judged, because the tool listing probe carries no path and escalating there
  // would drop the write tools from the request entirely.
  const workspaceVerdict = workspaceOnlyVerdict(
    matchedPolicy,
    toolCall,
    boundary,
    context.patchPaths,
  );
  if (workspaceVerdict) return workspaceVerdict;

  // Check if tool has dynamic policy evaluation. A call carrying its own tool
  // (MCP, plugin, or another host-provided definition the built-in catalog
  // cannot know) answers from that object; an empty placeholder falls back to
  // the catalog so existing host wrappers keep their dynamic checks.
  const directTool = toolCall.tool;
  const tool =
    directTool?.evaluateToolCallPolicy || directTool?.readonly !== undefined
      ? directTool
      : (context.catalog?.(toolCall.name) ?? directTool);
  if (tool?.evaluateToolCallPolicy) {
    // Convert CLI permission to core policy
    const basePolicy = permissionPolicyToToolPolicy(basePermission);

    // Evaluate the dynamic policy
    const evaluatedPolicy = tool.evaluateToolCallPolicy(
      basePolicy,
      toolCall.arguments,
    );

    // If dynamic evaluation says disabled, that ALWAYS takes precedence
    if (evaluatedPolicy === "disabled") {
      return {
        permission: "exclude",
        matchedPolicy,
      };
    }

    const readOnlyNarrowed = narrowReadOnlyAllow(
      tool,
      matchedPolicy,
      basePermission,
      evaluatedPolicy,
    );
    if (readOnlyNarrowed !== basePermission) {
      return {
        permission: readOnlyNarrowed,
        matchedPolicy,
        reason: TOOL_NARROWED_ALLOW_NOTICE,
      };
    }

    // On an ask policy, the read-only branch is an allow: it is what lets
    // `git status` run in default mode while `git commit` still asks.
    if (matchedPolicy?.readOnlyAllow && basePermission === "ask") {
      const command = toolCall.arguments?.command;
      if (
        typeof command === "string" &&
        command.trim() !== "" &&
        isReadOnlyCommand(command)
      ) {
        const narrowed = narrowDangerousAllow(
          toolCall,
          matchedPolicy,
          "allow",
          boundary,
        );
        return {
          permission: narrowed,
          matchedPolicy,
          reason:
            narrowed === "allow"
              ? undefined
              : narrowedAllowNotice(toolCall.arguments?.command, boundary),
        };
      }
    }

    // A read-only policy narrows "allow" to commands that cannot write. The
    // tool listing probe carries no command, and refusing there would drop the
    // tool from the request, so only a real call is judged.
    if (matchedPolicy?.readOnlyOnly) {
      const command = toolCall.arguments?.command;
      if (
        typeof command === "string" &&
        command.trim() !== "" &&
        !isReadOnlyCommand(command)
      ) {
        return {
          permission: "exclude",
          matchedPolicy,
          reason: READ_ONLY_MODE_DENIAL,
        };
      }
    }

    // Otherwise, user preference wins - return the base permission, narrowed
    // only where the matched command starts another program.
    const narrowed = narrowDangerousAllow(
      toolCall,
      matchedPolicy,
      basePermission,
      boundary,
    );
    return {
      permission: narrowed,
      matchedPolicy,
      reason: resultReason(
        toolCall.arguments?.command,
        basePermission,
        narrowed,
        boundary,
      ),
    };
  }

  // No dynamic evaluation: the read-only narrowings still apply. A host
  // whose Bash tool carries no evaluateToolCallPolicy (the GUI catalog)
  // must not let plan mode run a writing command on the static allow.
  const command = toolCall.arguments?.command;
  if (
    matchedPolicy?.readOnlyOnly &&
    typeof command === "string" &&
    command.trim() !== "" &&
    !isReadOnlyCommand(command)
  ) {
    return {
      permission: "exclude",
      matchedPolicy,
      reason: READ_ONLY_MODE_DENIAL,
    };
  }
  if (
    matchedPolicy?.readOnlyAllow &&
    basePermission === "ask" &&
    typeof command === "string" &&
    command.trim() !== "" &&
    isReadOnlyCommand(command)
  ) {
    const narrowed = narrowDangerousAllow(
      toolCall,
      matchedPolicy,
      "allow",
      boundary,
    );
    return {
      permission: narrowed,
      matchedPolicy,
      reason:
        narrowed === "allow"
          ? undefined
          : narrowedAllowNotice(command, boundary),
    };
  }

  const narrowed = narrowDangerousAllow(
    toolCall,
    matchedPolicy,
    basePermission,
    boundary,
  );
  return {
    permission: narrowed,
    matchedPolicy,
    reason: resultReason(
      toolCall.arguments?.command,
      basePermission,
      narrowed,
      boundary,
    ),
  };
}
