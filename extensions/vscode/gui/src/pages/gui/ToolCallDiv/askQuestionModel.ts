/**
 * AskQuestion shapes from the core protocol (AgentQuizQuestion /
 * AgentQuizItemAnswer in core/protocol/agentEvents.ts), which mirror the
 * CLI tool's QuizQuestion / QuizItemAnswer.
 */
import type {
  AgentQuizItemAnswer,
  AgentQuizQuestion,
} from "core/protocol/agentEvents";

export type AskQuestionItem = AgentQuizQuestion;
export type AskAnswerItem = AgentQuizItemAnswer;

/** What the GUI sends back to the host for one ask. */
export interface AskAnswerPayload {
  /** One question is plain; several become Q/A blocks. */
  answer: string;
  isCustomAnswer: boolean;
  answers: AskAnswerItem[];
  /** The user skipped instead of answering. */
  cancelled?: boolean;
}

function asStringArray(value: unknown): string[] | undefined {
  if (!Array.isArray(value)) {
    return undefined;
  }
  const strings = value.filter(
    (entry): entry is string =>
      typeof entry === "string" && entry.length > 0,
  );
  return strings.length > 0 ? strings : undefined;
}

function normalizeItem(value: unknown): AskQuestionItem | undefined {
  if (typeof value !== "object" || value === null || Array.isArray(value)) {
    return undefined;
  }
  const record = value as Record<string, unknown>;
  if (typeof record.question !== "string" || !record.question.trim()) {
    return undefined;
  }
  return {
    question: record.question,
    ...(asStringArray(record.options)
      ? { options: asStringArray(record.options) }
      : {}),
    ...(typeof record.defaultAnswer === "string"
      ? { defaultAnswer: record.defaultAnswer }
      : {}),
    ...(typeof record.multiSelect === "boolean"
      ? { multiSelect: record.multiSelect }
      : {}),
    ...(typeof record.freeText === "boolean"
      ? { freeText: record.freeText }
      : {}),
    ...(typeof record.header === "string" && record.header
      ? { header: record.header }
      : {}),
  };
}

/**
 * Normalizes either ask shape into a question set: the `questions` array
 * form, or the legacy single `question`/`options`/`defaultAnswer` pair.
 * Accepts tool-call args and host question-request payloads alike.
 * Unusable entries are dropped rather than rendered as fake controls.
 */
export function normalizeAskQuestions(
  source: unknown,
): AskQuestionItem[] {
  if (typeof source !== "object" || source === null) {
    return [];
  }
  const record = source as Record<string, unknown>;
  if (Array.isArray(record.questions) && record.questions.length > 0) {
    return record.questions
      .map(normalizeItem)
      .filter((item): item is AskQuestionItem => item !== undefined);
  }
  const single = normalizeItem(record);
  return single ? [single] : [];
}

/**
 * The string contract the host consumes, identical to the CLI's
 * formatQuizAnswer: a single question keeps its plain answer, a set is
 * folded into Q/A blocks, a multi-select answer is comma-joined labels.
 */
export function formatAskAnswer(
  questions: AskQuestionItem[],
  answers: AskAnswerItem[],
): string {
  if (questions.length === 1) {
    return answers[0]?.answer ?? "";
  }
  return questions
    .map((question, index) => {
      const answer = answers[index]?.answer ?? "";
      return `Q: ${question.question}\nA: ${answer}`;
    })
    .join("\n\n");
}

export function buildAskAnswerPayload(
  questions: AskQuestionItem[],
  answers: AskAnswerItem[],
): AskAnswerPayload {
  return {
    answer: formatAskAnswer(questions, answers),
    isCustomAnswer: answers.some((answer) => answer.isCustomAnswer),
    answers,
  };
}
