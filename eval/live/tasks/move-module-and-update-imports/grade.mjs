import { access, readFile } from "node:fs/promises";
import path from "node:path";

import { listFiles } from "../../lib.mjs";
import { runGrader } from "../../grade-lib.mjs";

await runGrader({
  directory: import.meta.dirname,
  extraChecks: async (workdir) => {
    let oldExists = true;
    try {
      await access(path.join(workdir, "src/legacy/retry.mjs"));
    } catch {
      oldExists = false;
    }
    const files = await listFiles(workdir);
    const hits = [];
    for (const file of files) {
      if (!file.startsWith("src/")) continue;
      const text = await readFile(path.join(workdir, file), "utf8");
      if (text.includes("legacy/retry")) hits.push(file);
    }
    return [
      {
        name: "old module deleted",
        ok: !oldExists,
        detail: oldExists ? "src/legacy/retry.mjs still exists" : "",
      },
      {
        name: "no stale legacy/retry imports",
        ok: hits.length === 0,
        detail: hits.length ? `still referenced in ${hits.join(", ")}` : "",
      },
    ];
  },
});
