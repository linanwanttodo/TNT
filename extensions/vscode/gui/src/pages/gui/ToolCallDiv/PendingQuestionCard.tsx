import { useState } from "react";
import { useAppDispatch, useAppSelector } from "../../../redux/hooks";
import { answerQuestion } from "../../../redux/thunks/answerQuestion";
import { AskQuestionCard } from "./AskQuestionCard";
import type { AskAnswerPayload } from "./askQuestionModel";

/**
 * The live AskQuestion prompt, docked above the composer while the host
 * is blocked on the answer. Renders nothing when no question is pending.
 */
export function PendingQuestionCard() {
  const dispatch = useAppDispatch();
  const pending = useAppSelector((state) => state.session.pendingQuestion);
  const [submittingRequestId, setSubmittingRequestId] = useState<
    string | undefined
  >(undefined);

  if (!pending) {
    return null;
  }

  const send = (payload: AskAnswerPayload) => {
    setSubmittingRequestId(pending.requestId);
    void dispatch(
      answerQuestion({ requestId: pending.requestId, payload }),
    ).finally(() => setSubmittingRequestId(undefined));
  };

  return (
    <div className="agent-ask-dock">
      <AskQuestionCard
        // A new ask starts with a clean draft even if the previous card
        // was still mounted.
        key={pending.requestId}
        questions={pending.questions}
        submitting={submittingRequestId === pending.requestId}
        onSubmit={send}
        onCancel={() =>
          send({
            answer: "",
            isCustomAnswer: false,
            answers: [],
            cancelled: true,
          })
        }
      />
    </div>
  );
}
