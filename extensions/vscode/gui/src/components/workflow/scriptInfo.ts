/**
 * Best-effort static extraction from a workflow script, for the confirm
 * card. Only string literals that literally appear in the source are
 * reported — anything computed at runtime is simply absent, never guessed.
 */

export interface WorkflowScriptInfo {
  /** Distinct `agentType: "..."` literals, in first-appearance order. */
  agentTypes: string[];
  /** Distinct `model: "..."` literals, in first-appearance order. */
  models: string[];
  /** Distinct `label: "..."` literals, in first-appearance order. */
  labels: string[];
  /**
   * Roles per phase title, associated either by `phase("X")` segments
   * (agentType literals between one phase() call and the next) or by an
   * explicit `phase: "X"` option next to an `agentType: "..."`.
   */
  rolesByPhase: Record<string, string[]>;
  /** Models per phase title, associated the same way as roles. */
  modelsByPhase: Record<string, string[]>;
}

const LITERAL = String.raw`(?:"([^"\n]+)"|'([^'\n]+)'|\`([^\`\n$]+)\`)`;

function literalValue(match: RegExpExecArray, offset: number): string {
  return match[offset] ?? match[offset + 1] ?? match[offset + 2] ?? "";
}

function collectDistinct(script: string, key: string): string[] {
  const re = new RegExp(String.raw`\b${key}\s*:\s*${LITERAL}`, "g");
  const seen: string[] = [];
  let match: RegExpExecArray | null;
  while ((match = re.exec(script)) !== null) {
    const value = literalValue(match, 1);
    if (value && !seen.includes(value)) {
      seen.push(value);
    }
  }
  return seen;
}

function addDistinct(
  record: Record<string, string[]>,
  phase: string,
  value: string,
) {
  if (!phase || !value) {
    return;
  }
  const list = record[phase] ?? (record[phase] = []);
  if (!list.includes(value)) {
    list.push(value);
  }
}

export function parseWorkflowScriptInfo(script: string): WorkflowScriptInfo {
  const info: WorkflowScriptInfo = {
    agentTypes: collectDistinct(script, "agentType"),
    models: collectDistinct(script, "model"),
    labels: collectDistinct(script, "label"),
    rolesByPhase: {},
    modelsByPhase: {},
  };
  if (!script) {
    return info;
  }

  // phase("X") segments: everything until the next phase() call belongs
  // (statically) to that phase.
  const phaseCallRe = new RegExp(
    String.raw`\bphase\s*\(\s*${LITERAL}\s*\)`,
    "g",
  );
  const segments: { title: string; start: number; end: number }[] = [];
  let match: RegExpExecArray | null;
  while ((match = phaseCallRe.exec(script)) !== null) {
    segments.push({
      title: literalValue(match, 1),
      start: match.index + match[0].length,
      end: script.length,
    });
  }
  for (let i = 0; i < segments.length; i++) {
    if (i + 1 < segments.length) {
      // The next segment's phase() call starts before its content start;
      // cutting at its content start is close enough for literal scanning
      // (the call itself contains no agentType/model literal).
      segments[i].end = segments[i + 1].start;
    }
    const body = script.slice(segments[i].start, segments[i].end);
    for (const role of collectDistinct(body, "agentType")) {
      addDistinct(info.rolesByPhase, segments[i].title, role);
    }
    for (const model of collectDistinct(body, "model")) {
      addDistinct(info.modelsByPhase, segments[i].title, model);
    }
  }

  // Explicit `phase: "X"` options: associate agentType/model literals that
  // appear in the same options object (a bounded window around the phase
  // literal; options objects are small).
  const phaseOptRe = new RegExp(String.raw`\bphase\s*:\s*${LITERAL}`, "g");
  while ((match = phaseOptRe.exec(script)) !== null) {
    const title = literalValue(match, 1);
    // Bound the scan to the enclosing agent(...) call when there is one, so
    // a neighbouring agent's role is not attributed to this phase.
    const callStart = script.lastIndexOf("agent(", match.index);
    const window = script.slice(
      callStart >= 0 && match.index - callStart < 600
        ? callStart
        : Math.max(0, match.index - 200),
      Math.min(script.length, match.index + 200),
    );
    for (const role of collectDistinct(window, "agentType")) {
      addDistinct(info.rolesByPhase, title, role);
    }
    for (const model of collectDistinct(window, "model")) {
      addDistinct(info.modelsByPhase, title, model);
    }
  }

  return info;
}
