import type {
  MeetingCreateRequest,
  MeetingEvent,
  MeetingHostState,
  MeetingMergePlanView,
} from "core/meeting/types";
import type { IIdeMessenger } from "../../context/IdeMessenger";

/**
 * The panel's line to the extension-host meeting service. The room lives
 * in the host; this client only sends intents and receives pushed events.
 * There is no local/mock runner behind this interface in the product.
 */
export interface MeetingClient {
  getState(): Promise<MeetingHostState>;
  create(request: MeetingCreateRequest): Promise<MeetingHostState>;
  say(text: string): Promise<MeetingHostState>;
  review(): Promise<MeetingHostState>;
  summarize(): Promise<MeetingHostState>;
  stop(memberId?: string): Promise<MeetingHostState>;
  answerPermission(
    requestId: string,
    optionId: string | null,
  ): Promise<MeetingHostState>;
  mergePlan(memberId: string): Promise<MeetingMergePlanView>;
  mergeApply(
    memberId: string,
    confirmed: boolean,
  ): Promise<MeetingMergePlanView>;
  processLog(memberId: string): Promise<string | null>;
  onEvent(listener: (event: MeetingEvent) => void): () => void;
}

async function unwrap<T>(
  promise: Promise<{ status: string; content?: T; error?: string }>,
): Promise<T> {
  const result = await promise;
  if (result.status === "error") {
    throw new Error(result.error ?? "Meeting host request failed.");
  }
  return result.content as T;
}

export function createIdeMeetingClient(
  ideMessenger: IIdeMessenger,
): MeetingClient {
  return {
    getState: () => unwrap(ideMessenger.request("meeting/getState", undefined)),
    create: (request) =>
      unwrap(ideMessenger.request("meeting/create", request)),
    say: (text) => unwrap(ideMessenger.request("meeting/say", { text })),
    review: () => unwrap(ideMessenger.request("meeting/review", undefined)),
    summarize: () =>
      unwrap(ideMessenger.request("meeting/summarize", undefined)),
    stop: (memberId) =>
      unwrap(ideMessenger.request("meeting/stop", { memberId })),
    answerPermission: (requestId, optionId) =>
      unwrap(
        ideMessenger.request("meeting/permission", { requestId, optionId }),
      ),
    mergePlan: (memberId) =>
      unwrap(ideMessenger.request("meeting/mergePlan", { memberId })),
    mergeApply: (memberId, confirmed) =>
      unwrap(
        ideMessenger.request("meeting/mergeApply", { memberId, confirmed }),
      ),
    processLog: async (memberId) =>
      (await unwrap(ideMessenger.request("meeting/processLog", { memberId })))
        .processLog,
    onEvent: (listener) => {
      const handler = (event: {
        data: { messageType?: string; data?: MeetingEvent };
      }) => {
        if (event.data?.messageType === "meeting/event" && event.data.data) {
          listener(event.data.data);
        }
      };
      window.addEventListener("message", handler as unknown as EventListener);
      return () =>
        window.removeEventListener(
          "message",
          handler as unknown as EventListener,
        );
    },
  };
}
