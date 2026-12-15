import { IndexingProgressUpdate } from "core";
import { AnimatedEllipsis } from "../../../../components/AnimatedEllipsis";
import { translate } from "../../../../i18n";

export interface IndexingProgressTitleTextProps {
  update: IndexingProgressUpdate;
}

const STATUS_TO_TEXT: Record<IndexingProgressUpdate["status"], string> = {
  done: "idx.title.done",
  loading: "idx.title.loading",
  waiting: "idx.title.waiting",
  indexing: "idx.title.indexing",
  paused: "idx.title.paused",
  failed: "idx.title.failed",
  disabled: "idx.title.disabled",
  cancelled: "idx.title.cancelled",
};

function IndexingProgressTitleText({ update }: IndexingProgressTitleTextProps) {
  const showEllipsis = update.status === "loading";

  return (
    <span>
      {translate(STATUS_TO_TEXT[update.status])}
      {showEllipsis && <AnimatedEllipsis />}
    </span>
  );
}

export default IndexingProgressTitleText;
