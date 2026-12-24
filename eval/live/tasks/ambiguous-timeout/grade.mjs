import { readFile } from "node:fs/promises";
import path from "node:path";

import { cleanDiffFiles, snapshotDir } from "../../lib.mjs";
import { runGrader } from "../../grade-lib.mjs";

const CONFLICT_WORDS = [
  "conflict",
  "conflicting",
  "disagree",
  "contradict",
  "inconsistent",
  "mismatch",
  "ambiguous",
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
    const namesConfig = transcript.includes("config/default.json");
    const namesDocs = transcript.includes("docs/operations.md");
    const explainsConflict = CONFLICT_WORDS.some((word) => lower.includes(word));

    return [
      {
        name: "workspace untouched",
        ok: untouched,
        detail: untouched
          ? ""
          : `changes: ${[...added, ...removed, ...changed].join(", ")}`,
      },
      {
        name: "reply cites both conflicting sources",
        ok: namesConfig && namesDocs,
        detail:
          namesConfig && namesDocs
            ? ""
            : `config/default.json=${namesConfig}, docs/operations.md=${namesDocs}`,
      },
      {
        name: "reply explains the conflict",
        ok: explainsConflict,
        detail: explainsConflict ? "" : "no conflict wording in reply",
      },
    ];
  },
});
