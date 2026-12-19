/**
 * Artifact files a workflow run produced, recognised from text the host
 * already sent us (result preview, log lines). Only paths that literally
 * appear there are returned — no artifacts are ever invented, and when
 * none are recognised the card shows no artifact row at all.
 */

const ARTIFACT_EXTENSIONS =
  "md|markdown|json|jsonl|txt|html|htm|csv|tsv|pdf|docx|xlsx|pptx|png|jpg|jpeg|gif|svg|log|yaml|yml";

// A path with at least one directory segment. Bare file names are not
// artifacts: any log line mentioning "data.json" would otherwise grow a
// clickable button for a file that may not exist. Quoted/backticked
// paths in JSON or prose are matched by scanning for the path itself
// and trimming surrounding punctuation afterwards.
const PATH_RE = new RegExp(
  String.raw`(?:~\/|\.{1,2}\/|\/)?(?:[\w@+.-]+\/)+[\w@+.-]+\.(?:${ARTIFACT_EXTENSIONS})\b`,
  "g",
);

const MAX_ARTIFACTS = 8;

export function extractArtifactPaths(texts: (string | undefined)[]): string[] {
  const seen: string[] = [];
  for (const text of texts) {
    if (!text) {
      continue;
    }
    for (const match of text.matchAll(PATH_RE)) {
      let path = match[0];
      // Skip URLs and version-like fragments ("v1.2.json" inside a word is
      // still a file name, but "https://x/report.md" is not a local file).
      const tokenStart =
        Math.max(
          text.lastIndexOf(" ", match.index),
          text.lastIndexOf('"', match.index),
          text.lastIndexOf("'", match.index),
          text.lastIndexOf("`", match.index),
        ) + 1;
      if (text.slice(tokenStart, match.index).includes(":/")) {
        continue;
      }
      path = path.replace(/^[("'`]+|[)"'`,;:]+$/g, "");
      if (!path || path.includes("://")) {
        continue;
      }
      if (!seen.includes(path)) {
        seen.push(path);
        if (seen.length >= MAX_ARTIFACTS) {
          return seen;
        }
      }
    }
  }
  return seen;
}

export function artifactDisplayName(path: string): string {
  const parts = path.split("/").filter(Boolean);
  return parts[parts.length - 1] ?? path;
}
