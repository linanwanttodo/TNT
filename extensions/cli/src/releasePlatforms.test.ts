import fs from "fs";
import path from "path";
import { fileURLToPath } from "url";

import { describe, expect, it } from "vitest";

/**
 * The install instructions promise an archive for the reader's platform.
 * The release workflow decides which archives exist, so an instruction that
 * names a platform the workflow does not build is a promise nobody keeps:
 * macOS was still offered the curl installer after its matrix entries were
 * commented out, and the installer failed with "no downloadable asset".
 *
 * This reads the workflow and the instructions back and holds them together.
 */
const packageRoot = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "..",
);
const repoRoot = path.resolve(packageRoot, "..", "..");

function read(...segments: string[]): string {
  return fs.readFileSync(path.join(repoRoot, ...segments), "utf-8");
}

const workflow = read(".github", "workflows", "cli-release.yml");

/**
 * The platforms the release workflow builds an archive for. The commented
 * out entries are not builds, so they do not count.
 */
const builtPlatforms = [
  ...workflow.matchAll(/^[ \t]+platform: ([a-z0-9-]+)$/gm),
].map((match) => match[1]);

/** The platform families those archives belong to. */
const builtFamilies = new Set(
  builtPlatforms.map((platform) => platform.split("-")[0]),
);

/** The section of a document that tells the reader how to install. */
function installSection(markdown: string, heading: string): string {
  const start = markdown.indexOf(heading);
  if (start === -1) return "";
  const rest = markdown.slice(start + heading.length);
  const end = rest.search(/\n##\s/);
  return end === -1 ? rest : rest.slice(0, end);
}

/**
 * The labels of the code blocks that run the release installer. A block that
 * builds from a checkout is not one of them: it needs no published archive.
 */
function releaseInstallerLabels(markdown: string): string[] {
  const labels: string[] = [];
  let label = "";
  let inFence = false;
  let block = "";
  let blockLabel = "";
  for (const line of markdown.split("\n")) {
    if (line.trim().startsWith("```")) {
      if (inFence) {
        inFence = false;
        if (/install\.sh|install\.ps1/.test(block)) labels.push(blockLabel);
      } else {
        inFence = true;
        block = "";
        blockLabel = label;
      }
      continue;
    }
    if (inFence) {
      block += `${line}\n`;
      continue;
    }
    if (line.trim() === "") continue;
    label = line.trim();
  }
  return labels;
}

/** The platforms a label names. */
function platformsNamed(label: string): string[] {
  const text = label.toLowerCase();
  const named: string[] = [];
  if (/macos|mac os|darwin|os x/.test(text)) named.push("darwin");
  if (/linux/.test(text)) named.push("linux");
  if (/windows|powershell|ps1/.test(text)) named.push("win32");
  return named;
}

const documents = [
  {
    name: "README.md",
    labels: releaseInstallerLabels(
      installSection(read("README.md"), "## Install"),
    ),
  },
  {
    name: "extensions/cli/README.md",
    labels: releaseInstallerLabels(
      installSection(read("extensions", "cli", "README.md"), "## Installation"),
    ),
  },
  {
    name: "docs/snippets/cli-install.mdx",
    labels: releaseInstallerLabels(read("docs", "snippets", "cli-install.mdx")),
  },
];

describe("the install instructions match the release workflow", () => {
  it("reads the workflow's platform matrix", () => {
    expect(builtPlatforms.length).toBeGreaterThan(0);
    for (const platform of builtPlatforms) {
      expect(["linux", "darwin", "win32"]).toContain(platform.split("-")[0]);
    }
  });

  it("offers the release installer only for a platform it builds", () => {
    for (const document of documents) {
      expect(document.labels.length).toBeGreaterThan(0);
      for (const label of document.labels) {
        for (const platform of platformsNamed(label)) {
          expect(
            builtFamilies.has(platform),
            `${document.name} offers the release installer for ${platform} (${label}), which the release workflow does not build`,
          ).toBe(true);
        }
      }
    }
  });

  it("offers every platform the release workflow builds", () => {
    // Restoring the macOS entries has to restore the macOS instructions too,
    // otherwise the workflow and the docs drift apart again.
    for (const document of documents) {
      const offered = new Set(
        document.labels.flatMap((label) => platformsNamed(label)),
      );
      for (const platform of builtFamilies) {
        expect(
          offered.has(platform),
          `${document.name} does not offer the release installer for ${platform}, which the release workflow builds`,
        ).toBe(true);
      }
    }
  });

  it("tells a macOS reader what to do instead", () => {
    const rootReadme = read("README.md");
    expect(rootReadme).toContain("install-local.sh");
    expect(read("extensions", "cli", "README.md")).toContain(
      "install-local.sh",
    );
  });
});
