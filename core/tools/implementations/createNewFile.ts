import { inferResolvedUriFromRelativePath } from "../../util/ideUtils";

import { ToolImpl } from ".";
import { throwIfFileIsSecurityConcern } from "../../indexing/ignore";
import { getCleanUriPath, getUriPathBasename } from "../../util/uri";
import { getStringArg } from "../parseArgs";
import { formatToolError } from "../toolOutput";
import { TntError, TntErrorReason } from "../../util/errors";

export const createNewFileImpl: ToolImpl = async (args, extras) => {
  const filepath = getStringArg(args, "filepath");
  const contents = getStringArg(args, "contents", true);

  const resolvedFileUri = await inferResolvedUriFromRelativePath(
    filepath,
    extras.ide,
  );
  if (resolvedFileUri) {
    throwIfFileIsSecurityConcern(getCleanUriPath(resolvedFileUri));
    const exists = await extras.ide.fileExists(resolvedFileUri);
    if (exists) {
      throw new TntError(
        TntErrorReason.FileAlreadyExists,
        formatToolError({
          what: `File ${filepath} already exists. Use the edit tool to edit this file`,
          why: "creating a file only writes a new path",
          nextStep:
            "read the file and use Edit for part of it, or Write to replace the whole file",
        }),
      );
    }
    await extras.ide.writeFile(resolvedFileUri, contents);
    await extras.ide.openFile(resolvedFileUri);
    await extras.ide.saveFile(resolvedFileUri);
    if (extras.codeBaseIndexer) {
      void extras.codeBaseIndexer?.refreshCodebaseIndexFiles([resolvedFileUri]);
    }
    return [
      {
        name: getUriPathBasename(resolvedFileUri),
        description: getCleanUriPath(resolvedFileUri),
        content: "File created successfuly",
        uri: {
          type: "file",
          value: resolvedFileUri,
        },
      },
    ];
  } else {
    throw new TntError(
      TntErrorReason.PathResolutionFailed,
      formatToolError({
        what: "Failed to resolve path",
        why: `the path ${filepath} could not be placed inside an open workspace`,
        nextStep:
          "pass a path relative to the workspace root, and check the parent directory with List or Glob",
      }),
    );
  }
};
