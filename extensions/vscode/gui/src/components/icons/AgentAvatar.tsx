import type { CSSProperties } from "react";

import { TNT_SIGNET_PATH } from "./tntMark";

/**
 * Hand-drawn SVG marks for agents and kernels. The TNT kernel uses the
 * repository's own signet; the bundled ACP backends use their recognizable
 * glyphs and custom adapters a plug. Subagent avatars are original little
 * robots distinguished by a role prop.
 *
 * The workflow panel (separate branch) should reuse WorkflowIcon and
 * AgentAvatar for its chips/rows so both surfaces share one icon set.
 */

export const AGENT_ROLES = [
  "explore",
  "write",
  "security",
  "docs",
  "fix",
  "chat",
  "voice",
  "plan",
  "review",
  "build",
  "verify",
  "grow",
] as const;

export type AgentRole = (typeof AGENT_ROLES)[number];

/** Macaron background + accent per role. Avatar art, not UI chrome, so the
 * palette is fixed instead of following theme variables. */
const ROLE_PALETTE: Record<AgentRole, { bg: string; accent: string }> = {
  explore: { bg: "#cdeffd", accent: "#2b7fb8" },
  write: { bg: "#ffe3ec", accent: "#c2517d" },
  security: { bg: "#d9f2e2", accent: "#2e8b62" },
  docs: { bg: "#fff1c9", accent: "#b07d1e" },
  fix: { bg: "#ffe0d1", accent: "#c25e2e" },
  chat: { bg: "#e3dcff", accent: "#6a54c9" },
  voice: { bg: "#d6f5f0", accent: "#1f8a7d" },
  plan: { bg: "#fdeec9", accent: "#c2931a" },
  review: { bg: "#dce9ff", accent: "#3d63b8" },
  build: { bg: "#ffe9c4", accent: "#b8720f" },
  verify: { bg: "#d8f3dc", accent: "#2f7d4f" },
  grow: { bg: "#e2f6d8", accent: "#4d8f2f" },
};

const ROLE_KEYWORDS: Array<[AgentRole, RegExp]> = [
  // Specific roles first: "code-reviewer" is review, not write.
  ["review", /review|critic|评审|审查/i],
  ["security", /secur|audit|safe|安全|审计/i],
  ["verify", /verif|test|check|核验|验证|测试/i],
  ["fix", /fix|debug|repair|bug|修复|调试/i],
  ["explore", /explor|search|research|scout|investigat|探索|搜索|调研/i],
  ["docs", /doc|readme|document|文档/i],
  ["voice", /voice|speech|audio|语音/i],
  ["plan", /plan|architect|规划|计划/i],
  ["build", /build|deploy|ci|构建|部署/i],
  ["grow", /grow|learn|improv|生长|学习/i],
  ["chat", /chat|talk|对话|聊天/i],
  ["write", /writ|edit|author|code|编写|写作|编码/i],
];

/** Deterministic role for an agent name/type: keyword match, else hash. */
export function agentRoleForName(name: string): AgentRole {
  for (const [role, pattern] of ROLE_KEYWORDS) {
    if (pattern.test(name)) {
      return role;
    }
  }
  // FNV-1a hash so the same agent always gets the same avatar.
  let hash = 0x811c9dc5;
  for (let i = 0; i < name.length; i++) {
    hash ^= name.charCodeAt(i);
    hash = Math.imul(hash, 0x01000193);
  }
  return AGENT_ROLES[Math.abs(hash) % AGENT_ROLES.length];
}

/** Tool names that spawn a subagent and should carry an avatar. */
export function isSubagentToolName(toolName?: string): boolean {
  if (!toolName) {
    return false;
  }
  return /^(task|agent|subagent|sub_agent|spawn_?agent|delegate|workflow)$/i.test(
    toolName.trim(),
  );
}

