/**
 * The input a skill invocation turns into. Kept in one place so the slash
 * handler, the dispatcher's bare `/name` path and the skills panel all send the
 * model the same prompt.
 */
export function buildSkillInvocationInput(name: string): string {
  return `Load the skill using the **Skills** tool and then set the **skill_name** parameter to "${name}".`;
}
