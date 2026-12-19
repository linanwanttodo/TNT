import {
  ArrowLeftIcon,
  PaperAirplaneIcon,
  StopIcon,
  ViewColumnsIcon,
  XMarkIcon,
} from "@heroicons/react/24/outline";
import { MeetingRoom } from "core/meeting/room";
import type {
  MeetingMember,
  MeetingMessage,
  MeetingSnapshot,
  MemberRunner,
} from "core/meeting/types";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useNavigate } from "react-router-dom";
import { useTranslation } from "../../i18n";
import { MemberAvatar } from "./MemberAvatar";
import {
  applyMeetingEvent,
  formatTokens,
  insertMention,
  mentionCandidates,
} from "./meetingState";
import {
  createMockMemberRunner,
  MOCK_MEETING_MEMBERS,
  MOCK_MEETING_TOPIC,
  type MockMemberSpec,
} from "./mockRunner";
import "./meeting.css";

export interface MeetingPageProps {
  /** Host member execution. Defaults to the labelled mock runner until the
   * host protocol for real member sessions lands. */
  runner?: MemberRunner;
  topic?: string;
  members?: MockMemberSpec[];
  maxRounds?: number;
  maxUsd?: number;
  maxTokens?: number;
  autoStart?: boolean;
  /** Show the mock badge. Defaults to true when the mock runner is used. */
  mock?: boolean;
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
  const isMock = props.mock ?? !props.runner;

  const createRoom = useCallback(
    () =>
      new MeetingRoom({
        topic: props.topic ?? MOCK_MEETING_TOPIC,
        members: props.members ?? MOCK_MEETING_MEMBERS,
        runner: props.runner ?? createMockMemberRunner(),
        maxRounds: props.maxRounds ?? 6,
        maxUsd: props.maxUsd ?? 1,
        maxTokens: props.maxTokens,
      }),
    // The room is created once per meeting; prop identity changes from a
    // parent re-render must not reset a running meeting.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [],
  );

  const roomRef = useRef<MeetingRoom | null>(null);
  if (!roomRef.current) roomRef.current = createRoom();
  const startedRef = useRef(false);
  const [snapshot, setSnapshot] = useState<MeetingSnapshot>(() =>
    roomRef.current!.snapshot(),
  );
  const [started, setStarted] = useState(false);
  // Narrow webviews get the board as an overlay, so start it closed there.
  const [boardOpen, setBoardOpen] = useState(
    () => typeof window === "undefined" || window.innerWidth > 760,
  );
  const [drawerMemberId, setDrawerMemberId] = useState<string | null>(null);
  const [draft, setDraft] = useState("");
  const [mentionIndex, setMentionIndex] = useState(0);
  const inputRef = useRef<HTMLTextAreaElement | null>(null);
  const messagesRef = useRef<HTMLDivElement | null>(null);

  const unsubscribeRef = useRef<(() => void) | null>(null);
  const subscribe = useCallback((room: MeetingRoom) => {
    unsubscribeRef.current?.();
    setSnapshot(room.snapshot());
    const unsubscribe = room.on((event) =>
      setSnapshot((prev) => applyMeetingEvent(prev, event)),
    );
    unsubscribeRef.current = unsubscribe;
    return unsubscribe;
  }, []);

  const run = useCallback((promise: Promise<void>) => {
    // Member failures surface as system messages from the room itself;
    // only host-level rejections (e.g. saying something after stop) land
    // here and need no extra UI.
    void promise.catch(() => undefined);
  }, []);

  useEffect(() => {
    const room = roomRef.current!;
    const unsubscribe = subscribe(room);
    if ((props.autoStart ?? true) && !startedRef.current) {
      startedRef.current = true;
      setStarted(true);
      run(room.start());
    }
    return unsubscribe;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    const el = messagesRef.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, [snapshot.messages.length, snapshot.phase]);

  const restart = useCallback(() => {
    const room = createRoom();
    roomRef.current = room;
    startedRef.current = true;
    setStarted(true);
    setDrawerMemberId(null);
    subscribe(room);
    run(room.start());
  }, [createRoom, run, subscribe]);

  const { members, messages, board, budget, phase, round } = snapshot;
  const working = members.filter((m) => m.status === "working");
  const finished = phase === "stopped" || phase === "done";
  const drawerMember = members.find((m) => m.id === drawerMemberId);
  const processLog = drawerMember
    ? roomRef.current?.processLogOf(drawerMember.id)
    : undefined;

  const caret = inputRef.current?.selectionStart ?? draft.length;
  const candidates = useMemo(
    () => mentionCandidates(draft.slice(0, caret), members),
    // caret is read from the DOM node; draft changes drive recomputation.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [draft, members],
  );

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
    if (!started) {
      startedRef.current = true;
      setStarted(true);
    }
    run(roomRef.current!.hostSay(text));
  };

