import { render, screen, waitFor } from "@testing-library/react";
import { describe, expect, test, vi } from "vitest";
import { IdeMessengerContext } from "../context/IdeMessenger";
import {
  AttachmentPartView,
  MessageAttachmentParts,
} from "./AttachmentPartView";

function messengerWithRead(dataUrl: string | undefined) {
  return {
    post: vi.fn(),
    request: vi.fn(async () =>
      dataUrl
        ? { status: "success", content: { dataUrl }, done: true }
        : { status: "error", error: "not found", done: true },
    ),
  } as any;
}

const imagePart = {
  type: "attachment",
  attachment: {
    kind: "image",
    ref: "c".repeat(64),
    mime: "image/png",
    size: 2048,
    name: "shot.png",
  },
} as any;

describe("AttachmentPartView", () => {
  test("file attachment renders filename + size chip", () => {
    render(
      <AttachmentPartView
        part={
          {
            type: "attachment",
            attachment: {
              kind: "file",
              path: "/tmp/report.pdf",
              mime: "application/pdf",
              size: 3 * 1024 * 1024,
              name: "report.pdf",
            },
          } as any
        }
      />,
    );
    expect(screen.getByText("[File: report.pdf · 3.0 MB]")).toBeTruthy();
  });

  test("image attachment renders thumbnail from attachments/read", async () => {
    const dataUrl = "data:image/png;base64,abc";
    render(
      <IdeMessengerContext.Provider value={messengerWithRead(dataUrl)}>
        <AttachmentPartView part={imagePart} />
      </IdeMessengerContext.Provider>,
    );
    // Placeholder first, then thumbnail once the host responds.
    expect(screen.getByText(/\[Image: shot\.png/)).toBeTruthy();
    await waitFor(() => {
      const img = document.querySelector("img");
      expect(img?.getAttribute("src")).toBe(dataUrl);
    });
  });

  test("image attachment degrades to placeholder when read fails", async () => {
    render(
      <IdeMessengerContext.Provider value={messengerWithRead(undefined)}>
        <AttachmentPartView
          part={{
            ...imagePart,
            attachment: { ...imagePart.attachment, ref: "d".repeat(64) },
          }}
        />
      </IdeMessengerContext.Provider>,
    );
    expect(screen.getByText(/\[Image: shot\.png/)).toBeTruthy();
    await waitFor(() => {
      expect(document.querySelector("img")).toBeNull();
    });
  });

  test("legacy base64 imageUrl renders thumbnail, not raw text", () => {
    const url = "data:image/png;base64,iVBORw0KGgo=";
    render(
      <MessageAttachmentParts
        content={[
          { type: "text", text: "hi" },
          { type: "imageUrl", imageUrl: { url } },
        ]}
      />,
    );
    const img = document.querySelector("img");
    expect(img?.getAttribute("src")).toBe(url);
    expect(screen.queryByText(/base64/)).toBeNull();
  });
});
