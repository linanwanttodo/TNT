import * as fs from "fs";
import fsPromises from "fs/promises";
import * as path from "path";

import { parseMarkdownRule } from "@tnt/config-yaml";
import { env } from "core/util/env.js";
import { workspaceRoot } from "core/util/workspaceScope.js";
import ignoreWalk from "ignore-walk";
import { z } from "zod";

import { isSkillEnabled } from "./skillsState.js";

// ignore-walk ships as CommonJS and Node cannot synthesize a named export for
// it, so the walker has to come off the default import instead.
const { WalkerSync } = ignoreWalk;

export interface Skill {
  name: string;
  description: string;
  path: string;
  /** Absolute SKILL.md path; `path` stays relative for display. */
  absolutePath?: string;
  content: string;
  files: string[];
  /** False when the operator disabled it in settings. */
  enabled?: boolean;
  /**
   * True when the skill stays out of the catalog the model picks from and
   * runs only when something names it: a slash command, or a Skills tool call
   * the user asked for.
   */
  disableModelInvocation?: boolean;
  /** Catalog group: frontmatter, contributing plugin, or install scope. */
  group?: string;
  groupDescription?: string;
}

/**
 * A skill-scan problem that has a readable fix. These stay apart from
 * `errors`: the skill still loads, and a shadowed copy or a link that leaves
 * the skills tree is something the operator should see, not a failure.
 */
export type SkillDiagnostic =
  | {
      kind: "duplicate";
      name: string;
      /** The skill that is kept: it sits on the earlier search path. */
      winnerPath: string;
      /** The skill that is skipped, because its name was taken already. */
      loserPath: string;
    }
  | {
      kind: "symlinkOutside";
      name: string;
      path: string;
      /** Directory the link resolves to. */
      target: string;
    };

export interface LoadSkillsResult {
  skills: Skill[];
  errors: { fatal: boolean; message: string }[];
  diagnostics: SkillDiagnostic[];
}

const skillFrontmatterSchema = z.object({
  name: z.string().min(1),
  description: z.string().min(1),
  group: z.string().min(1).optional(),
  groupDescription: z.string().min(1).optional(),
  "disable-model-invocation": z.boolean().optional(),
});

const SKILLS_DIR = "skills";

/**
 * Where skills are looked up, highest precedence first. A name found twice
 * keeps the earlier directory, so a workspace skill overrides the global skill
 * of the same name, and `.tnt` overrides `.claude` inside one workspace.
 * Plugin skills come after these three.
 */
export function skillSearchDirs(cwd: string): string[] {
  return [
    path.join(cwd, ".tnt", SKILLS_DIR),
    path.join(cwd, ".claude", SKILLS_DIR),
    path.join(env.continueHome, SKILLS_DIR),
  ];
}

/**get the relative path if the filePath is within the current working directory
 * otherwise return the absolute path
 */
function getRelativePath(cwd: string, filePath: string) {
  return filePath.startsWith(cwd)
    ? path.join(".", path.relative(cwd, filePath))
    : filePath;
}

function getFilePathsInSkillDirectory(
  cwd: string,
  skillFilePath: string,
): string[] {
  const skillDir = path.dirname(skillFilePath);
  if (!fs.existsSync(skillDir)) return [];

  const walker = new WalkerSync({
    path: skillDir,
    includeEmpty: false,
    follow: false,
  });

  const files = walker.start().result as string[];
  return files
    .map((filePath) => path.join(skillDir, filePath))
    .filter((filePath) => !filePath.endsWith("SKILL.md"))
    .map((filePath) => getRelativePath(cwd, filePath));
}

async function realPathOrSelf(target: string): Promise<string> {
  try {
    return await fsPromises.realpath(target);
  } catch {
    return path.resolve(target);
  }
}

function isInsidePath(target: string, root: string): boolean {
  const relative = path.relative(root, target);
  return (
    relative === "" ||
    (relative !== ".." &&
      !relative.startsWith(`..${path.sep}`) &&
      !path.isAbsolute(relative))
  );
}

interface SkillFile {
  /** SKILL.md under the path as configured, used for display. */
  skillFilePath: string;
  /** SKILL.md after following links, so one file reached twice loads once. */
  realPath: string;
  /** Skill folder after following links, for the out-of-tree check. */
  realSkillDir: string;
  /** True when the folder resolves outside the scanned skills directory. */
  outsideDir: boolean;
}

/**
 * The SKILL.md files one level under a skills directory. A skill folder is
 * often a symlink into a shared checkout, so the entry type comes from `stat`
 * and the paths from `realpath` rather than from the directory entry.
 */
async function getSkillFilesFromDir(dirPath: string): Promise<SkillFile[]> {
  let entries: fs.Dirent[];
  try {
    entries = await fsPromises.readdir(dirPath, { withFileTypes: true });
  } catch {
    return [];
  }
  const rootRealPath = await realPathOrSelf(dirPath);

  const files = await Promise.all(
    entries
      .filter((entry) => entry.isDirectory() || entry.isSymbolicLink())
      .map(async (entry): Promise<SkillFile | null> => {
        const skillDir = path.join(dirPath, entry.name);
        try {
          const stats = await fsPromises.stat(skillDir);
          if (!stats.isDirectory()) return null;
          const skillFilePath = path.join(skillDir, "SKILL.md");
          const realPath = await fsPromises.realpath(skillFilePath);
          const realSkillDir = await fsPromises.realpath(skillDir);
          return {
            skillFilePath,
            realPath,
            realSkillDir,
            outsideDir: !isInsidePath(realSkillDir, rootRealPath),
          };
        } catch {
          return null;
        }
      }),
  );

  return files
    .filter((file): file is SkillFile => file !== null)
    .sort((a, b) => a.skillFilePath.localeCompare(b.skillFilePath));
}

