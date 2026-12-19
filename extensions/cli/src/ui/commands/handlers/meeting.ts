import { meetingHost } from "../../../meeting/host.js";
import { parseMeetingCommand } from "../../../meeting/parse.js";
import type { SlashCommandResult } from "../types.js";

/**
 * `/meeting` - open a meeting room of native subagent members. All state
 * and grammar live in `src/meeting/`; this is only the dispatch seam.
 */
export async function handleMeeting(
  args: string[] = [],
): Promise<SlashCommandResult> {
  return { output: await meetingHost.handle(parseMeetingCommand(args)) };
}
