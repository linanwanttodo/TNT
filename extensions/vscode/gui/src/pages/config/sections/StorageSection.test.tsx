import { fireEvent, screen, waitFor } from "@testing-library/react";
import type { StorageUsageView } from "core/protocol/coreWebview";
import { expect, test, vi } from "vitest";
import { MockIdeMessenger } from "../../../context/MockIdeMessenger";
import { setLanguage } from "../../../i18n";
import { renderWithProviders } from "../../../util/test/render";
import { StorageSection } from "./StorageSection";

const baseUsage: StorageUsageView = {
  root: "/home/user/.tnt",
  generatedAt: "2026-12-24T00:00:00.000Z",
  totalBytes: 2048,
  categories: [
    {
      id: "sessions",
      label: "Sessions",
      description: "Conversations",
      deletable: true,
      paths: ["sessions"],
      sizeBytes: 1024,
      fileCount: 3,
    },
    {
      id: "cache",
      label: "Cache",
      description: "Disposable downloads",
      deletable: true,
      paths: ["cache"],
      sizeBytes: 1024,
      fileCount: 2,
      maxBytes: 512,
    },
    {
      id: "install",
      label: "Install",
      description: "Installed CLI program",
      deletable: false,
      paths: ["cli"],
      sizeBytes: 0,
      fileCount: 0,
    },
  ],
  configFiles: ["/home/user/.tnt/settings.json"],
  limits: { indexMaxBytes: 512, cacheMaxBytes: 512 },
  limitSources: { index: "default", cache: "default" },
  warnings: ["Cache over the cap"],
};

function messengerWith(
  overrides: {
    deleteCategories?: StorageUsageView;
  } = {},
) {
  const messenger = new MockIdeMessenger();
  const original = messenger.request.bind(messenger);
  const request = vi.spyOn(messenger, "request").mockImplementation((async (
    messageType: string,
    data: unknown,
  ) => {
    if (messageType === "storage/usage") {
      return { status: "success", content: baseUsage };
    }
    if (messageType === "storage/sessions") {
      return {
        status: "success",
        content: {
          sessions: [
            {
              id: "sess-1",
              kind: "cli-dir",
              title: "Refactor chat",
              sizeBytes: 2048,
              updatedAtMs: Date.parse("2026-12-24T00:00:00Z"),
              leased: false,
              symlinked: false,
            },
            {
              id: "sess-2",
              kind: "vscode-file",
              sizeBytes: 512,
              updatedAtMs: Date.parse("2026-12-23T00:00:00Z"),
              leased: false,
              symlinked: false,
            },
          ],
        },
      };
    }
    if (messageType === "storage/deleteSession") {
      return {
        status: "success",
        content: { ok: true, sessions: [] },
      };
    }
    if (messageType === "storage/delete") {
      return {
        status: "success",
        content: {
          freedBytes: 1024,
          deleted: (data as { categories: string[] }).categories,
          errors: [],
          usage: overrides.deleteCategories ?? baseUsage,
        },
      };
    }
    if (messageType === "storage/uninstall") {
      return {
        status: "success",
        content: { ok: true, message: "Removed 0 B of local data." },
      };
    }
    return original(messageType as never, data as never);
  }) as never);
  return { messenger, request };
}

test("shows categories, caps and warnings, and confirms before deleting", async () => {
  setLanguage("en");
  const { messenger, request } = messengerWith();
  await renderWithProviders(<StorageSection />, {
    mockIdeMessenger: messenger,
  });

  expect(await screen.findByText("Sessions")).toBeTruthy();
  expect(screen.getByText("Cache")).toBeTruthy();
  expect(screen.getByText("Cache over the cap")).toBeTruthy();

  const cacheCheckbox = screen.getByLabelText("Cache") as HTMLInputElement;
  fireEvent.click(cacheCheckbox);

  const deleteButtons = screen.getAllByRole("button", {
    name: "Delete selected",
  });
  fireEvent.click(deleteButtons[deleteButtons.length - 1]);

  expect(screen.getByText("Delete selected categories?")).toBeTruthy();
  expect(
    screen.getByText(/This permanently removes cache \(1 KiB\)/),
  ).toBeTruthy();
  expect(request.mock.calls.some(([type]) => type === "storage/delete")).toBe(
    false,
  );

  const deleteConfirmButtons = screen.getAllByRole("button", {
    name: "Delete",
  });
  fireEvent.click(deleteConfirmButtons[deleteConfirmButtons.length - 1]);
  await waitFor(() =>
    expect(request).toHaveBeenCalledWith("storage/delete", {
      categories: ["cache"],
      confirmed: true,
    }),
  );
  expect(await screen.findByText(/Deleted cache/)).toBeTruthy();
});

test("cleanup buttons confirm before calling storage/uninstall", async () => {
  setLanguage("en");
  const { messenger, request } = messengerWith();
  await renderWithProviders(<StorageSection />, {
    mockIdeMessenger: messenger,
  });
  await screen.findByText("Cleanup & uninstall");

  const removeButton = screen.getByRole("button", {
    name: "Delete all local data",
  });
  fireEvent.click(removeButton);
  fireEvent.click(screen.getAllByRole("button", { name: "Confirm" })[0]);
  await waitFor(() =>
    expect(request).toHaveBeenCalledWith("storage/uninstall", {
      target: "data",
      confirmed: true,
    }),
  );
});

test("lists session files with sizes and deletes after confirmation", async () => {
  setLanguage("en");
  const { messenger, request } = messengerWith();
  await renderWithProviders(<StorageSection />, {
    mockIdeMessenger: messenger,
  });

  expect(await screen.findByText("Session files")).toBeTruthy();
  expect(screen.getByText("Refactor chat")).toBeTruthy();
  expect(screen.getByText("sess-2")).toBeTruthy();

  const deleteButtons = screen.getAllByRole("button", { name: "Delete" });
  fireEvent.click(deleteButtons[0]);
  expect(screen.getByText(/Move Refactor chat \(2 KiB\)/)).toBeTruthy();
  const sessionConfirmButtons = screen.getAllByRole("button", {
    name: "Delete",
  });
  fireEvent.click(sessionConfirmButtons[0]);
  await waitFor(() =>
    expect(request).toHaveBeenCalledWith("storage/deleteSession", {
      id: "sess-1",
      kind: "cli-dir",
      confirmed: true,
    }),
  );
});
