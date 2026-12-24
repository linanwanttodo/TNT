import * as path from "path";

import type { MemoryScope } from "./memoryTypes.js";

/**
 * Where memories live. Three scopes, three directories, and no fourth:
 *
 * - `~/.tnt/memory/` for a fact that follows the user between projects,
 * - `<project>/.tnt/memory/` for how this repository works,
 * - `~/.tnt/teams/<team>/memory/` for how a team works.
 *
 * The team directory reuses the global teams root the roster loader already
 * owns (`extensions/cli/src/team/loader.ts`), so a team's memories travel with
 * the machine the same way its rosters do. It is deliberately outside the
 * repository: `.tnt` is git-ignored and the memory clause forbids staging
 * anything in it, so a team memory committed to a repo would break that rule,
 * and one that silently stayed local would be invisible to the rest of the
 * team either way.
 */
export interface MemoryLocation {
  readonly dir: string;
  readonly scope: MemoryScope;
  readonly team?: string;
}

export const ARCHIVE_DIR = "archive";

export function globalMemoryDir(home: string): string {
  return path.join(home, "memory");
}

export function projectMemoryDir(cwd: string): string {
  return path.join(cwd, ".tnt", "memory");
}

export function teamMemoryDir(home: string, team: string): string {
  return path.join(home, "teams", team, "memory");
}

/**
 * Most specific first: a project memory wins over a team one with the same
 * name, and both win over a global one. The scan keeps the first header it
 * sees for a slug, so this order is the precedence.
 */
export function memoryLocations(options: {
  readonly home: string;
  readonly cwd: string;
  readonly activeTeam?: string;
}): MemoryLocation[] {
  const locations: MemoryLocation[] = [
    { dir: projectMemoryDir(options.cwd), scope: "project" },
  ];
  if (options.activeTeam) {
    locations.push({
      dir: teamMemoryDir(options.home, options.activeTeam),
      scope: "team",
      team: options.activeTeam,
    });
  }
  locations.push({ dir: globalMemoryDir(options.home), scope: "global" });
  return locations;
}

export function archiveDirOf(location: MemoryLocation): string {
  return path.join(location.dir, ARCHIVE_DIR);
}
