/**
 * Skill catalog rendering for the skills tool description.
 *
 * Listing every skill's full description in the tool definition costs
 * roughly 70 tokens per installed skill on every request, and that text
 * sits in the cached prompt prefix. With many skills installed (plugin
 * bundles especially) the list alone can run to several thousand tokens
 * before the user says anything.
 *
 * Above a small threshold the catalog therefore folds skills into groups:
 * the tool description carries one line per group (name, member count,
 * one-line summary, member names) and the model expands a group through
 * the same tool when a task looks relevant. The expansion comes back as a
 * tool result appended at the tail of the conversation, so the cached
 * prefix — tool definitions included — never changes mid-session.
 *
 * Below the threshold, or when grouping is switched off, the catalog is
 * the full name/description list exactly as before.
 */

export interface SkillCatalogEntry {
  name: string;
  description: string;
  /** Explicit group from frontmatter or the contributing plugin. */
  group?: string;
  /** One-line summary of the group, shown in the folded catalog. */
  groupDescription?: string;
}

export interface SkillGroup {
  name: string;
  description?: string;
  skills: SkillCatalogEntry[];
}

/**
 * Folding only pays off once the full list is long enough to matter, and
 * small installs keep the simpler one-step selection. Eight skills is
 * roughly 550 tokens of descriptions.
 */
export const SKILL_GROUP_THRESHOLD = 8;

export const SKILL_GROUPS_ENV = "TNT_SKILL_GROUPS";

/**
 * Grouping is on by default; TNT_SKILL_GROUPS=0 (or false/off/no) restores
 * the full-list catalog.
 */
export function skillGroupsEnabled(
  env: Record<string, string | undefined> = process.env,
): boolean {
  const raw = env[SKILL_GROUPS_ENV]?.trim().toLowerCase();
  return raw !== "0" && raw !== "false" && raw !== "off" && raw !== "no";
}

export function shouldGroupSkills(
  skills: SkillCatalogEntry[],
  enabled: boolean,
): boolean {
  return enabled && skills.length > SKILL_GROUP_THRESHOLD;
}

/**
 * Group skills deterministically: groups sorted by name, members sorted by
 * name, so the catalog text is byte-stable for a given skill set and the
 * cached prefix survives across sessions. Skills without a group land in
 * "general".
 */
export function groupSkills(skills: SkillCatalogEntry[]): SkillGroup[] {
  const byName = new Map<string, SkillGroup>();
  for (const skill of skills) {
    const name = skill.group?.trim() || "general";
    let group = byName.get(name);
    if (!group) {
      group = { name, skills: [] };
      byName.set(name, group);
    }
    if (!group.description && skill.groupDescription?.trim()) {
      group.description = skill.groupDescription.trim();
    }
    group.skills.push(skill);
  }
  const groups = [...byName.values()].sort((a, b) =>
    a.name.localeCompare(b.name),
  );
  for (const group of groups) {
    group.skills.sort((a, b) => a.name.localeCompare(b.name));
  }
  return groups;
}

function renderFullList(skills: SkillCatalogEntry[]): string {
  return skills
    .map(
      (skill) => `\nname: ${skill.name}\ndescription: ${skill.description}\n`,
    )
    .join("");
}

/**
 * The catalog text appended to the skills tool description. `expandHint`
 * tells the model how to expand a group with this surface's tool; it is
 * only included when the catalog is folded.
 */
export function renderSkillCatalog(
  skills: SkillCatalogEntry[],
  options: { grouped: boolean; expandHint: string },
): string {
  if (!options.grouped) {
    return renderFullList(skills);
  }
  const lines = groupSkills(skills).map((group) => {
    const summary = group.description ? ` — ${group.description}` : "";
    const members = group.skills.map((skill) => skill.name).join(", ");
    return `- group "${group.name}" (${group.skills.length} skills)${summary}. Members: ${members}`;
  });
  return `\nSkills are grouped to keep this catalog small. ${options.expandHint}\n${lines.join("\n")}\n`;
}

/**
 * Full name/description list for one group, returned as a tool result when
 * the model expands it. Returns undefined for an unknown group so callers
 * can error with the available group names.
 */
export function renderSkillGroupExpansion(
  skills: SkillCatalogEntry[],
  groupName: string,
): string | undefined {
  const group = groupSkills(skills).find((g) => g.name === groupName);
  if (!group) {
    return undefined;
  }
  return `Skills in group "${group.name}":${renderFullList(group.skills)}`;
}

export function skillGroupNames(skills: SkillCatalogEntry[]): string[] {
  return groupSkills(skills).map((group) => group.name);
}