function skillKey(name: string): string {
  return name.trim().toLowerCase();
}

async function readSkillFile(
  skillFilePath: string,
  cwd: string,
  errors: LoadSkillsResult["errors"],
): Promise<Skill | undefined> {
  try {
    const content = await fsPromises.readFile(skillFilePath, "utf-8");
    const { frontmatter, markdown } = parseMarkdownRule(content) as {
      frontmatter: { name?: string; description?: string };
      markdown: string;
    };

    const validatedFrontmatter = skillFrontmatterSchema.parse(frontmatter);
    const inWorkspace = skillFilePath.startsWith(cwd + path.sep);

    return {
      name: validatedFrontmatter.name,
      description: validatedFrontmatter.description,
      content: markdown,
      group:
        validatedFrontmatter.group ?? (inWorkspace ? "workspace" : "global"),
      groupDescription:
        validatedFrontmatter.groupDescription ??
        (inWorkspace
          ? "Skills defined in this workspace"
          : "Skills installed for this machine"),
      disableModelInvocation:
        validatedFrontmatter["disable-model-invocation"] === true,
      path: getRelativePath(cwd, skillFilePath),
      absolutePath: path.resolve(skillFilePath),
      files: getFilePathsInSkillDirectory(cwd, skillFilePath),
      enabled: isSkillEnabled(skillFilePath),
    };
  } catch (error) {
    errors.push({
      fatal: false,
      message: `Failed to parse markdown skill file: ${error instanceof Error ? error.message : error}`,
    });
    return undefined;
  }
}

export async function loadMarkdownSkills(
  cwdOverride?: string,
): Promise<LoadSkillsResult> {
  const errors: LoadSkillsResult["errors"] = [];
  const diagnostics: SkillDiagnostic[] = [];
  const skills: Skill[] = [];
  const claimed = new Map<string, Skill>();
  const loadedFiles = new Set<string>();

  const cwd = cwdOverride ?? workspaceRoot();

  const offer = (skill: Skill) => {
    const winner = claimed.get(skillKey(skill.name));
    if (winner) {
      diagnostics.push({
        kind: "duplicate",
        name: skill.name,
        winnerPath: winner.path,
        loserPath: skill.path,
      });
      return false;
    }
    claimed.set(skillKey(skill.name), skill);
    skills.push(skill);
    return true;
  };

  try {
    for (const skillsDir of skillSearchDirs(cwd)) {
      for (const file of await getSkillFilesFromDir(skillsDir)) {
        // Two search paths pointing at one file (a link into a shared
        // checkout) is not a conflict: the skill is simply loaded once.
        if (loadedFiles.has(file.realPath)) continue;
        const skill = await readSkillFile(file.skillFilePath, cwd, errors);
        if (!skill) continue;
        loadedFiles.add(file.realPath);
        if (offer(skill) && file.outsideDir) {
          diagnostics.push({
            kind: "symlinkOutside",
            name: skill.name,
            path: skill.path,
            target: file.realSkillDir,
          });
        }
      }
    }
  } catch (err) {
    errors.push({
      fatal: false,
      message: `Error loading markdown skill files: ${err instanceof Error ? err.message : err}`,
    });
  }

  for (const skill of await loadPluginSkills()) {
    offer(skill);
  }

  return { skills, errors, diagnostics };
}

/**
 * Skills contributed by installed plugins. Read from the plugin cache rather
 * than the workspace so they are available in every project.
 */
async function loadPluginSkills(): Promise<Skill[]> {
  try {
    const cwd = process.cwd();
    // Imported lazily so tests that mock the TNT home for the markdown skills
    // scan do not pull in the plugin loader (and its logger) at module load.
    const { loadAllPlugins } = await import("core/plugins/loader.js");
    return loadAllPlugins().skills.map((skill) => ({
      name: skill.name,
      description: skill.description,
      group: skill.group,
      groupDescription: skill.groupDescription,
      path: getRelativePath(cwd, skill.path),
      absolutePath: path.resolve(skill.path),
      content: fs.readFileSync(skill.path, "utf-8"),
      files: [],
      enabled: isSkillEnabled(skill.path),
    }));
  } catch {
    // Plugin skills are best-effort: a missing or broken plugin cache must
    // not surface errors in the user's skill scan.
    return [];
  }
}

export function getSkillSlashCommandName(skill: Skill): string {
  // Normalize skill name to lowercase and sanitize for use as command name
  const base = skill.name.trim().toLowerCase();
  const safe = base
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+/, "")
    .replace(/-+$/, "");

  if (safe) {
    return `skill-${safe}`;
  }

  // Fallback to directory name if skill name is invalid
  const dirName = path
    .basename(path.dirname(skill.path))
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+/, "")
    .replace(/-+$/, "");

  const fallback = dirName || "skill";
  return `skill-${fallback}`;
}
