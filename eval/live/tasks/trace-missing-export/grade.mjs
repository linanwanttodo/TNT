import { readFile } from "node:fs/promises";
import path from "node:path";

import { runGrader } from "../../grade-lib.mjs";

await runGrader({
  directory: import.meta.dirname,
  extraChecks: async (workdir) => {
    const index = await readFile(path.join(workdir, "src/index.mjs"), "utf8");
    return [
      {
        name: "entry point reuses readRetryAfter",
        ok:
          index.includes("parseRetry.mjs") &&
          index.includes("readRetryAfter") &&
          index.includes("parseRetryAfter"),
        detail: "src/index.mjs must re-export readRetryAfter from parseRetry.mjs",
      },
    ];
  },
});
