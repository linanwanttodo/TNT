import { createAsyncThunk } from "@reduxjs/toolkit";
import type { AskAnswerPayload } from "../../pages/gui/ToolCallDiv/askQuestionModel";
import { clearPendingQuestion } from "../slices/sessionSlice";
import { ThunkApiType } from "../store";

/**
 * Sends the user's AskQuestion answer back to the host, mirroring
 * resolveToolPermission: the request arrives as a `question.requested`
 * engine event and the answer returns on its own message with the same
 * { sessionId, requestId } envelope.
 *
 * Host contract (core/protocol/coreWebview.ts, AgentQuestionResponse):
 * message type `agent/questionResponse` with payload
 * `{ sessionId, requestId, answer, isCustomAnswer, answers, cancelled? }`
 * where `answers` is one `{ question, answer, isCustomAnswer, selected? }`
 * per question in request order, `answer` is the folded string (plain for
 * one question, Q/A blocks for a set), and `cancelled: true` means the
 * user skipped.
 */
export const answerQuestion = createAsyncThunk<
  void,
  { requestId: string; payload: AskAnswerPayload },
  ThunkApiType
>(
  "chat/answerQuestion",
  async ({ requestId, payload }, { dispatch, extra, getState }) => {
    await extra.ideMessenger.request("agent/questionResponse", {
      sessionId: getState().session.id,
      requestId,
      answer: payload.answer,
      isCustomAnswer: payload.isCustomAnswer,
      answers: payload.answers,
      ...(payload.cancelled ? { cancelled: true } : {}),
    });
    dispatch(clearPendingQuestion({ requestId }));
  },
);