/** Role prop drawn in the badge at the avatar's bottom-right (24x24 box). */
function RoleProp({ role, accent }: { role: AgentRole; accent: string }) {
  const stroke = {
    fill: "none",
    stroke: accent,
    strokeWidth: 2,
    strokeLinecap: "round" as const,
    strokeLinejoin: "round" as const,
  };
  switch (role) {
    case "explore":
      return (
        <g {...stroke}>
          <circle cx="10.5" cy="10.5" r="5.5" />
          <path d="M14.5 14.5 L19 19" />
        </g>
      );
    case "write":
      return (
        <g {...stroke}>
          <path d="M16.5 4.5 l3 3 L9 18 l-4 1 1-4 Z" />
          <path d="M14.5 6.5 l3 3" />
        </g>
      );
    case "security":
      return (
        <g {...stroke}>
          <path d="M12 3 l7 2.5 V11 c0 4.5-3 7.5-7 9 c-4-1.5-7-4.5-7-9 V5.5 Z" />
          <path d="M9 11.5 l2 2 l4-4" />
        </g>
      );
    case "docs":
      return (
        <g {...stroke}>
          <path d="M12 6 C10 4.5 7 4.5 5 5.5 V19 c2-1 5-1 7 0.5 c2-1.5 5-1.5 7-0.5 V5.5 C17 4.5 14 4.5 12 6 Z" />
          <path d="M12 6 V19.5" />
        </g>
      );
    case "fix":
      return (
        <g {...stroke}>
          <path d="M15.5 4 a5 5 0 0 0-6.3 6.3 L4 15.5 a2.4 2.4 0 1 0 3.4 3.4 l5.2-5.2 A5 5 0 0 0 19 7.5 l-3.2 3.2 -2.8-0.7 -0.7-2.8 Z" />
        </g>
      );
    case "chat":
      return (
        <g {...stroke}>
          <path d="M4 5 h16 v10 H10 l-4.5 4 V15 H4 Z" />
          <path d="M8 10 h.01 M12 10 h.01 M16 10 h.01" strokeWidth={2.6} />
        </g>
      );
    case "voice":
      return (
        <g {...stroke}>
          <path d="M5 15 v-2 a7 7 0 0 1 14 0 v2" />
          <rect x="3.5" y="14" width="4" height="6" rx="2" />
          <rect x="16.5" y="14" width="4" height="6" rx="2" />
          <path d="M19 20 a3 3 0 0 1-3 2 h-2" />
        </g>
      );
    case "plan":
      return (
        <path
          {...stroke}
          d="M12 3.5 l2.6 5.4 5.9.8 -4.3 4.1 1 5.9 -5.2-2.8 -5.2 2.8 1-5.9 L3.5 9.7 l5.9-.8 Z"
        />
      );
    case "review":
      return (
        <g {...stroke}>
          <circle cx="7.5" cy="13" r="4" />
          <circle cx="16.5" cy="13" r="4" />
          <path d="M11.5 13 h1 M3.5 12 L2 9 M20.5 12 L22 9" />
        </g>
      );
    case "build":
      return (
        <g {...stroke}>
          <path d="M5 16 a7 7 0 0 1 5-6.7 V7 h4 v2.3 a7 7 0 0 1 5 6.7 Z" />
          <path d="M3 19 h18" />
        </g>
      );
    case "verify":
      return (
        <g {...stroke}>
          <circle cx="10.5" cy="10.5" r="6" />
          <path d="M15 15 L20 20" />
          <path d="M7.8 10.6 l2 2 l3.6-3.8" />
        </g>
      );
    case "grow":
      return (
        <g {...stroke}>
          <path d="M12 21 V11" />
          <path d="M12 11 C12 7.5 9.5 5 5.5 5 c0 4 2.5 6.5 6.5 6 Z" />
          <path d="M12 9 C12 6 14 4 17.5 4 c0 3.5-2 5.5-5.5 5 Z" />
        </g>
      );
  }
}

export function AgentAvatar({
  name,
  role,
  size = 28,
  style,
}: {
  /** Agent name/type; hashed to a role when `role` is not given. */
  name?: string;
  role?: AgentRole;
  size?: number;
  style?: CSSProperties;
}) {
  const resolved = role ?? agentRoleForName(name ?? "agent");
  const { bg, accent } = ROLE_PALETTE[resolved];
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 48 48"
      role="img"
      aria-label={`${resolved} agent`}
      data-agent-role={resolved}
      style={{ flex: "none", ...style }}
    >
      <rect x="1" y="1" width="46" height="46" rx="12" fill={bg} />
      {/* antenna */}
      <path
        d="M24 6 v5"
        stroke={accent}
        strokeWidth="2.4"
        strokeLinecap="round"
      />
      <circle cx="24" cy="5" r="2.4" fill={accent} />
      {/* robot head */}
      <rect
        x="11"
        y="12"
        width="26"
        height="22"
        rx="8"
        fill="#ffffff"
        stroke={accent}
        strokeWidth="2.2"
      />
      <circle cx="19" cy="22" r="2.2" fill={accent} />
      <circle cx="29" cy="22" r="2.2" fill={accent} />
      <path
        d="M20 28.5 q4 2.6 8 0"
        fill="none"
        stroke={accent}
        strokeWidth="2"
        strokeLinecap="round"
      />
      <circle cx="15.5" cy="26.5" r="1.8" fill={accent} opacity="0.35" />
      <circle cx="32.5" cy="26.5" r="1.8" fill={accent} opacity="0.35" />
      {/* role badge */}
      <circle
        cx="36"
        cy="36"
        r="10"
        fill="#ffffff"
        stroke={accent}
        strokeWidth="2"
      />
      <g transform="translate(27.6 27.6) scale(0.7)">
        <RoleProp role={resolved} accent={accent} />
      </g>
    </svg>
  );
}

