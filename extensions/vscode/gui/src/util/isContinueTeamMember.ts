/**
 * Utility to check if a user is a TNT team member
 */
export function isContinueTeamMember(email?: string): boolean {
  if (!email) return false;
  return email.includes("@tnt.dev");
}