  const authorOf = (message: MeetingMessage) =>
    members.find((m) => m.id === message.authorId);

  const budgetCap = [
    budget.maxTokens !== undefined
      ? `${formatTokens(budget.maxTokens)} tokens`
      : null,
    budget.maxUsd !== undefined ? `$${budget.maxUsd}` : null,
  ]
    .filter(Boolean)
    .join(" · ");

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
            <span>
              {t("meeting.round", { round, max: budget.maxRounds })}
            </span>
            <span>
              {t("meeting.budget", {
                tokens: formatTokens(budget.spentTokens),
                usd: budget.spentUsd.toFixed(3),
              })}
              {budgetCap &&
                ` (${t("meeting.budgetCap", { cap: budgetCap })})`}
            </span>
            {isMock && (
              <span
                className="meeting-chip meeting-chip-mock"
                title={t("meeting.mockNote")}
              >
                {t("meeting.mockBadge")}
              </span>
            )}
          </div>
        </div>
        <button
          type="button"
          className="meeting-btn"
          disabled={!started || finished || working.length > 0}
          onClick={() => run(roomRef.current!.review())}
        >
          {t("meeting.review")}
        </button>
        <button
          type="button"
          className="meeting-btn"
          disabled={!started || finished || working.length > 0}
          onClick={() => run(roomRef.current!.summarize())}
        >
          {t("meeting.summarize")}
        </button>
        {finished ? (
          <button type="button" className="meeting-btn" onClick={restart}>
            {t("meeting.restart")}
          </button>
        ) : (
          <button
            type="button"
            className="meeting-btn meeting-btn-danger"
            disabled={!started}
            onClick={() => roomRef.current!.stop()}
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
                  style={{
                    border: 0,
                    background: "transparent",
                    color: "inherit",
                    font: "inherit",
                    padding: 0,
                    cursor: "pointer",
                  }}
                  onClick={() => setDrawerMemberId(member.id)}
                >
                  {member.name}{" "}
                  <span className="meeting-member-role">
                    {member.role} · {t(`meeting.status.${member.status}`)}
                  </span>
                </button>
                {member.status === "working" && (
                  <button
                    type="button"
                    className="meeting-member-stop"
                    title={t("meeting.stopMember", { name: member.name })}
                    aria-label={t("meeting.stopMember", {
                      name: member.name,
                    })}
                    onClick={() => roomRef.current!.stopMember(member.id)}
                  >
                    <StopIcon className="h-3.5 w-3.5" />
                  </button>
                )}
              </span>
            ))}
          </div>

          <div className="meeting-messages" ref={messagesRef}>
            {!started && (
              <button
                type="button"
                className="meeting-btn meeting-btn-primary"
                style={{ alignSelf: "center" }}
                onClick={() => {
                  startedRef.current = true;
                  setStarted(true);
                  run(roomRef.current!.start());
                }}
              >
                {t("meeting.start")}
              </button>
            )}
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
                  className={`meeting-msg${isHost ? " meeting-msg-host" : ""}`}
                >
                  {author ? (
                    <MemberAvatar
                      member={author}
                      title={t("meeting.viewProcess", {
                        name: author.name,
                      })}
                      onClick={() => setDrawerMemberId(author.id)}
                    />
                  ) : (
                    <span
                      className="meeting-avatar"
                      style={{
                        width: 28,
                        height: 28,
                        fontSize: 13,
                        color: "var(--tnt-accent)",
                        borderColor:
                          "color-mix(in srgb, var(--tnt-accent) 55%, transparent)",
                        background:
                          "color-mix(in srgb, var(--tnt-accent) 18%, transparent)",
                      }}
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
                        {author ? `${author.role} · ` : ""}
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
                    <span className="meeting-member-role">{member.role}</span>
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
                      setMentionIndex(
                        (idx) => (idx + 1) % candidates.length,
                      );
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
              {isMock ? `${t("meeting.mockNote")} ` : ""}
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
                  {drawerMember.role} ·{" "}
                  {t(`meeting.status.${drawerMember.status}`)}
                </span>
              </div>
              <div className="meeting-msg-sub">
                {t("meeting.roundsSpoken", {
                  count: drawerMember.roundsSpoken,
                })}
                {drawerMember.sessionId &&
                  ` · ${t("meeting.session")}: ${drawerMember.sessionId}`}
              </div>
            </div>
            {drawerMember.status === "working" && (
              <button
                type="button"
                className="meeting-btn meeting-btn-danger"
                onClick={() => roomRef.current!.stopMember(drawerMember.id)}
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
              <p className="meeting-drawer-note">
                {t("meeting.processEmpty")}
              </p>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
