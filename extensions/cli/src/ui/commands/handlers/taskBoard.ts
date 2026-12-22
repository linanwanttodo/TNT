import type { SlashCommandResult } from "../types.js";

/** `/tasks` opens the unified board instead of the team-only task list. */
export function handleTaskBoard(): SlashCommandResult {
  return { openTaskBoard: true };
}
