import type { Skill, SkillDiagnostic } from "core/utils/loadMarkdownSkills.js";

export interface SkillRow {
  name: string;
  description: string;
  /** Scope or contributing plugin, e.g. workspace, global or a plugin id. */
  group: string;
  path: string;
  enabled: boolean;
  explicitOnly: boolean;
  absolutePath?: string;
}

export interface SkillsBrowserSnapshot {
  skills: Skill[];
  diagnostics: SkillDiagnostic[];
}

export function toSkillRows(skills: Skill[]): SkillRow[] {
  return skills
    .map((skill) => ({
      name: skill.name,
      description: skill.description,
      group: skill.group ?? "workspace",
      path: skill.path,
      enabled: skill.enabled !== false,
      explicitOnly: skill.disableModelInvocation === true,
      absolutePath: skill.absolutePath,
    }))
    .sort((a, b) => a.name.localeCompare(b.name));
}

export function filterSkillRows(
  rows: readonly SkillRow[],
  query: string,
): SkillRow[] {
  const needle = query.trim().toLowerCase();
  if (needle === "") return [...rows];
  return rows.filter(
    (row) =>
      row.name.toLowerCase().includes(needle) ||
      row.description.toLowerCase().includes(needle) ||
      row.group.toLowerCase().includes(needle) ||
      row.path.toLowerCase().includes(needle),
  );
}
