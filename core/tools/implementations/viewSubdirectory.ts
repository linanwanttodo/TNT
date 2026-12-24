import generateRepoMap from "../../util/generateRepoMap";
import { resolveInputPath } from "../../util/pathResolver";

import { ToolImpl } from ".";
import { TntError, TntErrorReason } from "../../util/errors";
import { getStringArg } from "../parseArgs";
import { formatToolError } from "../toolOutput";

export const viewSubdirectoryImpl: ToolImpl = async (args: any, extras) => {
  const directory_path = getStringArg(args, "directory_path");

  const resolvedPath = await resolveInputPath(extras.ide, directory_path);

  if (!resolvedPath) {
    throw new TntError(
      TntErrorReason.DirectoryNotFound,
      formatToolError({
        what: `Directory path "${directory_path}" does not exist or is not accessible.`,
        why: "there is no directory to map at that path",
        nextStep:
          "check the path with Glob or List, or pass a directory that exists inside the workspace",
      }),
    );
  }

  // Check if the resolved path actually exists
  const exists = await extras.ide.fileExists(resolvedPath.uri);
  if (!exists) {
    throw new TntError(
      TntErrorReason.DirectoryNotFound,
      formatToolError({
        what: `Directory path "${directory_path}" does not exist or is not accessible.`,
        why: "there is no directory to map at that path",
        nextStep:
          "check the path with Glob or List, or pass a directory that exists inside the workspace",
      }),
    );
  }

  const repoMap = await generateRepoMap(extras.llm, extras.ide, {
    dirUris: [resolvedPath.uri],
    outputRelativeUriPaths: true,
    includeSignatures: false,
  });

  return [
    {
      name: "Repo map",
      description: `Map of ${resolvedPath.displayPath}`,
      content: repoMap,
    },
  ];
};
