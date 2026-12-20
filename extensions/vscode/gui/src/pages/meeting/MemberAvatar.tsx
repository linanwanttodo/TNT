import type { MeetingMember } from "core/meeting/types";

/** Avatar hues come from theme tokens so members keep distinct colours in
 * both light and dark editor themes without hard-coded hex values. */
const AVATAR_TOKENS = [
  "var(--tnt-mode-agent)",
  "var(--tnt-ctx-tools)",
  "var(--tnt-ctx-mcp)",
  "var(--tnt-ctx-conversation)",
  "var(--tnt-ctx-skills)",
  "var(--tnt-mode-ask)",
];

export function avatarToken(memberId: string): string {
  let hash = 0;
  for (const ch of memberId) hash = (hash * 31 + ch.codePointAt(0)!) >>> 0;
  return AVATAR_TOKENS[hash % AVATAR_TOKENS.length];
}

export function MemberAvatar({
  member,
  size = 28,
  onClick,
  title,
}: {
  member: Pick<MeetingMember, "id" | "name" | "status">;
  size?: number;
  onClick?: () => void;
  title?: string;
}) {
  const token = avatarToken(member.id);
  const style = {
    width: size,
    height: size,
    fontSize: Math.round(size * 0.45),
    color: token,
    borderColor: `color-mix(in srgb, ${token} 55%, transparent)`,
    background: `color-mix(in srgb, ${token} 18%, transparent)`,
  } as const;
  const content = (
    <>
      <span aria-hidden="true">{member.name.slice(0, 1).toUpperCase()}</span>
      <span
        className="meeting-avatar-dot"
        data-status={member.status}
        aria-hidden="true"
      />
    </>
  );
  if (onClick) {
    return (
      <button
        type="button"
        className="meeting-avatar"
        style={style}
        onClick={onClick}
        title={title}
        aria-label={title ?? member.name}
      >
        {content}
      </button>
    );
  }
  return (
    <span className="meeting-avatar" style={style} title={title}>
      {content}
    </span>
  );
}
