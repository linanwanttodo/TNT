import {
  ArrowLeftIcon,
  PaperAirplaneIcon,
  StopIcon,
  ViewColumnsIcon,
  XMarkIcon,
} from "@heroicons/react/24/outline";
import type {
  MeetingHostState,
  MeetingMember,
  MeetingMemberSpec,
  MeetingMergePlanView,
  MeetingMessage,
} from "core/meeting/types";
import {
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { useNavigate } from "react-router-dom";
import { IdeMessengerContext } from "../../context/IdeMessenger";
import { useTranslation } from "../../i18n";
import { MemberAvatar } from "./MemberAvatar";
import { createIdeMeetingClient, type MeetingClient } from "./meetingClient";
import {
  applyMeetingEvent,
  formatTokens,
  insertMention,
  mentionCandidates,
} from "./meetingState";
import "./meeting.css";

/**
 * Meeting panel backed by the extension-host meeting service.
 *
 * The room, member sessions, worktrees and permission questions all live
 * in the host. This page sends intents (create / say / review / stop /
 * answer / merge) and renders the snapshot plus pushed events. When no
 * meeting is open it shows the creation form: topic, real members
 * (native roles and external kernels from the registry), round limit
 * and worktree isolation. Nothing here simulates a member.
 */

export interface MeetingPageProps {
  /** Host protocol client. Defaults to the IDE messenger transport. */
  client?: MeetingClient;
}

interface MemberDraft {
  kind: "native" | "acp";
  role: string;
  kernelId: string;
}

function renderBody(body: string, members: MeetingMember[]) {
  const names = members.map((m) => m.name);
  return body.split("\n").map((line, lineIdx) => {
    const marker = line.match(/^\s*(FINDING|DECISION|TODO):\s*(.*)$/i);
    const text = marker ? marker[2] : line;
    const parts = text.split(/(@[^\s@]+)/g).map((part, partIdx) =>
      part.startsWith("@") && names.includes(part.slice(1)) ? (
        <span key={partIdx} className="meeting-mention">
          {part}
        </span>
      ) : (
        part
      ),
    );
    return (
      <div key={lineIdx}>
        {marker && (
          <span className="meeting-board-marker">
            {marker[1].toUpperCase()}{" "}
          </span>
        )}
        {parts}
      </div>
    );
  });
}

export default function MeetingPage(props: MeetingPageProps) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const ideMessenger = useContext(IdeMessengerContext);
  const client = useMemo(
    () => props.client ?? createIdeMeetingClient(ideMessenger),
    [props.client, ideMessenger],
  );

  const [state, setState] = useState<MeetingHostState | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [boardOpen, setBoardOpen] = useState(
    () => typeof window === "undefined" || window.innerWidth > 760,
  );
  const [drawerMemberId, setDrawerMemberId] = useState<string | null>(null);
  const [processLog, setProcessLog] = useState<string | null>(null);
  const [draft, setDraft] = useState("");
  const [mentionIndex, setMentionIndex] = useState(0);
  const [mergePlan, setMergePlan] = useState<MeetingMergePlanView | null>(null);
  const [mergeNote, setMergeNote] = useState<string | null>(null);
  const inputRef = useRef<HTMLTextAreaElement | null>(null);
  const messagesRef = useRef<HTMLDivElement | null>(null);

  // Creation form drafts.
  const [topic, setTopic] = useState("");
  const [memberDrafts, setMemberDrafts] = useState<MemberDraft[]>([
    { kind: "native", role: "architect", kernelId: "" },
    { kind: "native", role: "reviewer", kernelId: "" },
  ]);
  const [maxRounds, setMaxRounds] = useState(6);
  const [isolate, setIsolate] = useState(true);
  const [creating, setCreating] = useState(false);

  // Events can arrive before the state that contains their snapshot
  // (a round starts inside create, before its response lands). Buffer
  // and replay them instead of dropping reports on the floor.
  const bufferedEventsRef = useRef<import("core/meeting/types").MeetingEvent[]>(
    [],
  );
  const foldBuffered = useCallback(
    (next: MeetingHostState): MeetingHostState => {
      if (!next.snapshot || bufferedEventsRef.current.length === 0) {
        return next;
      }
      let snapshot = next.snapshot;
      let pendingPermissions = next.pendingPermissions;
      for (const event of bufferedEventsRef.current) {
        snapshot = applyMeetingEvent(snapshot, event);
        if (event.type === "permission") {
          pendingPermissions = [
            ...pendingPermissions.filter((r) => r.id !== event.request.id),
            event.request,
          ];
        } else if (event.type === "permissionResolved") {
          pendingPermissions = pendingPermissions.filter(
            (r) => r.id !== event.requestId,
          );
        }
      }
      bufferedEventsRef.current = [];
      return { ...next, snapshot, pendingPermissions };
    },
    [],
  );

  const act = useCallback(
    async (run: () => Promise<MeetingHostState>) => {
      try {
        setError(null);
        const next = foldBuffered(await run());
        setState((prev) => {
          // Events pushed while the request was in flight are newer than
          // the snapshot in the response; never roll back to it.
          if (
            prev?.snapshot &&
            next.snapshot &&
            prev.snapshot.topic === next.snapshot.topic &&
            prev.snapshot.messages.length > next.snapshot.messages.length
          ) {
            const pendingIds = new Set(
              next.pendingPermissions.map((r) => r.id),
            );
            return {
              ...next,
              snapshot: prev.snapshot,
              pendingPermissions: [
                ...next.pendingPermissions,
                ...prev.pendingPermissions.filter((r) => !pendingIds.has(r.id)),
              ],
            };
          }
          return next;
        });
      } catch (caught) {
        setError(caught instanceof Error ? caught.message : String(caught));
      }
    },
    [foldBuffered],
  );

  useEffect(() => {
    let cancelled = false;
    client
      .getState()
      .then((initial) => {
        if (!cancelled) setState(foldBuffered(initial));
      })
      .catch((caught) => {
        if (!cancelled) {
          setError(caught instanceof Error ? caught.message : String(caught));
        }
      });
    const unsubscribe = client.onEvent((event) => {
      setState((prev) => {
        if (!prev?.snapshot) {
          bufferedEventsRef.current.push(event);
          return prev;
        }
        const snapshot = applyMeetingEvent(prev.snapshot, event);
        let pendingPermissions = prev.pendingPermissions;
        if (event.type === "permission") {
          pendingPermissions = [
            ...pendingPermissions.filter((r) => r.id !== event.request.id),
            event.request,
          ];
        } else if (event.type === "permissionResolved") {
          pendingPermissions = pendingPermissions.filter(
            (r) => r.id !== event.requestId,
          );
        }
        return { ...prev, snapshot, pendingPermissions };
      });
    });
    return () => {
      cancelled = true;
      unsubscribe();
    };
  }, [client, foldBuffered]);

  const snapshot = state?.snapshot ?? null;

  // Replay any events that were buffered while no snapshot was mounted.
  useEffect(() => {
    if (snapshot && bufferedEventsRef.current.length > 0) {
      setState((prev) => (prev ? foldBuffered(prev) : prev));
    }
  }, [snapshot, foldBuffered]);
  useEffect(() => {
    const el = messagesRef.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, [snapshot?.messages.length, snapshot?.phase]);

  useEffect(() => {
    if (!drawerMemberId) {
      setProcessLog(null);
      return;
    }
    let cancelled = false;
    client
      .processLog(drawerMemberId)
      .then((log) => {
        if (!cancelled) setProcessLog(log);
      })
      .catch(() => {
        if (!cancelled) setProcessLog(null);
      });
    return () => {
      cancelled = true;
    };
  }, [client, drawerMemberId, snapshot?.messages.length]);

  const create = async () => {
    const members: MeetingMemberSpec[] = memberDrafts.map((draft) =>
      draft.kind === "acp"
        ? { kind: "acp", role: "external", kernelId: draft.kernelId }
        : { kind: "native", role: draft.role.trim() || "member" },
    );
    setCreating(true);
    try {
      await act(() =>
        client.create({ topic: topic.trim(), members, maxRounds, isolate }),
      );
    } finally {
      setCreating(false);
    }
  };

  if (!state) {
    return (
      <div className="meeting-page" data-testid="meeting-page">
        <div className="meeting-loading">{error ?? t("meeting.loading")}</div>
      </div>
    );
  }

  if (!snapshot) {
    const kernels = state.kernels;
    return (
      <div className="meeting-page" data-testid="meeting-page">
        <header className="meeting-header">
          <button
            type="button"
            className="meeting-icon-btn"
            title={t("meeting.back")}
            aria-label={t("meeting.back")}
            onClick={() => navigate("/")}
          >
            <ArrowLeftIcon className="h-4 w-4" />
          </button>
          <div className="meeting-header-main">
            <div className="meeting-title">{t("meeting.createTitle")}</div>
          </div>
        </header>
        <div className="meeting-create">
          {error && <div className="meeting-error">{error}</div>}
          {state.kernelErrors.map((kernelError) => (
            <div key={kernelError} className="meeting-error">
              {kernelError}
            </div>
          ))}
          <label className="meeting-field">
            <span>{t("meeting.topicLabel")}</span>
            <textarea
              className="meeting-input"
              rows={3}
              value={topic}
              placeholder={t("meeting.topicPlaceholder")}
              onChange={(event) => setTopic(event.target.value)}
            />
          </label>
          <div className="meeting-field">
            <span>{t("meeting.membersLabel")}</span>
            {memberDrafts.map((draft, index) => (
              <div key={index} className="meeting-member-draft">
                <select
                  aria-label={t("meeting.membersLabel")}
                  value={draft.kind}
                  onChange={(event) => {
                    const kind = event.target.value as MemberDraft["kind"];
                    setMemberDrafts((drafts) =>
                      drafts.map((d, i) =>
                        i === index
                          ? {
                              ...d,
                              kind,
                              kernelId:
                                kind === "acp"
                                  ? d.kernelId || kernels[0]?.id || ""
                                  : d.kernelId,
                            }
                          : d,
                      ),
                    );
                  }}
                >
                  <option value="native">{t("meeting.nativeMember")}</option>
                  <option value="acp" disabled={kernels.length === 0}>
                    {t("meeting.externalMember")}
                  </option>
                </select>
                {draft.kind === "native" ? (
                  <input
                    className="meeting-input"
                    value={draft.role}
                    placeholder={t("meeting.rolePlaceholder")}
                    onChange={(event) =>
                      setMemberDrafts((drafts) =>
                        drafts.map((d, i) =>
                          i === index ? { ...d, role: event.target.value } : d,
                        ),
                      )
                    }
                  />
                ) : (
                  <select
                    aria-label={t("meeting.externalMember")}
                    value={draft.kernelId}
                    onChange={(event) =>
                      setMemberDrafts((drafts) =>
                        drafts.map((d, i) =>
                          i === index
                            ? { ...d, kernelId: event.target.value }
                            : d,
                        ),
                      )
                    }
                  >
                    {kernels.map((kernel) => (
                      <option key={kernel.id} value={kernel.id}>
                        {kernel.name}
                        {kernel.installed
                          ? ""
                          : ` (${t("meeting.kernelMissing")})`}
                      </option>
                    ))}
                  </select>
                )}
                <button
                  type="button"
                  className="meeting-btn"
                  disabled={memberDrafts.length <= 1}
                  onClick={() =>
                    setMemberDrafts((drafts) =>
                      drafts.filter((_, i) => i !== index),
                    )
                  }
                >
                  {t("meeting.removeMember")}
                </button>
              </div>
            ))}
            {kernels.length === 0 && (
              <p className="meeting-note">{t("meeting.noKernels")}</p>
            )}
            <button
              type="button"
              className="meeting-btn"
              disabled={memberDrafts.length >= 8}
              onClick={() =>
                setMemberDrafts((drafts) => [
                  ...drafts,
                  { kind: "native", role: "", kernelId: "" },
                ])
              }
            >
              {t("meeting.addMember")}
            </button>
          </div>
          <div className="meeting-create-row">
            <label className="meeting-field-inline">
              <span>{t("meeting.maxRounds")}</span>
              <input
                type="number"
                min={1}
                max={20}
                value={maxRounds}
                onChange={(event) =>
                  setMaxRounds(
                    Math.min(20, Math.max(1, Number(event.target.value) || 1)),
                  )
                }
              />
            </label>
            <label className="meeting-field-inline">
              <input
                type="checkbox"
                checked={isolate}
                onChange={(event) => setIsolate(event.target.checked)}
              />
              <span>{t("meeting.isolate")}</span>
            </label>
          </div>
          <button
            type="button"
            className="meeting-btn meeting-btn-primary"
            disabled={creating || !topic.trim()}
            onClick={() => void create()}
          >
            {t("meeting.create")}
          </button>
        </div>
      </div>
    );
  }

  const { members, messages, board, budget, phase, round } = snapshot;
  const working = members.filter((m) => m.status === "working");
  const finished = phase === "stopped" || phase === "done";
  const drawerMember = members.find((m) => m.id === drawerMemberId);
  const budgetCap = [
    budget.maxTokens !== undefined
      ? `${formatTokens(budget.maxTokens)} tokens`
      : null,
    budget.maxUsd !== undefined ? `$${budget.maxUsd}` : null,
  ]
    .filter(Boolean)
    .join(" · ");

  const caret = inputRef.current?.selectionStart ?? draft.length;
  const candidates = mentionCandidates(draft.slice(0, caret), members);

  const pickMention = (member: MeetingMember) => {
    const at = inputRef.current?.selectionStart ?? draft.length;
    const next = insertMention(draft, at, member.name);
    setDraft(next.text);
    setMentionIndex(0);
    requestAnimationFrame(() => {
      inputRef.current?.focus();
      inputRef.current?.setSelectionRange(next.caret, next.caret);
    });
  };

  const send = () => {
    const text = draft.trim();
    if (!text || finished) return;
    setDraft("");
    void act(() => client.say(text));
  };

  const authorOf = (message: MeetingMessage) =>
    members.find((m) => m.id === message.authorId);

  const showMergePlan = async (memberId: string) => {
    try {
      setError(null);
      setMergeNote(null);
      setMergePlan(await client.mergePlan(memberId));
    } catch (caught) {
      setError(caught instanceof Error ? caught.message : String(caught));
    }
  };

  const confirmMerge = async () => {
    if (!mergePlan) return;
    try {
      setError(null);
      await client.mergeApply(mergePlan.memberId, true);
      setMergeNote(t("meeting.mergeDone"));
      setMergePlan(null);
      setState(await client.getState());
    } catch (caught) {
      setError(caught instanceof Error ? caught.message : String(caught));
    }
  };

  return (
    <div className="meeting-page" data-testid="meeting-page">
      <header className="meeting-header">
        <button
          type="button"
          className="meeting-icon-btn"
          title={t("meeting.back")}
          aria-label={t("meeting.back")}
          onClick={() => navigate("/")}
        >
          <ArrowLeftIcon className="h-4 w-4" />
        </button>
        <div className="meeting-header-main">
          <div className="meeting-title" title={snapshot.topic}>
            {t("meeting.title")} · {snapshot.topic}
          </div>
          <div className="meeting-meta">
            <span className="meeting-chip">{t(`meeting.phase.${phase}`)}</span>
            <span>{t("meeting.round", { round, max: budget.maxRounds })}</span>
            <span>
              {t("meeting.budget", {
                tokens: formatTokens(budget.spentTokens),
                usd: budget.spentUsd.toFixed(3),
              })}
              {budgetCap && ` (${t("meeting.budgetCap", { cap: budgetCap })})`}
            </span>
          </div>
        </div>
        <button
          type="button"
          className="meeting-btn"
          disabled={finished || working.length > 0}
          onClick={() => void act(() => client.review())}
        >
          {t("meeting.review")}
        </button>
        <button
          type="button"
          className="meeting-btn"
          disabled={finished || working.length > 0}
          onClick={() => void act(() => client.summarize())}
        >
          {t("meeting.summarize")}
        </button>
        {finished ? (
          <button
            type="button"
            className="meeting-btn"
            onClick={() =>
              setState((prev) =>
                prev
                  ? { ...prev, snapshot: null, pendingPermissions: [] }
                  : prev,
              )
            }
          >
            {t("meeting.restart")}
          </button>
        ) : (
          <button
            type="button"
            className="meeting-btn meeting-btn-danger"
            onClick={() => void act(() => client.stop())}
          >
            <StopIcon className="h-3.5 w-3.5" />
            {t("meeting.stopAll")}
          </button>
        )}
        <button
          type="button"
          className="meeting-icon-btn"
          title={t("meeting.board")}
          aria-label={t("meeting.board")}
          aria-pressed={boardOpen}
          onClick={() => setBoardOpen((open) => !open)}
        >
          <ViewColumnsIcon className="h-4 w-4" />
        </button>
      </header>

      {error && <div className="meeting-error">{error}</div>}
      {state.isolationNote && (
        <div className="meeting-note-bar">{state.isolationNote}</div>
      )}
      {mergeNote && <div className="meeting-note-bar">{mergeNote}</div>}

      {state.pendingPermissions.map((request) => {
        const member = members.find((m) => m.id === request.memberId);
        return (
          <div
            key={request.id}
            className="meeting-permission"
            role="alertdialog"
          >
            <div className="meeting-permission-title">
              {t("meeting.permissionTitle")}
              {member ? ` · ${member.name}` : ""}
            </div>
            <div>{request.title}</div>
            {request.detail && (
              <div className="meeting-member-role">{request.detail}</div>
            )}
            <div className="meeting-permission-actions">
              {request.options.map((option) => (
                <button
                  key={option.id}
                  type="button"
                  className="meeting-btn"
                  onClick={() =>
                    void act(() =>
                      client.answerPermission(request.id, option.id),
                    )
                  }
                >
                  {option.label}
                </button>
              ))}
              <button
                type="button"
                className="meeting-btn meeting-btn-danger"
                onClick={() =>
                  void act(() => client.answerPermission(request.id, null))
                }
              >
                {t("meeting.cancel")}
              </button>
            </div>
          </div>
        );
      })}

      {mergePlan && (
        <div className="meeting-permission" role="dialog">
          <div className="meeting-permission-title">
            {t("meeting.mergePlanTitle")} · {mergePlan.branch}
          </div>
          {mergePlan.empty ? (
            <div>{t("meeting.mergeEmpty")}</div>
          ) : (
            <>
              <div>{mergePlan.changedFiles.join(", ")}</div>
              {mergePlan.diffStat && (
                <pre className="meeting-process">{mergePlan.diffStat}</pre>
              )}
              {mergePlan.conflicts.length > 0 && (
                <div className="meeting-error">
                  {t("meeting.mergeConflicts", {
                    files: mergePlan.conflicts.join(", "),
                  })}
                </div>
              )}
            </>
          )}
          <div className="meeting-permission-actions">
            <button
              type="button"
              className="meeting-btn meeting-btn-primary"
              disabled={mergePlan.empty || mergePlan.conflicts.length > 0}
              onClick={() => void confirmMerge()}
            >
              {t("meeting.mergeConfirm")}
            </button>
            <button
              type="button"
              className="meeting-btn"
              onClick={() => setMergePlan(null)}
            >
              {t("meeting.cancel")}
            </button>
          </div>
        </div>
      )}

      <div className="meeting-body">
        <div className="meeting-main">
          <div className="meeting-members">
            {members.map((member) => (
              <span key={member.id} className="meeting-member-chip">
                <MemberAvatar
                  member={member}
                  size={22}
                  title={t("meeting.viewProcess", { name: member.name })}
                  onClick={() => setDrawerMemberId(member.id)}
                />
                <button
                  type="button"
                  className="meeting-member-name-btn"
                  onClick={() => setDrawerMemberId(member.id)}
                >
                  {member.name}{" "}
                  <span className="meeting-member-role">
                    {member.kind === "acp" ? member.kernelName : member.role} ·{" "}
                    {t(`meeting.status.${member.status}`)}
                    {member.branch ? ` · ${member.branch}` : ""}
                  </span>
                </button>
                {member.status === "working" && (
                  <button
                    type="button"
                    className="meeting-member-stop"
                    title={t("meeting.stopMember", { name: member.name })}
                    aria-label={t("meeting.stopMember", { name: member.name })}
                    onClick={() => void act(() => client.stop(member.id))}
                  >
                    <StopIcon className="h-3.5 w-3.5" />
                  </button>
                )}
                {member.branch && member.status !== "working" && (
                  <button
                    type="button"
                    className="meeting-btn"
                    onClick={() => void showMergePlan(member.id)}
                  >
                    {t("meeting.merge")}
                  </button>
                )}
              </span>
            ))}
          </div>

          <div className="meeting-messages" ref={messagesRef}>
            {messages.map((message) => {
              if (message.authorId === "system") {
                return (
                  <div key={message.id} className="meeting-msg-system">
                    {message.body}
                  </div>
                );
              }
              const author = authorOf(message);
              const isHost = message.authorId === "host";
              return (
                <div
                  key={message.id}
                  className={
                    isHost ? "meeting-msg meeting-msg-host" : "meeting-msg"
                  }
                >
                  {author ? (
                    <MemberAvatar
                      member={author}
                      title={t("meeting.viewProcess", { name: author.name })}
                      onClick={() => setDrawerMemberId(author.id)}
                    />
                  ) : (
                    <span
                      className="meeting-avatar meeting-avatar-host"
                      aria-hidden="true"
                    >
                      {t("meeting.host").slice(0, 1)}
                    </span>
                  )}
                  <div className="meeting-bubble">
                    <div className="meeting-msg-meta">
                      <span className="meeting-msg-name">
                        {isHost ? t("meeting.host") : author?.name}
                      </span>
                      <span className="meeting-msg-sub">
                        {author
                          ? `${author.kind === "acp" ? author.kernelName : author.role} · `
                          : ""}
                        {t("meeting.round", {
                          round: message.round,
                          max: budget.maxRounds,
                        })}{" "}
                        · {t(`meeting.phase.${message.phase}`)} ·{" "}
                        {new Date(message.ts).toLocaleTimeString([], {
                          hour: "2-digit",
                          minute: "2-digit",
                        })}
                      </span>
                    </div>
                    <div className="meeting-msg-body">
                      {renderBody(message.body, members)}
                    </div>
                  </div>
                </div>
              );
            })}
            {working.length > 0 && (
              <div className="meeting-typing">
                {working.map((member) => (
                  <MemberAvatar key={member.id} member={member} size={20} />
                ))}
                <span>
                  {t("meeting.working", {
                    names: working.map((m) => m.name).join("、"),
                  })}
                </span>
              </div>
            )}
          </div>

          <div className="meeting-composer">
            {candidates && candidates.length > 0 && (
              <div className="meeting-mention-popover" role="listbox">
                {candidates.map((member, idx) => (
                  <button
                    key={member.id}
                    type="button"
                    role="option"
                    aria-selected={idx === mentionIndex}
                    data-active={idx === mentionIndex}
                    className="meeting-mention-item"
                    onMouseDown={(event) => {
                      event.preventDefault();
                      pickMention(member);
                    }}
                  >
                    <MemberAvatar member={member} size={20} />
                    <span>{member.name}</span>
                    <span className="meeting-member-role">
                      {member.kind === "acp" ? member.kernelName : member.role}
                    </span>
                  </button>
                ))}
              </div>
            )}
            <div className="meeting-composer-row">
              <textarea
                ref={inputRef}
                className="meeting-input"
                rows={2}
                value={draft}
                disabled={finished}
                placeholder={t("meeting.inputPlaceholder")}
                aria-label={t("meeting.inputPlaceholder")}
                onChange={(event) => {
                  setDraft(event.target.value);
                  setMentionIndex(0);
                }}
                onKeyDown={(event) => {
                  if (candidates && candidates.length > 0) {
                    if (event.key === "ArrowDown") {
                      event.preventDefault();
                      setMentionIndex((idx) => (idx + 1) % candidates.length);
                      return;
                    }
                    if (event.key === "ArrowUp") {
                      event.preventDefault();
                      setMentionIndex(
                        (idx) =>
                          (idx - 1 + candidates.length) % candidates.length,
                      );
                      return;
                    }
                    if (event.key === "Enter" || event.key === "Tab") {
                      event.preventDefault();
                      pickMention(
                        candidates[
                          Math.min(mentionIndex, candidates.length - 1)
                        ],
                      );
                      return;
                    }
                  }
                  if (event.key === "Enter" && !event.shiftKey) {
                    event.preventDefault();
                    send();
                  }
                }}
              />
              <button
                type="button"
                className="meeting-btn meeting-btn-primary"
                disabled={finished || !draft.trim()}
                onClick={send}
              >
                <PaperAirplaneIcon className="h-3.5 w-3.5" />
                {t("meeting.send")}
              </button>
            </div>
            <div className="meeting-composer-hint">
              {t("meeting.inputHint")}
            </div>
          </div>
        </div>

        {boardOpen && (
          <aside className="meeting-board" aria-label={t("meeting.board")}>
            <h3>{t("meeting.goal")}</h3>
            <div className="meeting-board-goal">{board.goal}</div>
            {(
              [
                ["meeting.findings", board.findings],
                ["meeting.decisions", board.decisions],
                ["meeting.todos", board.todos],
              ] as const
            ).map(([labelKey, items]) => (
              <div key={labelKey}>
                <h3>{t(labelKey)}</h3>
                {items.length ? (
                  <ul>
                    {items.map((item) => (
                      <li key={item}>{item}</li>
                    ))}
                  </ul>
                ) : (
                  <div className="meeting-board-empty">
                    {t("meeting.boardEmpty")}
                  </div>
                )}
              </div>
            ))}
          </aside>
        )}
      </div>

      {drawerMember && (
        <div
          className="meeting-drawer"
          role="dialog"
          aria-label={t("meeting.processTitle")}
        >
          <div className="meeting-drawer-header">
            <MemberAvatar member={drawerMember} size={32} />
            <div className="meeting-drawer-title">
              <div className="meeting-msg-name">
                {drawerMember.name}{" "}
                <span className="meeting-member-role">
                  {drawerMember.kind === "acp"
                    ? drawerMember.kernelName
                    : drawerMember.role}{" "}
                  · {t(`meeting.status.${drawerMember.status}`)}
                </span>
              </div>
              <div className="meeting-msg-sub">
                {t("meeting.roundsSpoken", {
                  count: drawerMember.roundsSpoken,
                })}
                {drawerMember.sessionId &&
                  ` · ${t("meeting.session")}: ${drawerMember.sessionId}`}
                {drawerMember.worktreePath && ` · ${drawerMember.worktreePath}`}
              </div>
              {drawerMember.failure && (
                <div className="meeting-error">
                  {t("meeting.failed", { detail: drawerMember.failure })}
                </div>
              )}
            </div>
            {drawerMember.status === "working" && (
              <button
                type="button"
                className="meeting-btn meeting-btn-danger"
                onClick={() => void act(() => client.stop(drawerMember.id))}
              >
                {t("meeting.stopMember", { name: drawerMember.name })}
              </button>
            )}
            <button
              type="button"
              className="meeting-icon-btn"
              aria-label={t("context.close")}
              onClick={() => setDrawerMemberId(null)}
            >
              <XMarkIcon className="h-4 w-4" />
            </button>
          </div>
          <div className="meeting-drawer-body">
            <p className="meeting-drawer-note">{t("meeting.processNote")}</p>
            {processLog ? (
              <pre className="meeting-process">{processLog}</pre>
            ) : (
              <p className="meeting-drawer-note">{t("meeting.processEmpty")}</p>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
