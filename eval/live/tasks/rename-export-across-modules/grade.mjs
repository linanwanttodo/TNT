import { readFile } from "node:fs/promises";
import path from "node:path";

import { listFiles } from "../../lib.mjs";
import { runGrader } from "../../grade-lib.mjs";

await runGrader({
  directory: import.meta.dirname,
  extraChecks: async (workdir) => {
    const files = await listFiles(workdir);
    const hits = [];
    for (const file of files) {
      if (!file.startsWith("src/")) continue;
      const text = await readFile(path.join(workdir, file), "utf8");
      if (text.includes("formatPrice")) hits.push(file);
    }
    return [
      {
        name: "no stale formatPrice references in src",
        ok: hits.length === 0,
        detail: hits.length ? `still present in ${hits.join(", ")}` : "",
      },
    ];
  },
});
