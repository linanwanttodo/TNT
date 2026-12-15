import { BaseSessionMetadata } from "core";
import { translate } from "../../i18n";

export const parseDate = (date: string): Date => {
  let dateObj = new Date(date);
  if (isNaN(dateObj.getTime())) {
    dateObj = new Date(parseInt(date));
  }
  return dateObj;
};

export interface SessionGroup {
  label: string;
  sessions: BaseSessionMetadata[];
}

export const groupSessionsByDate = (
  sessions: BaseSessionMetadata[],
): SessionGroup[] => {
  const lastWeek = new Date(Date.now() - 1000 * 60 * 60 * 24 * 7);

  const groups: SessionGroup[] = [];

  const recentSessions = sessions.filter(
    (session) => parseDate(session.dateCreated) > lastWeek,
  );
  const olderSessions = sessions.filter(
    (session) => parseDate(session.dateCreated) <= lastWeek,
  );

  if (recentSessions.length > 0)
    groups.push({
      label: translate("history.previous7Days"),
      sessions: recentSessions,
    });
  if (olderSessions.length > 0)
    groups.push({ label: translate("history.older"), sessions: olderSessions });

  return groups;
};
