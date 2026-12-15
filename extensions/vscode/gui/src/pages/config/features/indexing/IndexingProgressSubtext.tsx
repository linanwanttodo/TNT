import { IndexingProgressUpdate } from "core";
import { translate } from "../../../../i18n";

export interface IndexingProgressSubtextProps {
  update: IndexingProgressUpdate;
  onClick: () => void;
}

const STATUS_TO_SUBTITLE_TEXT: Record<
  IndexingProgressUpdate["status"],
  string | undefined
> = {
  done: "idx.sub.done",
  loading: "",
  waiting: "",
  indexing: "idx.sub.indexing",
  paused: "idx.sub.paused",
  failed: "idx.sub.failed",
  disabled: "idx.sub.disabled",
  cancelled: "idx.sub.cancelled",
};

function IndexingProgressSubtext({
  update,
  onClick,
}: IndexingProgressSubtextProps) {
  const showIndexingDesc = update.status === "indexing";

  return (
    <div className="flex justify-between">
      <span
        className={`text-lightgray inline-block cursor-pointer text-xs underline`}
        onClick={onClick}
      >
        {STATUS_TO_SUBTITLE_TEXT[update.status]
          ? translate(STATUS_TO_SUBTITLE_TEXT[update.status]!)
          : ""}
      </span>

      <div className={`${showIndexingDesc ? "w-2/3" : "flex-1"}`}>
        {showIndexingDesc && (
          <span className="text-lightgray block truncate text-right text-xs">
            {update.desc}
          </span>
        )}
      </div>
    </div>
  );
}

export default IndexingProgressSubtext;
