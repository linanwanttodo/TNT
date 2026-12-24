export const EXTENSION_NAME = "tnt";

export const NEW_SESSION_TITLE = "New Session";

/** Title briefly used by the removed Agent window; old sessions keep it. */
export const LEGACY_NEW_SESSION_TITLE = "New Agent";

export function isDefaultSessionTitle(title: string | undefined): boolean {
  return title === NEW_SESSION_TITLE || title === LEGACY_NEW_SESSION_TITLE;
}

export const GITHUB_LINK =
  "https://github.com/linanwanttodo/TNT/issues/new/choose";
export const DISCUSSIONS_LINK =
  "https://github.com/linanwanttodo/TNT/discussions";
