import { withBasePath } from "./basePath";

export const SITE_NAME = "TNT";

export const SITE_DESCRIPTION =
  "Documentation for TNT, a terminal coding agent for software work: CLI, IDE extension, permissions, tools, MCP, hooks, sessions, and ACP.";

export const SITE_KEYWORDS = [
  "TNT",
  "terminal coding agent",
  "AI coding agent",
  "CLI coding assistant",
  "code agent",
  "MCP",
  "agent permissions",
  "ACP agent",
  "TNT docs",
];

/**
 * Origin of the deployed docs site. A GitHub Pages project site lives under
 * `/<repository>`, supplied through `NEXT_PUBLIC_BASE_PATH`; a custom domain
 * sets `NEXT_PUBLIC_SITE_URL` to its origin and leaves the base path empty.
 */
export const SITE_ORIGIN = (
  process.env.NEXT_PUBLIC_SITE_URL || "https://linanwanttodo.github.io"
).replace(/\/+$/, "");

export const SITE_URL = `${SITE_ORIGIN}${withBasePath("/")}`.replace(
  /\/+$/,
  "",
);

export const OG_IMAGE_PATH = "/og-image.png";

/** Absolute, deploy-aware URL for a root-relative site path. */
export function absoluteUrl(path: string): string {
  return `${SITE_ORIGIN}${withBasePath(path)}`;
}

export function ogImageUrl(): string {
  return absoluteUrl(OG_IMAGE_PATH);
}
