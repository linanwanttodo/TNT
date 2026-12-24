import { Command } from "../key/keyBindings.js";
import type { KeyMatchers } from "../key/keyMatchers.js";

import type { Key } from "./useKeypress.js";

/**
 * Whether a key press should toggle voice input. Legacy terminals send
 * Ctrl+Space as a bare NUL, so a user who binds `ctrl+space` still gets the
 * binding there without the default claiming Ctrl+Space everywhere.
 */
export function isVoiceToggleKey(key: Key, matchers: KeyMatchers): boolean {
  if (matchers[Command.VOICE_MODE_PTT](key)) {
    return true;
  }
  if (key.sequence === "\u0000") {
    return matchers[Command.VOICE_MODE_PTT]({
      ...key,
      name: "space",
      ctrl: true,
      shift: false,
      alt: false,
      cmd: false,
    });
  }
  return false;
}
