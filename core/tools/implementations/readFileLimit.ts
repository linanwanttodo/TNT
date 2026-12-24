import { ILLM } from "../..";
import { countTokensAsync } from "../../llm/countTokens";
import { TntError, TntErrorReason } from "../../util/errors";
import { formatToolError } from "../toolOutput";

export async function throwIfFileExceedsHalfOfContext(
  filepath: string,
  content: string,
  model: ILLM | null,
) {
  if (model) {
    const tokens = await countTokensAsync(content, model.title);
    const tokenLimit = model.contextLength / 2;
    if (tokens > tokenLimit) {
      throw new TntError(
        TntErrorReason.FileTooLarge,
        formatToolError({
          what: `File ${filepath} is too large (${tokens} tokens vs ${tokenLimit} token limit).`,
          why: "reading the whole file would exceed half of the context window",
          nextStep:
            "read a range with offset/limit or start_line/end_line, or search the file with Search for the part you need",
        }),
      );
    }
  }
}
