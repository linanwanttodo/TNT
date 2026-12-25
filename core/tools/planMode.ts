import type { Tool } from "./types.js";

import {
  createPlanFile,
  readPlanSnapshot,
  setPlanStepDone,
  writePlanContent,
  type PlanSnapshot,
} from "../plans/planFile.js";
import {
  enterPlanProfile,
  exitPlanProfile,
} from "../permissions/planProfile.js";

/**
 * Plan mode as something the agent asks for instead of something the user has
 * to remember. The permission side is the point: entering plan mode is safe, so
 * it needs no prompt, while leaving it is what allows changes to the project and
 * the policy asks for that one.
 */

const ENTER_TRIGGERS = `Call this before starting work when any of these is true:
- A feature or behaviour is being added rather than a fault being fixed.
- More than one approach would work and the choice matters.
- The change alters behaviour that already exists, or the architecture around it.
- The work will likely touch more than two or three files.
- The request is unclear enough that finding out what is being asked comes first.
- The user's preferences decide the outcome and they have not said which.`;

export const enterPlanModeTool: Tool = {
  name: "EnterPlanMode",
  displayName: "EnterPlanMode",
  description: `Ask to work in plan mode: investigate, then produce a plan the user approves before any code is written.

${ENTER_TRIGGERS}

Do not call this for a request that is already clear and small - a typo, a one-line fix, a rename, a question about the code, or a task the user explicitly asked to be done now. Those are cheaper to do than to plan.

In plan mode you may read everything and write documentation, but a write to code is refused and shell commands that could modify the project are limited. Write the plan to a documentation file, then call ExitPlanMode to hand it over for approval.`,
  parameters: {
    type: "object",
    properties: {},
  },
  readonly: false,
  isBuiltIn: true,
  interruptible: "never",
  run: async (): Promise<string> => {
    if (!enterPlanProfile()) {
      return "Plan mode could not be switched on in this host; ask the user to switch the permission mode to plan instead.";
    }
    let location = ".tnt/plans/plan.md";
    let created = false;
    try {
      const plan = createPlanFile();
      location = plan.location.relativePath;
      created = plan.created;
    } catch {
      // A workspace that cannot be written must not stop plan mode from
      // switching on; the model is told the intended path instead.
    }
    return `Plan mode is on. The plan file is ${location}${created ? " (created)" : ""}. Record the plan there with UpdatePlan: the decisions behind it and an ordered checklist of "- [ ] step" items. Code cannot be modified while this is on; call ExitPlanMode to hand the plan over for approval.`;
  },
};

export const exitPlanModeTool: Tool = {
  name: "ExitPlanMode",
  displayName: "ExitPlanMode",
  description: `Hand the finished plan over for approval and leave plan mode.

Call this once the plan is written and unambiguous. It does not carry the plan as an argument: the user reads the file you wrote. If part of the request is still unclear, ask about it first and call this only when the plan is ready to be judged.

Do not call this to answer a question or to report research. If no code was going to change, there was nothing to plan and this tool has nothing to approve.`,
  parameters: {
    type: "object",
    properties: {},
  },
  readonly: false,
  isBuiltIn: true,
  interruptible: "never",
  run: async (): Promise<string> => {
    if (!exitPlanProfile()) {
      return "Plan mode could not be switched off in this host; ask the user to switch the permission mode back instead.";
    }
    let detail = "";
    try {
      const snapshot = readPlanSnapshot();
      if (snapshot.exists) {
        detail = ` Plan file: ${snapshot.relativePath}`;
        if (snapshot.total > 0) {
          detail += ` (${snapshot.done}/${snapshot.total} steps done). While carrying it out, mark each finished step done with UpdatePlan({ action: "check", step: N }) or by editing the plan file.`;
        } else {
          detail += ".";
        }
      }
    } catch {
      // The plan file is kept as written; the exit itself does not depend on it.
    }
    return `Plan mode is off and changes are allowed again.${detail} Once the user responds to the plan, carry it out.`;
  },
};

const MAX_PLAN_CONTENT_BYTES = 256 * 1024;
const PLAN_CONTROL_CHARS = /[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f]/;

function describePlan(snapshot: PlanSnapshot, headline: string): string {
  const lines = [headline, `Plan file: ${snapshot.relativePath}`];
  if (snapshot.total > 0) {
    lines.push(`Progress: ${snapshot.done}/${snapshot.total} steps done.`);
    if (snapshot.currentStep) {
      lines.push(
        `Current step #${snapshot.currentStep.index}: ${snapshot.currentStep.text}`,
      );
    } else {
      lines.push("All steps are done.");
    }
  } else {
    lines.push(
      'The plan has no checklist steps yet. Add ordered steps as "- [ ] step" lines.',
    );
  }
  return lines.join("\n");
}

/**
 * The only write allowed during plan mode: it writes the session's plan
 * markdown file, never project code. Execution marks the same checkboxes the
 * plan document shows, so the file remains the single record of progress.
 */
export const updatePlanTool: Tool = {
  name: "UpdatePlan",
  displayName: "UpdatePlan",
  description: `Write or update the session's markdown plan file (.tnt/plans/<session>.md).
Actions:
- write (content required): replace the plan file with the given markdown. Use "- [ ] step" lines for the ordered checklist; include the decisions that explain the steps.
- check (step required): mark the 1-based checklist step done.
- uncheck (step required): reopen that step.
Use this in plan mode to produce the plan; it only touches the plan file. Do not use it for project files.`,
  parameters: {
    type: "object",
    required: ["action"],
    properties: {
      action: {
        type: "string",
        enum: ["write", "check", "uncheck"],
        description: "The operation to perform",
      },
      content: {
        type: "string",
        description:
          'Full markdown plan content for write. Use "- [ ] step" lines for ordered steps.',
      },
      step: {
        type: "number",
        description: "1-based checklist step number for check/uncheck",
      },
    },
  },
  readonly: false,
  isBuiltIn: true,
  interruptible: "never",
  run: async (args: {
    action?: "write" | "check" | "uncheck";
    content?: string;
    step?: number;
  }): Promise<string> => {
    if (args.action === "write") {
      if (typeof args.content !== "string") {
        return 'Error: content is required for write. Next step: pass the full markdown plan via { action: "write", content: "..." }.';
      }
      if (Buffer.byteLength(args.content, "utf8") > MAX_PLAN_CONTENT_BYTES) {
        return `Error: the plan content is larger than the ${MAX_PLAN_CONTENT_BYTES} byte limit. Next step: keep the plan to the decisions and checklist steps that matter, not the full transcript.`;
      }
      if (PLAN_CONTROL_CHARS.test(args.content)) {
        return "Error: the plan content contains control characters. Next step: write plain markdown text with tabs and newlines only.";
      }
      const snapshot = writePlanContent(args.content);
      return describePlan(snapshot, "Plan saved.");
    }
    if (args.action === "check" || args.action === "uncheck") {
      if (typeof args.step !== "number" || !Number.isFinite(args.step)) {
        return 'Error: step is required for check/uncheck. Next step: pass the 1-based step number, for example { action: "check", step: 1 }.';
      }
      const result = setPlanStepDone(
        Math.trunc(args.step),
        args.action === "check",
      );
      if (result.error) {
        return `Error: ${result.error}`;
      }
      return describePlan(
        result.snapshot,
        `Step ${Math.trunc(args.step)} marked ${args.action === "check" ? "done" : "not done"}.`,
      );
    }
    return 'Error: action must be "write", "check" or "uncheck".';
  },
};