/** Parallel fork: one node splitting into three lanes. */
export function WorkflowIcon({
  size = 16,
  style,
}: {
  size?: number;
  style?: CSSProperties;
}) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      role="img"
      aria-label="workflow"
      style={{ flex: "none", ...style }}
    >
      <g
        fill="none"
        stroke="currentColor"
        strokeWidth="1.8"
        strokeLinecap="round"
      >
        <path d="M5 12 h4 M9 12 C13 12 13 5 17 5 M9 12 h8 M9 12 C13 12 13 19 17 19" />
      </g>
      <circle cx="4" cy="12" r="2.2" fill="currentColor" />
      <circle cx="19.5" cy="5" r="2.2" fill="currentColor" />
      <circle cx="19.5" cy="12" r="2.2" fill="currentColor" />
      <circle cx="19.5" cy="19" r="2.2" fill="currentColor" />
    </svg>
  );
}

export type KernelMark = "tnt" | "claude" | "codex" | "gemini" | "acp";

export function kernelMarkFor(kernelId: string, name?: string): KernelMark {
  const haystack = `${kernelId} ${name ?? ""}`.toLowerCase();
  if (kernelId === "tnt") return "tnt";
  if (haystack.includes("claude")) return "claude";
  if (haystack.includes("codex")) return "codex";
  if (haystack.includes("gemini")) return "gemini";
  return "acp";
}

/**
 * Kernel mark shown before the model name for external kernels (native TNT
 * uses the repository's own signet). Other kernels use their recognizable
 * marks - Claude's sunburst, the Codex terminal, Gemini's spark - and an
 * adapter plug for custom ACP backends, never initials.
 */
export function KernelIcon({
  kernelId,
  name,
  size = 16,
  style,
}: {
  kernelId: string;
  name?: string;
  size?: number;
  style?: CSSProperties;
}) {
  const mark = kernelMarkFor(kernelId, name);
  const palette: Record<KernelMark, { bg: string; fg: string }> = {
    tnt: { bg: "#d9f2e2", fg: "#2e8b62" },
    claude: { bg: "#f7ece6", fg: "#d97757" },
    codex: { bg: "#1f1f1f", fg: "#ffffff" },
    gemini: { bg: "#e9edff", fg: "#5b7cfa" },
    acp: { bg: "#e8e8e8", fg: "#4a4a4a" },
  };
  const { bg, fg } = palette[mark];
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      role="img"
      aria-label={`${name ?? kernelId} kernel`}
      data-kernel-mark={mark}
      style={{ flex: "none", ...style }}
    >
      <rect x="1" y="1" width="22" height="22" rx="6" fill={bg} />
      {mark === "tnt" && (
        <g transform="translate(4.2 4.4) scale(0.147)">
          <path d={TNT_SIGNET_PATH} fill={fg} />
        </g>
      )}
      {mark === "claude" && (
        <g
          stroke={fg}
          strokeWidth="2.1"
          strokeLinecap="round"
          fill="none"
        >
          <path d="M12 5.2 V18.8" />
          <path d="M5.2 12 H18.8" />
          <path d="M7.2 7.2 L16.8 16.8" />
          <path d="M16.8 7.2 L7.2 16.8" />
          <path d="M12 6.4 L10.9 8.2 M12 6.4 L13.1 8.2" />
          <path d="M12 17.6 L10.9 15.8 M12 17.6 L13.1 15.8" />
        </g>
      )}
      {mark === "codex" && (
        <g
          fill="none"
          stroke={fg}
          strokeWidth="1.9"
          strokeLinecap="round"
          strokeLinejoin="round"
        >
          <path d="M6.4 8.2 L10.2 12 L6.4 15.8" />
          <path d="M12.4 15.8 H17.6" />
        </g>
      )}
      {mark === "gemini" && (
        <>
          <path
            d="M12 4.2 C12.6 8.4 15.1 10.9 19.3 11.5 C15.1 12.1 12.6 14.6 12 18.8 C11.4 14.6 8.9 12.1 4.7 11.5 C8.9 10.9 11.4 8.4 12 4.2 Z"
            fill={fg}
          />
          <path
            d="M18 15.4 C18.2 17 19.1 17.9 20.7 18.1 C19.1 18.3 18.2 19.2 18 20.8 C17.8 19.2 16.9 18.3 15.3 18.1 C16.9 17.9 17.8 17 18 15.4 Z"
            fill="#a06be0"
          />
        </>
      )}
      {mark === "acp" && (
        <g
          fill="none"
          stroke={fg}
          strokeWidth="1.9"
          strokeLinecap="round"
          strokeLinejoin="round"
        >
          <path d="M9 5.5 V8 M15 5.5 V8" />
          <path d="M7 8 H17 V12.2 A5 5 0 0 1 12 17.2 A5 5 0 0 1 7 12.2 Z" />
          <path d="M12 17.2 V20" />
        </g>
      )}
    </svg>
  );
}
