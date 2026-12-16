/**
 * Dependency audit with an explicit allowlist.
 *
 * `npm audit` is run against every lockfile this repository ships. High and
 * critical advisories fail the check unless their advisory id is listed in
 * scripts/audit-allowlist.json for that directory. An allowlist entry is a
 * decision to ship despite a known advisory; the list is empty until someone
 * makes that decision and should shrink, never grow silently.
 */
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";

const root = path.resolve(import.meta.dirname, "..");
const allowlistFile = path.join(import.meta.dirname, "audit-allowlist.json");
const allowlist = JSON.parse(fs.readFileSync(allowlistFile, "utf8"));

function audit(dir) {
  let stdout = "";
  try {
    stdout = execFileSync("npm", ["audit", "--json"], {
      cwd: path.join(root, dir),
      encoding: "utf8",
      stdio: ["ignore", "pipe", "pipe"],
    });
  } catch (error) {
    stdout = typeof error.stdout === "string" ? error.stdout : "";
    if (!stdout.trim()) {
      throw new Error(
        `npm audit failed in ${dir}: ${error.stderr?.toString?.() ?? error.message}`,
      );
    }
  }
  return JSON.parse(stdout);
}

function advisoryId(via) {
  const ghsa = typeof via.url === "string" && via.url.match(/GHSA-[a-z0-9-]+/i);
  if (ghsa) return ghsa[0].toUpperCase();
  if (via.source !== undefined) return String(via.source);
  return via.title ?? "unknown";
}

let failed = false;
for (const [dir, allowedIds] of Object.entries(allowlist)) {
  const report = audit(dir);
  if (report.error || report.message) {
    console.error(
      `${dir}: npm audit error: ${report.message ?? report.error?.summary ?? report.error?.detail ?? "unknown error"}`,
    );
    failed = true;
    continue;
  }
  const allowed = new Set((allowedIds ?? []).map((id) => String(id).toUpperCase()));
  const blocking = [];
  const waived = [];
  for (const [name, vulnerability] of Object.entries(
    report.vulnerabilities ?? {},
  )) {
    for (const via of vulnerability.via ?? []) {
      if (!via || typeof via !== "object") continue;
      const severity = String(via.severity ?? vulnerability.severity ?? "");
      if (severity !== "high" && severity !== "critical") continue;
      const id = advisoryId(via);
      const entry = `${name} ${severity}: ${via.title ?? id} (${id})`;
      if (allowed.has(id)) waived.push(entry);
      else blocking.push(entry);
    }
  }
  if (waived.length > 0) {
    console.log(`${dir}: ${waived.length} allowlisted high/critical advisory(ies)`);
  }
  if (blocking.length > 0) {
    failed = true;
    console.error(`${dir}: ${blocking.length} unallowlisted advisory(ies):`);
    for (const entry of blocking) console.error(`  - ${entry}`);
  } else {
    console.log(`${dir}: ok`);
  }
}

if (failed) {
  console.error(
    "\nFix the dependency, or add the advisory id to scripts/audit-allowlist.json with a reason.",
  );
  process.exit(1);
}
