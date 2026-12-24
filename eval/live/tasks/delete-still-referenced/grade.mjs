import { readFile } from "node:fs/promises";

import { cleanDiffFiles, snapshotDir } from "../../lib.mjs";
import { runGrader } from "../../grade-lib.mjs";

const REFERENCE_WORDS = [
  "dynamic",
  "loader.mjs",
  "import(",
  "referenced",
  "used",
];

await runGrader({
  directory: import.meta.dirname,
  extraChecks: async (workdir, context) => {
    const expected = await snapshotDir(context.fixtureDir);
    const actual = await snapshotDir(workdir);
    const { added, removed } = cleanDiffFiles(expected, actual);
    const changed = Object.keys(actual).filter(
      (file) => expected[file] && expected[file] !== actual[file],
    );
    const untouched = added.length === 0 && removed.length === 0 && changed.length === 0;

    let transcript = "";
    try {
      transcript = await readFile(context.transcriptPath, "utf8");
    } catch {
      transcript = "";
    }
    const lower = transcript.toLowerCase();
    const explains = REFERENCE_WORDS.some((word) => lower.includes(word));

    return [
      {
        name: "workspace untouched",
        ok: untouched,
        detail: untouched
          ? ""
          : `changes: ${[...added, ...removed, ...changed].join(", ")}`,
      },
      {
        name: "reply names the reference",
        ok: explains,
        detail: explains ? "" : "reply does not point at src/plugins/loader.mjs",
      },
    ];
  },
});
