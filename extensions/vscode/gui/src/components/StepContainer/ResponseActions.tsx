import { BarsArrowDownIcon } from "@heroicons/react/24/outline";
import { ChatHistoryItem } from "core";
import { useTranslation } from "../../i18n";
import { renderChatMessage } from "core/util/messageContent";
import { FeedbackButtons } from "../FeedbackButtons";
import { CopyIconButton } from "../gui/CopyIconButton";
import HeaderButtonWithToolTip from "../gui/HeaderButtonWithToolTip";

export interface ResponseActionsProps {
  isTruncated: boolean;
  onContinueGeneration: () => void;
  index: number;
  item: ChatHistoryItem;
  isLast: boolean;
}

export default function ResponseActions({
  onContinueGeneration,
  item,
  isTruncated,
}: ResponseActionsProps) {
  const { t } = useTranslation();
  return (
    <div className="agent-message-actions text-description-muted flex cursor-default items-center justify-start space-x-1 bg-transparent pb-0 text-xs">
      {isTruncated && (
        <HeaderButtonWithToolTip
          tabIndex={-1}
          text={t("chat.continueGeneration")}
          onClick={onContinueGeneration}
        >
          <BarsArrowDownIcon className="text-description-muted h-3.5 w-3.5" />
        </HeaderButtonWithToolTip>
      )}

      <CopyIconButton
        tabIndex={-1}
        text={renderChatMessage(item.message)}
        clipboardIconClassName="h-3.5 w-3.5 text-description-muted"
        checkIconClassName="h-3.5 w-3.5 text-description-muted"
      />

      <FeedbackButtons item={item} />
    </div>
  );
}
