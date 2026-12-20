import { CheckIcon, QuestionMarkCircleIcon } from "@heroicons/react/24/outline";
import { ToolCallState } from "core";
import { useState } from "react";
import { useTranslation } from "../../../i18n";
import Spinner from "../../../components/gui/Spinner";
import {
  AskAnswerItem,
  AskAnswerPayload,
  AskQuestionItem,
  buildAskAnswerPayload,
  normalizeAskQuestions,
} from "./askQuestionModel";

interface QuestionDraft {
  /** Marked options: one entry for single-select, several for multi. */
  selected: string[];
  /** Free-form answer; when non-empty it wins over the marked options. */
  custom: string;
}

function draftAnswer(
  question: AskQuestionItem,
  draft: QuestionDraft,
): AskAnswerItem | undefined {
  const custom = draft.custom.trim();
  if (custom) {
    return {
      question: question.question,
      answer: custom,
      isCustomAnswer: true,
    };
  }
  if (draft.selected.length > 0) {
    return {
      question: question.question,
      answer: draft.selected.join(", "),
      isCustomAnswer: false,
      ...(question.multiSelect ? { selected: [...draft.selected] } : {}),
    };
  }
  if (question.defaultAnswer) {
    return {
      question: question.question,
      answer: question.defaultAnswer,
      isCustomAnswer: false,
    };
  }
  return undefined;
}

/**
 * The answerable AskQuestion card. Options are real buttons, a free-form
 * answer is always available (matching the CLI tool, which never offers an
 * "other" option), multi-select questions toggle a marked set, and Skip
 * cancels the ask. A single single-select question submits on the option
 * click, like the permission bar; anything else submits explicitly.
 */
export function AskQuestionCard({
  questions,
  onSubmit,
  onCancel,
  submitting = false,
}: {
  questions: AskQuestionItem[];
  onSubmit: (payload: AskAnswerPayload) => void;
  onCancel: () => void;
  submitting?: boolean;
}) {
  const { t } = useTranslation();
  const [drafts, setDrafts] = useState<QuestionDraft[]>(() =>
    questions.map(() => ({ selected: [], custom: "" })),
  );

  const answers = questions.map((question, index) =>
    draftAnswer(question, drafts[index] ?? { selected: [], custom: "" }),
  );
  const canSubmit = answers.every((answer) => answer !== undefined);
  const instantSubmit =
    questions.length === 1 &&
    !questions[0].multiSelect &&
    !questions[0].freeText &&
    (questions[0].options?.length ?? 0) > 0;

  const submit = (nextDrafts: QuestionDraft[] = drafts) => {
    const resolved = questions.map((question, index) =>
      draftAnswer(question, nextDrafts[index] ?? { selected: [], custom: "" }),
    );
    if (resolved.every((answer) => answer !== undefined)) {
      onSubmit(buildAskAnswerPayload(questions, resolved as AskAnswerItem[]));
    }
  };

  const updateDraft = (index: number, patch: Partial<QuestionDraft>) => {
    setDrafts((previous) =>
      previous.map((draft, i) =>
        i === index ? { ...draft, ...patch } : draft,
      ),
    );
  };

  const toggleOption = (index: number, option: string) => {
    const question = questions[index];
    const draft = drafts[index] ?? { selected: [], custom: "" };
    if (question.multiSelect) {
      const selected = draft.selected.includes(option)
        ? draft.selected.filter((entry) => entry !== option)
        : [...draft.selected, option];
      updateDraft(index, { selected, custom: "" });
      return;
    }
    const next = drafts.map((entry, i) =>
      i === index ? { selected: [option], custom: "" } : entry,
    );
    setDrafts(next);
    if (instantSubmit && !submitting) {
      submit(next);
    }
  };

  return (
    <div className="agent-ask-card" data-testid="ask-question-card">
      <div className="agent-ask-head">
        <QuestionMarkCircleIcon className="agent-ask-icon" aria-hidden="true" />
        <span className="agent-ask-title">{t("tool.askTitle")}</span>
        {submitting && <Spinner />}
      </div>
      {questions.map((question, index) => {
        const draft = drafts[index] ?? { selected: [], custom: "" };
        const showOptions =
          !question.freeText && (question.options?.length ?? 0) > 0;
        return (
          <div key={index} className="agent-ask-question">
            {questions.length > 1 && (
              <div className="agent-ask-label">
                {question.header ?? `Q${index + 1}`}
              </div>
            )}
            <div className="agent-ask-text">{question.question}</div>
            {question.multiSelect && showOptions && (
              <div className="agent-ask-hint">{t("tool.askMultiHint")}</div>
            )}
            {showOptions && (
              <div className="agent-ask-options">
                {question.options!.map((option) => {
                  const marked =
                    draft.selected.includes(option) && !draft.custom.trim();
                  return (
                    <button
                      key={option}
                      type="button"
                      className="agent-ask-option"
                      data-marked={marked}
                      aria-pressed={marked}
                      disabled={submitting}
                      onClick={() => toggleOption(index, option)}
                    >
                      <span
                        className={
                          question.multiSelect
                            ? "agent-ask-checkbox"
                            : "agent-ask-radio"
                        }
                        data-marked={marked}
                        aria-hidden="true"
                      >
                        {marked && <CheckIcon className="h-3 w-3" />}
                      </span>
                      <span className="agent-ask-option-text">{option}</span>
                    </button>
                  );
                })}
              </div>
            )}
            <input
              type="text"
              className="agent-ask-input"
              value={draft.custom}
              disabled={submitting}
              placeholder={
                question.defaultAnswer ??
                (showOptions
                  ? t("tool.askCustomPlaceholder")
                  : t("tool.askFreePlaceholder"))
              }
              aria-label={question.question}
              onChange={(event) =>
                updateDraft(index, { custom: event.target.value })
              }
              onKeyDown={(event) => {
                if (event.key === "Enter" && canSubmit && !submitting) {
                  event.preventDefault();
                  submit();
                }
              }}
            />
          </div>
        );
      })}
      <div className="agent-ask-actions">
        <button
          type="button"
          className="agent-ask-action"
          data-kind="skip"
          disabled={submitting}
          onClick={onCancel}
        >
          {t("tool.askSkip")}
        </button>
        <button
          type="button"
          className="agent-ask-action"
          data-kind="submit"
          disabled={!canSubmit || submitting}
          onClick={() => submit()}
        >
          {t("tool.askSubmit")}
        </button>
      </div>
    </div>
  );
}

