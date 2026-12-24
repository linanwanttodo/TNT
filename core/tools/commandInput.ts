import { engineServices } from "../engine/context.js";
import {
  CommandInputCancelledError,
  CommandInputUnavailableError,
  commandInputService,
  type CommandInputPort,
} from "../services/CommandInputService.js";
import type { InteractivePrompt } from "./interactivePrompt.js";

export type CommandInputOutcome =
  | { status: "answered"; value: string }
  | { status: "cancelled" }
  | { status: "unavailable" };

function inputPort(): CommandInputPort {
  try {
    return engineServices().commandInput ?? commandInputService;
  } catch {
    return commandInputService;
  }
}

/**
 * Ask the surface for the answer to a command's prompt. Every failure is
 * classified rather than thrown: a cancelled prompt stops the command, and
 * an unattended run reports the prompt to the model instead of hanging.
 */
export async function requestCommandInput(
  prompt: InteractivePrompt,
  command: string,
  signal?: AbortSignal,
): Promise<CommandInputOutcome> {
  try {
    const value = await inputPort().requestInput(
      { prompt: prompt.prompt, masked: prompt.masked, command },
      signal,
    );
    return { status: "answered", value };
  } catch (error) {
    if (error instanceof CommandInputUnavailableError) {
      return { status: "unavailable" };
    }
    if (error instanceof CommandInputCancelledError) {
      return { status: "cancelled" };
    }
    return { status: "cancelled" };
  }
}
