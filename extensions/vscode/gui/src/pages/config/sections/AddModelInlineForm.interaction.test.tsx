import { fireEvent, screen, waitFor } from "@testing-library/react";
import { expect, test, vi } from "vitest";
import { setLanguage } from "../../../i18n";
import { renderWithProviders } from "../../../util/test/render";
import { setSettingsMirror } from "../../../util/settingsMirror";
import { AddModelInlineForm } from "./AddModelInlineForm";

test("opens as a drawer, focuses the first field and closes on Escape", async () => {
  setLanguage("en");
  setSettingsMirror({ language: "en", models: [] }, [], {}, []);
  const onCancel = vi.fn();
  await renderWithProviders(
    <AddModelInlineForm
      existingNames={[]}
      onDone={vi.fn()}
      onCancel={onCancel}
    />,
  );

  const dialog = screen.getByRole("dialog", { name: "Add model" });
  expect(dialog.getAttribute("aria-modal")).toBe("true");
  expect(document.activeElement).toBe(screen.getByLabelText("Model name"));

  fireEvent.keyDown(document, { key: "Escape" });
  expect(onCancel).toHaveBeenCalledTimes(1);
});

test("backdrop click dismisses the drawer", async () => {
  setLanguage("en");
  setSettingsMirror({ language: "en", models: [] }, [], {}, []);
  const onCancel = vi.fn();
  await renderWithProviders(
    <AddModelInlineForm
      existingNames={[]}
      onDone={vi.fn()}
      onCancel={onCancel}
    />,
  );
  const backdrop = screen.getByRole("presentation");
  fireEvent.mouseDown(backdrop);
  expect(onCancel).toHaveBeenCalledTimes(1);
});

test("role chips are switches and the chosen roles are saved", async () => {
  setLanguage("en");
  setSettingsMirror({ language: "en", models: [] }, [], {}, []);
  const onDone = vi.fn();
  const { ideMessenger } = await renderWithProviders(
    <AddModelInlineForm
      existingNames={[]}
      onDone={onDone}
      onCancel={vi.fn()}
    />,
  );
  const request = vi.spyOn(ideMessenger, "request");

  const editChip = screen.getByRole("switch", { name: "edit" });
  const embedChip = screen.getByRole("switch", { name: "embed" });
  expect(editChip.getAttribute("aria-checked")).toBe("true");
  expect(embedChip.getAttribute("aria-checked")).toBe("false");

  fireEvent.click(editChip);
  fireEvent.click(embedChip);
  expect(editChip.getAttribute("aria-checked")).toBe("false");
  expect(embedChip.getAttribute("aria-checked")).toBe("true");

  fireEvent.change(screen.getByLabelText("Model name"), {
    target: { value: "drawer-model" },
  });
  fireEvent.change(screen.getByLabelText("Model ID"), {
    target: { value: "deepseek-chat" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Add model" }));

  await waitFor(() => expect(onDone).toHaveBeenCalledWith("drawer-model"));
  expect(request).toHaveBeenCalledWith("settings/addModel", {
    model: {
      name: "drawer-model",
      provider: "openai",
      model: "deepseek-chat",
      roles: ["chat", "apply", "summarize", "embed"],
    },
  });
});

test("required fields block submission with a single alert", async () => {
  setLanguage("en");
  setSettingsMirror({ language: "en", models: [] }, [], {}, []);
  const { ideMessenger } = await renderWithProviders(
    <AddModelInlineForm
      existingNames={[]}
      onDone={vi.fn()}
      onCancel={vi.fn()}
    />,
  );
  const request = vi.spyOn(ideMessenger, "request");

  fireEvent.click(screen.getByRole("button", { name: "Add model" }));
  expect((await screen.findByRole("alert")).textContent).toContain(
    "Model name is required",
  );
  expect(request).not.toHaveBeenCalledWith(
    "settings/addModel",
    expect.anything(),
  );
});