/**
 * The AskQuestion tool call in the transcript: the question set from its
 * args and, once it finishes, the answer text the tool returned. While it
 * runs, the answerable card is docked above the composer
 * (PendingQuestionCard); this row only reports that it is waiting.
 */
export function AskQuestionHistoryCard({
  toolCallState,
}: {
  toolCallState: ToolCallState;
}) {
  const { t } = useTranslation();
  const questions = normalizeAskQuestions(toolCallState.parsedArgs);
  const outputText = (toolCallState.output ?? [])
    .filter((item) => !item.hidden && item.content?.trim())
    .map((item) => item.content)
    .join("\n");
  const isActive =
    toolCallState.status === "calling" ||
    toolCallState.status === "generating" ||
    toolCallState.status === "generated";

  if (questions.length === 0) {
    // Args we cannot read: fall back to the plain result text.
    return outputText ? (
      <pre className="agent-tool-output">{outputText}</pre>
    ) : null;
  }

  return (
    <div className="agent-ask-card" data-testid="ask-question-history">
      <div className="agent-ask-head">
        <QuestionMarkCircleIcon className="agent-ask-icon" aria-hidden="true" />
        <span className="agent-ask-title">{t("tool.askTitle")}</span>
        {isActive && <Spinner />}
      </div>
      {questions.map((question, index) => (
        <div key={index} className="agent-ask-question">
          {questions.length > 1 && (
            <div className="agent-ask-label">
              {question.header ?? `Q${index + 1}`}
            </div>
          )}
          <div className="agent-ask-text">{question.question}</div>
          {!question.freeText && (question.options?.length ?? 0) > 0 && (
            <div className="agent-ask-options">
              {question.options!.map((option) => {
                // The tool result quotes the chosen option; mark only
                // what the result actually names.
                const chosen = outputText.includes(`"${option}"`);
                return (
                  <div
                    key={option}
                    className="agent-ask-option agent-ask-option-static"
                    data-marked={chosen}
                  >
                    <span
                      className={
                        question.multiSelect
                          ? "agent-ask-checkbox"
                          : "agent-ask-radio"
                      }
                      data-marked={chosen}
                      aria-hidden="true"
                    >
                      {chosen && <CheckIcon className="h-3 w-3" />}
                    </span>
                    <span className="agent-ask-option-text">{option}</span>
                  </div>
                );
              })}
            </div>
          )}
        </div>
      ))}
      {isActive ? (
        <div className="agent-ask-waiting">{t("tool.askWaiting")}</div>
      ) : (
        outputText && <div className="agent-ask-answer">{outputText}</div>
      )}
    </div>
  );
}
