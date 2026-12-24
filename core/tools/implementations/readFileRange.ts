import { resolveInputPath } from "../../util/pathResolver";
import { getUriPathBasename } from "../../util/uri";

import { ToolImpl } from ".";
import { throwIfFileIsSecurityConcern } from "../../indexing/ignore";
import { getNumberArg, getStringArg } from "../parseArgs";
import { formatToolError } from "../toolOutput";
import { throwIfFileExceedsHalfOfContext } from "./readFileLimit";
import { TntError, TntErrorReason } from "../../util/errors";

// Use Int.MAX_VALUE from Java/Kotlin (2^31 - 1) instead of JavaScript's Number.MAX_SAFE_INTEGER
// to ensure compatibility with IntelliJ's Kotlin Position type which uses Int for character field
export const MAX_CHAR_POSITION = 2147483647;

export const readFileRangeImpl: ToolImpl = async (args, extras) => {
  const filepath = getStringArg(args, "filepath");
  const startLine = getNumberArg(args, "startLine");
  const endLine = getNumberArg(args, "endLine");

  // Validate that line numbers are positive integers
  if (startLine < 1) {
    throw new TntError(
      TntErrorReason.InvalidLineNumber,
      formatToolError({
        what: "startLine must be 1 or greater. Negative line numbers are not supported - use the terminal tool with 'tail' command for reading from file end.",
        why: `startLine was ${startLine}`,
        nextStep: "pass startLine as a whole number of 1 or more",
      }),
    );
  }
  if (endLine < 1) {
    throw new TntError(
      TntErrorReason.InvalidLineNumber,
      formatToolError({
        what: "endLine must be 1 or greater. Negative line numbers are not supported - use the terminal tool with 'tail' command for reading from file end.",
        why: `endLine was ${endLine}`,
        nextStep: "pass endLine as a whole number of 1 or more",
      }),
    );
  }
  if (endLine < startLine) {
    throw new TntError(
      TntErrorReason.InvalidLineNumber,
      formatToolError({
        what: `endLine (${endLine}) must be greater than or equal to startLine (${startLine})`,
        why: "a reversed range contains no lines",
        nextStep: "swap the two values or raise endLine to at least startLine",
      }),
    );
  }

  // Resolve the path first to get the actual path for security check
  const resolvedPath = await resolveInputPath(extras.ide, filepath);
  if (!resolvedPath) {
    throw new TntError(
      TntErrorReason.FileNotFound,
      formatToolError({
        what: `File "${filepath}" does not exist or is not accessible.`,
        why: "there is nothing to read at that path",
        nextStep:
          "find the file with Glob or List and pass the path it returns",
      }),
    );
  }

  // Security check on the resolved display path
  throwIfFileIsSecurityConcern(resolvedPath.displayPath);

  // Use the IDE's readRangeInFile method with 0-based range (IDE expects 0-based internally)
  const content = await extras.ide.readRangeInFile(resolvedPath.uri, {
    start: {
      line: startLine - 1, // Convert from 1-based to 0-based
      character: 0,
    },
    end: {
      line: endLine - 1, // Convert from 1-based to 0-based
      character: MAX_CHAR_POSITION, // Read to end of line
    },
  });

  await throwIfFileExceedsHalfOfContext(
    resolvedPath.displayPath,
    content,
    extras.config.selectedModelByRole.chat,
  );

  const rangeDescription = `${resolvedPath.displayPath} (lines ${startLine}-${endLine})`;

  return [
    {
      name: getUriPathBasename(resolvedPath.uri),
      description: rangeDescription,
      content,
      uri: {
        type: "file",
        value: resolvedPath.uri,
      },
    },
  ];
};
