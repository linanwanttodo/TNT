import { fireEvent, screen, waitFor } from "@testing-library/react";
import { expect, test, vi } from "vitest";
import { setLanguage } from "../../../i18n";
import { renderWithProviders } from "../../../util/test/render";
import {
  getSettingsMirror,
  setSettingsMirror,
} from "../../../util/settingsMirror";
import { AddModelInlineForm } from "./AddModelInlineForm";

test("inline form saves via settings/addModel and lands in the mirror", async () => {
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
  // Honest scope (re-audit #20): settings-only models are not yet
  // selectable in the CLI, whose runtime table comes from config.yaml.
  expect(screen.getByText(/cannot be selected in the CLI yet/)).toBeTruthy();

  fireEvent.change(screen.getByLabelText("Model name"), {
    target: { value: "my-model" },
  });
  fireEvent.change(screen.getByLabelText("Model ID"), {
    target: { value: "deepseek-chat" },
  });
  fireEvent.change(screen.getByLabelText("API Key"), {
    target: { value: "sk-inline-secret" },
  });
  fireEvent.change(screen.getByLabelText("Context length"), {
    target: { value: "128000" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Add model" }));

  await waitFor(() => expect(onDone).toHaveBeenCalledWith("my-model"));
  expect(request).toHaveBeenCalledWith("settings/addModel", {
    model: {
      name: "my-model",
      provider: "openai",
      model: "deepseek-chat",
      contextLength: 128000,
      roles: ["chat", "edit", "apply", "summarize"],
    },
    apiKey: "sk-inline-secret",
  });
  const models = getSettingsMirror().settings.models as {
    name: string;
    apiKey: unknown;
  }[];
  expect(models.map((m) => m.name)).toContain("my-model");
  expect(models[0].apiKey).toEqual({ $secret: "model:my-model" });
  expect(document.body.textContent).not.toContain("sk-inline-secret");
});

test("inline form validates and can cancel without saving", async () => {
  setLanguage("en");
  setSettingsMirror({ language: "en", models: [] }, [], {}, []);
  const onCancel = vi.fn();
  const { ideMessenger } = await renderWithProviders(
    <AddModelInlineForm
      existingNames={["taken"]}
      onDone={vi.fn()}
      onCancel={onCancel}
    />,
  );
  const request = vi.spyOn(ideMessenger, "request");

  fireEvent.click(screen.getByRole("button", { name: "Add model" }));
  expect(await screen.findByRole("alert")).toBeTruthy();
  expect(request).not.toHaveBeenCalledWith(
    "settings/addModel",
    expect.anything(),
  );

  fireEvent.change(screen.getByLabelText("Model name"), {
    target: { value: "taken" },
  });
  fireEvent.change(screen.getByLabelText("Model ID"), {
    target: { value: "x" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Add model" }));
  expect((await screen.findByRole("alert")).textContent).toContain("taken");

  fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
  expect(onCancel).toHaveBeenCalled();
});
