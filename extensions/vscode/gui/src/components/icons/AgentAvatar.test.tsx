import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import {
  AGENT_ROLES,
  AgentAvatar,
  WorkflowIcon,
  agentRoleForName,
  isSubagentToolName,
} from "./AgentAvatar";
import { KernelIcon, kernelMarkFor } from "./kernelIcons";

describe("agentRoleForName", () => {
  it("maps role keywords in English and Chinese", () => {
    expect(agentRoleForName("Explore")).toBe("explore");
    expect(agentRoleForName("code-reviewer")).toBe("review");
    expect(agentRoleForName("security-auditor")).toBe("security");
    expect(agentRoleForName("文档助手")).toBe("docs");
    expect(agentRoleForName("修复专家")).toBe("fix");
    expect(agentRoleForName("planner")).toBe("plan");
    expect(agentRoleForName("test-runner")).toBe("verify");
  });

  it("hashes unknown names deterministically into the 12 roles", () => {
    for (const name of ["alpha", "beta", "gamma", "delta", "epsilon"]) {
      const role = agentRoleForName(name);
      expect(AGENT_ROLES).toContain(role);
      expect(agentRoleForName(name)).toBe(role);
    }
  });
});

describe("isSubagentToolName", () => {
  it("recognizes subagent-spawning tools only", () => {
    for (const name of ["Task", "Agent", "subagent", "spawn_agent", "workflow"]) {
      expect(isSubagentToolName(name)).toBe(true);
    }
    for (const name of ["Read", "Bash", "Edit", undefined, ""]) {
      expect(isSubagentToolName(name)).toBe(false);
    }
  });
});

describe("icons render", () => {
  it("renders all 12 role avatars", () => {
    render(
      <div>
        {AGENT_ROLES.map((role) => (
          <AgentAvatar key={role} role={role} />
        ))}
      </div>,
    );
    for (const role of AGENT_ROLES) {
      expect(screen.getByLabelText(`${role} agent`)).toBeInTheDocument();
    }
  });

  it("renders workflow fork and kernel marks", () => {
    render(
      <div>
        <WorkflowIcon />
        <KernelIcon kernelId="claude-code" name="Claude Code" />
        <KernelIcon kernelId="codex" name="Codex" />
        <KernelIcon kernelId="gemini-cli" name="Gemini" />
        <KernelIcon kernelId="my-agent" name="Mine" />
      </div>,
    );
    expect(screen.getByLabelText("workflow")).toBeInTheDocument();
    expect(kernelMarkFor("claude-code")).toBe("claude");
    expect(kernelMarkFor("codex-acp")).toBe("codex");
    expect(kernelMarkFor("gemini")).toBe("gemini");
    expect(kernelMarkFor("tnt")).toBe("tnt");
    expect(kernelMarkFor("whatever")).toBe("acp");

    const { container } = render(
      <div>
        <KernelIcon kernelId="tnt" name="TNT" />
        <KernelIcon kernelId="my-agent" name="Mine" />
      </div>,
    );
    const tnt = container.querySelector('[data-kernel-mark="tnt"]');
    expect(tnt?.querySelector("path")).not.toBeNull();
    const custom = container.querySelector('[data-kernel-mark="acp"]');
    // Custom ACP backends use a plug mark, never an initial letter.
    expect(custom?.querySelector("text")).toBeNull();
    expect(custom?.querySelectorAll("path").length).toBeGreaterThan(0);
    for (const mark of ["claude", "codex", "gemini", "acp"]) {
      const svg = container.querySelector(`[data-kernel-mark="${mark}"]`) ??
        document.querySelector(`[data-kernel-mark="${mark}"]`);
      expect(svg?.querySelector("text")).toBeNull();
    }
  });
});
