import type { MessagePart } from "core";
import { memo, useContext, useEffect, useState } from "react";
import { IdeMessengerContext } from "../context/IdeMessenger";
import {
  AttachmentRef,
  attachmentPlaceholderLabel,
  isAttachmentPart,
  nonTextParts,
  requestAttachmentDataUrl,
} from "../util/attachments";

// Cache resolved data URLs per attachment ref/path so re-renders and
// repeated history items don't re-request the host. Bounded: each entry can
// hold an image as a base64 string, so the oldest ones are dropped once the
// window has shown more attachments than the cap allows.
const DATA_URL_CACHE_LIMIT = 32;
const dataUrlCache = new Map<string, Promise<string | undefined>>();

function cacheKey(attachment: AttachmentRef): string {
  return attachment.ref ?? attachment.path ?? "";
}

function loadAttachmentDataUrl(
  ideMessenger: Parameters<typeof requestAttachmentDataUrl>[0],
  attachment: AttachmentRef,
): Promise<string | undefined> {
  const key = cacheKey(attachment);
  if (!key) {
    return Promise.resolve(undefined);
  }
  let cached = dataUrlCache.get(key);
  if (!cached) {
    cached = requestAttachmentDataUrl(ideMessenger, attachment).catch(
      () => undefined,
    );
    dataUrlCache.set(key, cached);
    while (dataUrlCache.size > DATA_URL_CACHE_LIMIT) {
      const oldest = dataUrlCache.keys().next().value;
      if (oldest === undefined) break;
      dataUrlCache.delete(oldest);
    }
  } else {
    // Re-inserting moves a hit to the young end, which is what makes the
    // eviction order least-recently-used rather than first-seen.
    dataUrlCache.delete(key);
    dataUrlCache.set(key, cached);
  }
  return cached;
}

const chipClassName =
  "my-1 inline-flex max-w-full items-center gap-1.5 rounded border border-solid border-[color:var(--vscode-panel-border)] px-2 py-1 text-xs text-description";

function AttachmentView({ attachment }: { attachment: AttachmentRef }) {
  const ideMessenger = useContext(IdeMessengerContext);
  const [dataUrl, setDataUrl] = useState<string | undefined>(undefined);
  const [imgError, setImgError] = useState(false);
  const label = attachmentPlaceholderLabel(attachment);

  useEffect(() => {
    if (attachment.kind !== "image") {
      return;
    }
    let cancelled = false;
    void loadAttachmentDataUrl(ideMessenger, attachment).then((url) => {
      if (!cancelled) {
        setDataUrl(url);
      }
    });
    return () => {
      cancelled = true;
    };
  }, [attachment, ideMessenger]);

  if (attachment.kind === "image" && dataUrl && !imgError) {
    return (
      <img
        src={dataUrl}
        alt={label}
        title={label}
        onError={() => setImgError(true)}
        className="my-1 block max-h-64 max-w-full rounded"
      />
    );
  }
  // Placeholder until (or unless) the thumbnail resolves; also the final
  // rendering for file attachments and unresolvable refs.
  return (
    <span className={chipClassName} title={attachment.path ?? attachment.ref}>
      {label}
    </span>
  );
}

/**
 * Renders a single non-text message part: attachment parts (placeholder or
 * thumbnail), legacy imageUrl parts (thumbnail for data/http URLs, never the
 * raw base64 text), and anything else as a generic placeholder.
 */
function LegacyImageView({ url }: { url: string }) {
  const [imgError, setImgError] = useState(false);
  if (
    !imgError &&
    (url.startsWith("data:image/") || /^https?:\/\//.test(url))
  ) {
    return (
      <img
        src={url}
        alt="[Image]"
        onError={() => setImgError(true)}
        className="my-1 block max-h-64 max-w-full rounded"
      />
    );
  }
  return <span className={chipClassName}>[Image]</span>;
}

export const AttachmentPartView = memo(function AttachmentPartView({
  part,
}: {
  part: MessagePart;
}) {
  if (isAttachmentPart(part)) {
    return <AttachmentView attachment={part.attachment} />;
  }
  if (part.type === "imageUrl") {
    return <LegacyImageView url={part.imageUrl?.url ?? ""} />;
  }
  if (part.type === "audio") {
    return <span className={chipClassName}>[Audio]</span>;
  }
  return <span className={chipClassName}>[Attachment]</span>;
});

/** Renders all non-text parts of a message content, in order. */
export function MessageAttachmentParts({
  content,
}: {
  content: string | MessagePart[] | undefined;
}) {
  const parts = nonTextParts(content);
  if (parts.length === 0) {
    return null;
  }
  return (
    <div className="flex flex-wrap items-start gap-1">
      {parts.map((part, index) => (
        <AttachmentPartView key={index} part={part} />
      ))}
    </div>
  );
}
