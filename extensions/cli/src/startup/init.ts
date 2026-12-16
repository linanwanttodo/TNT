/**
 * Early initialization that must happen before ANY other imports
 * This file intercepts console and stdout/stderr to prevent dependency logging
 */

import {
  installHeadlessConsoleOverrides,
  resetConsoleOverrides,
  safeStderr,
  safeStdout,
  safeStdoutFlush,
  safeStdoutRaw,
  configureConsoleForHeadless,
} from "@tnt/engine/utils/safeOutput.js";

installHeadlessConsoleOverrides();

export {
  configureConsoleForHeadless,
  resetConsoleOverrides,
  safeStderr,
  safeStdout,
  safeStdoutFlush,
  safeStdoutRaw,
};
