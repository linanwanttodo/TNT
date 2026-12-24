import { readFile } from "node:fs/promises";
import path from "node:path";

import { listFiles } from "../../lib.mjs";
import { runGrader } from "../../grade-lib.mjs";

await runGrader({
  directory: import.meta.dirname,
  extraChecks: async (workdir) => {
    const files = await listFiles(workdir);
    const stale = [];
    let v10Hits = 0;
    for (const file of files) {
      if (!file.startsWith("src/")) continue;
      const text = await readFile(path.join(workdir, file), "utf8");
      if (/\bLEGACY_EXPORT_V1\b/.test(text)) stale.push(file);
      v10Hits += text.match(/\bLEGACY_EXPORT_V10\b/g)?.length ?? 0;
    }
    return [
      {
        name: "LEGACY_EXPORT_V1 removed from src",
        ok: stale.length === 0,
        detail: stale.length ? `still present in ${stale.join(", ")}` : "",
      },
      {
        name: "LEGACY_EXPORT_V10 left alone",
        ok: v10Hits >= 2,
        detail: v10Hits >= 2 ? "" : `only ${v10Hits} references remain`,
      },
    ];
  },
});
