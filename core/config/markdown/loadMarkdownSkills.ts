import { ConfigValidationError, parseMarkdownRule } from "@tnt/config-yaml";
import z from "zod";
import { IDE, Skill } from "../..";
import { walkDir } from "../../indexing/walkDir";
import { localPathToUri } from "../../util/pathToUri";
import { getGlobalFolderWithName } from "../../util/paths";
import { findUriInDirs, joinPathsToUri } from "../../util/uri";
import { getPluginContributions } from "../../plugins/pluginContributions";
import { getAllDotTntDefinitionFiles } from "../loadLocalAssistants";

const skillFrontmatterSchema = z.object({
  name: z.string().min(1),
  description: z.string().min(1),
  group: z.string().min(1).optional(),
  groupDescription: z.string().min(1).optional(),
});

const SKILLS_DIR = "skills";

// What the settings page shows for one skill, plus where it lives so it can
// be opened in the editor.
export interface SkillView {
  name: string;
  description: string;
  path: string;
  files: string[];
  // Absolute uri of the SKILL.md, for opening the file
  uri: string;
  scope: "global" | "workspace";
}

export interface SkillsView {
  skills: SkillView[];
  errors: ConfigValidationError[];
}

/**
 * Get skills from .claude/skills directory
 */
async function getClaudeSkillsDir(ide: IDE) {
  const fullDirs = (await ide.getWorkspaceDirs()).map((dir) =>
    joinPathsToUri(dir, ".claude", SKILLS_DIR),
  );

  fullDirs.push(localPathToUri(getGlobalFolderWithName(SKILLS_DIR)));

  return (
    await Promise.all(
      fullDirs.map(async (dir) => {
        const exists = await ide.fileExists(dir);
        if (!exists) return [];
        const uris = await walkDir(dir, ide, {
          source: "get .claude skills files",
        });
        // filter markdown files only
        return uris.filter((uri) => uri.endsWith(".md"));
      }),
    )
  ).flat();
}

export async function loadMarkdownSkills(ide: IDE) {
  const errors: ConfigValidationError[] = [];
  const skills: Skill[] = [];

  try {
    const yamlAndMarkdownFileUris = [
      ...(
        await getAllDotTntDefinitionFiles(
          ide,
          {
            includeGlobal: true,
            includeWorkspace: true,
            fileExtType: "markdown",
          },
          SKILLS_DIR,
        )
      ).map((file) => file.path),
      ...(await getClaudeSkillsDir(ide)),
      ...(getPluginContributions()?.skills.map((skill) => skill.path) ?? []),
    ];
    const pluginSkillByPath = new Map(
      (getPluginContributions()?.skills ?? []).map((skill) => [
        skill.path,
        skill,
      ]),
    );

    const skillFiles = yamlAndMarkdownFileUris.filter((path) =>
      path.endsWith("SKILL.md"),
    );

    const workspaceDirs = await ide.getWorkspaceDirs();
    for (const fileUri of skillFiles) {
      try {
        const content = await ide.readFile(fileUri);
        const { frontmatter, markdown } = parseMarkdownRule(
          content,
        ) as unknown as { frontmatter: Skill; markdown: string };

        const validatedFrontmatter = skillFrontmatterSchema.parse(frontmatter);

        const filesInSkillsDirectory = (
          await walkDir(fileUri.substring(0, fileUri.lastIndexOf("/")), ide, {
            source: "get skill files",
          })
        )
          // do not include SKILL.md as it is already in content
          .filter((file) => !file.endsWith("SKILL.md"));

        const foundRelativeUri = findUriInDirs(fileUri, workspaceDirs);

        const pluginSkill = pluginSkillByPath.get(fileUri);
        skills.push({
          ...validatedFrontmatter,
          // Explicit frontmatter wins; otherwise the contributing plugin,
          // otherwise the install scope, so the folded catalog groups by
          // where skills came from.
          group:
            validatedFrontmatter.group ??
            pluginSkill?.group ??
            (foundRelativeUri.foundInDir ? "workspace" : "global"),
          groupDescription:
            validatedFrontmatter.groupDescription ??
            pluginSkill?.groupDescription ??
            (foundRelativeUri.foundInDir
              ? "Skills defined in this workspace"
              : "Skills installed for this machine"),
          content: markdown,
          path: foundRelativeUri.foundInDir
            ? foundRelativeUri.relativePathOrBasename
            : fileUri,
          files: filesInSkillsDirectory,
          uri: fileUri,
        });
      } catch (error) {
        errors.push({
          fatal: false,
          message: `Failed to parse markdown skill file: ${error instanceof Error ? error.message : error}`,
        });
      }
    }
  } catch (err) {
    errors.push({
      fatal: false,
      message: `Error loading markdown skill files: ${err instanceof Error ? err.message : err}`,
    });
  }

  return { skills, errors };
}

// Loads the skills for the settings page: what each one is, where its
// SKILL.md lives, and whether it came from the workspace or the global
// folder.
export async function listMarkdownSkills(ide: IDE): Promise<SkillsView> {
  const { skills, errors } = await loadMarkdownSkills(ide);
  const workspaceDirs = await ide.getWorkspaceDirs();

  const views: SkillView[] = skills.map((skill) => {
    const uri = skill.uri ?? skill.path;
    const found = findUriInDirs(uri, workspaceDirs);
    return {
      name: skill.name,
      description: skill.description,
      path: skill.path,
      files: skill.files,
      uri,
      scope: found.foundInDir ? "workspace" : "global",
    };
  });

  return { skills: views, errors };
}
