import { ChatHistoryItem } from "core";
import { renderChatMessage } from "core/util/messageContent";
import { useAppSelector } from "../../redux/hooks";
import { messageTextOnly } from "../../util/attachments";
import { selectUIConfig } from "../../redux/slices/configSlice";
import ThinkingBlockPeek from "../mainInput/belowMainInput/ThinkingBlockPeek";
import { MessageAttachmentParts } from "../AttachmentPartView";
import StyledMarkdownPreview from "../StyledMarkdownPreview";
import ThinkingIndicator from "./ThinkingIndicator";

interface StepContainerProps {
  item: ChatHistoryItem;
  index: number;
  isLast: boolean;
  /** The reasoning is merged into the tool aggregate line above. */
  hideReasoning?: boolean;
}

export default function StepContainer(props: StepContainerProps) {
  const uiConfig = useAppSelector(selectUIConfig);

  const hasText = renderChatMessage(props.item.message).trim() !== "";
  const hasReasoning =
    !props.hideReasoning && !!props.item.reasoning?.text?.trim();
  const content = props.item.message.content;
  const hasAttachments =
    Array.isArray(content) && content.some((part) => part.type !== "text");

  return (
    <div>
      {(hasText || hasReasoning || hasAttachments) && (
        <div>
          {uiConfig?.displayRawMarkdown ? (
            <>
              {/* Raw view keeps core's inline [Image: name] placeholders. */}
              <pre className="text-2xs max-w-full overflow-x-auto whitespace-pre-wrap break-words p-4">
                {renderChatMessage(props.item.message)}
              </pre>
            </>
          ) : (
            <>
              {hasReasoning && props.item.reasoning?.text?.trim() && (
                <ThinkingBlockPeek
                  content={props.item.reasoning.text}
                  index={props.index}
                  prevItem={props.index > 0 ? props.item : null}
                  inProgress={!props.item.reasoning?.endAt}
                />
              )}

              <StyledMarkdownPreview
                isRenderingInStepContainer
                source={messageTextOnly(content)}
                itemIndex={props.index}
              />
              <MessageAttachmentParts content={content} />
            </>
          )}
        </div>
      )}
      {props.isLast && <ThinkingIndicator historyItem={props.item} />}

      {/* Compaction stays internal to the model context; the summary is not
          rendered in the transcript. */}
    </div>
  );
}
