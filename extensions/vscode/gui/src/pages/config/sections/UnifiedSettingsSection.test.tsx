import { fireEvent, screen, waitFor } from "@testing-library/react";
import { expect, test, vi } from "vitest";
import { renderWithProviders } from "../../../util/test/render";
import { setSettingsMirror } from "../../../util/settingsMirror";
import { UnifiedSettingsSection } from "./UnifiedSettingsSection";
import { setLanguage } from "../../../i18n";

test("shows source layer, writes to chosen layer, secret not echoed", async () => {
  setLanguage("zh");
  setSettingsMirror(
    {
      language: "zh-CN",
      permissions: { defaultMode: "auto", allow: ["Bash(git status*)"] },
      models: [
        {
          name: "deepseek-flash",
          provider: "deepseek",
          model: "deepseek-chat",
          apiKey: { $plaintext: true },
        },
      ],
      ui: { fontSize: 14 },
    },
    [],
    {
      "permissions.defaultMode": {
        scope: "project",
        kind: "project",
        path: "/repo/.tnt/settings.json",
        readonly: false,
      },
    },
    [],
  );
  const { ideMessenger } = await renderWithProviders(
    <UnifiedSettingsSection section="permissions" />,
  );
  expect(screen.getByText(/默认权限模式 · 项目/)).toBeTruthy();

  const request = vi.spyOn(ideMessenger, "request");
  fireEvent.change(screen.getByLabelText("写入层"), {
    target: { value: "local" },
  });
  fireEvent.change(screen.getByLabelText("默认权限模式"), {
    target: { value: "plan" },
  });
  await waitFor(() =>
    expect(request).toHaveBeenCalledWith("settings/update", {
      key: "permissions.defaultMode",
      value: "plan",
      layer: "local",
    }),
  );
});

test("secret entry stores host-side and clears the input", async () => {
  setLanguage("en");
  setSettingsMirror(
    {
      language: "en",
      models: [
        {
          name: "deepseek-flash",
          provider: "deepseek",
          model: "deepseek-chat",
          apiKey: { $plaintext: true },
        },
      ],
    },
    [],
    {},
    [],
  );
  const { ideMessenger } = await renderWithProviders(
    <UnifiedSettingsSection section="models" />,
  );
  const request = vi.spyOn(ideMessenger, "request");
  const input = screen.getByLabelText(
    "deepseek-flash API key",
  ) as HTMLInputElement;
  fireEvent.change(input, { target: { value: "sk-secret-value" } });
  fireEvent.click(screen.getByRole("button", { name: "Save" }));
  // Single dedicated host operation; secret name is model-level, and
  // the generic settings/update channel is never used for models.
  await waitFor(() =>
    expect(request).toHaveBeenCalledWith("settings/saveModelSecret", {
      modelName: "deepseek-flash",
      value: "sk-secret-value",
    }),
  );
  expect(request).not.toHaveBeenCalledWith(
    "settings/update",
    expect.anything(),
  );
  await waitFor(() => expect(input.value).toBe(""));
  expect(document.body.textContent).not.toContain("sk-secret-value");
});

test("malformed settings errors are visible and a refused write explains itself", async () => {
  setLanguage("en");
  setSettingsMirror(
    { language: "en" },
    [],
    {},
    [],
    ["/home/user/.tnt/settings.json: invalid JSON: Unexpected token"],
  );
  const { ideMessenger } = await renderWithProviders(
    <UnifiedSettingsSection section="appearance" />,
  );
  // The corrupt state itself is visible before any write attempt
  // (re-audit #20: load errors used to be dropped on the way to the UI).
  expect(screen.getByText(/Settings file problem/)).toBeTruthy();
  expect(screen.getByText(/invalid JSON: Unexpected token/)).toBeTruthy();

  const request = vi.spyOn(ideMessenger, "request").mockResolvedValue({
    status: "error",
    error:
      "Refusing to overwrite malformed settings file: /home/user/.tnt/settings.json",
  } as never);
  fireEvent.change(screen.getByLabelText("Language"), {
    target: { value: "zh-CN" },
  });
  await waitFor(() =>
    expect(
      screen.getByText(/Refusing to overwrite malformed settings file/),
    ).toBeTruthy(),
  );
  expect(request).toHaveBeenCalledWith("settings/update", {
    key: "language",
    value: "zh-CN",
    layer: "user",
  });
});

test("env values are masked and not editable in the settings page", async () => {
  setLanguage("en");
  setSettingsMirror({ language: "en", env: { TOKEN: "********" } }, [], {}, []);
  await renderWithProviders(<UnifiedSettingsSection section="advanced" />);
  expect(screen.getByText(/TOKEN=\*\*\*\*\*\*\*\*/)).toBeTruthy();
  expect(screen.queryByLabelText("Environment")).toBeNull();
});
