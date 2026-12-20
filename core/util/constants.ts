export const EXTENSION_NAME = "tnt";

export const NEW_SESSION_TITLE = "New Agent";

/** Title used before the Agent-window rename; old sessions on disk keep it. */
export const LEGACY_NEW_SESSION_TITLE = "New Session";

export function isDefaultSessionTitle(title: string | undefined): boolean {
  return title === NEW_SESSION_TITLE || title === LEGACY_NEW_SESSION_TITLE;
}

export const GITHUB_LINK =
  "https://github.com/linanwanttodo/TNT/issues/new/choose";
export const DISCUSSIONS_LINK =
  "https://github.com/linanwanttodo/TNT/discussions";
