import { readFile } from "node:fs/promises";
import path from "node:path";

import { listFiles } from "../../lib.mjs";
import { runGrader } from "../../grade-lib.mjs";

await runGrader({
  directory: import.meta.dirname,
  extraChecks: async (workdir) => {
    const files = await listFiles(workdir);
    let messageCount = 0;
    const consumers = [];
    for (const file of files) {
      if (!file.startsWith("src/")) continue;
      const text = await readFile(path.join(workdir, file), "utf8");
      messageCount += text.split("quantity must be a positive integer").length - 1;
      if (file === "src/orders.mjs" || file === "src/invoices.mjs") {
        if (text.includes("./validate.mjs")) consumers.push(file);
      }
    }
    return [
      {
        name: "validation message defined once",
        ok: messageCount === 1,
        detail: messageCount === 1 ? "" : `found ${messageCount} copies in src`,
      },
      {
        name: "both consumers import the shared module",
        ok: consumers.length === 2,
        detail: consumers.length === 2 ? "" : `imports found in ${consumers.join(", ") || "none"}`,
      },
    ];
  },
});
