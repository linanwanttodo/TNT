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

test("permission rules are read-only, not fake editable controls (I14)", async () => {
  setLanguage("en");
  setSettingsMirror(
    {
      language: "en",
      permissions: {
        defaultMode: "bypassPermissions",
        allow: ["Bash(git status*)"],
        deny: ["Bash(rm*)"],
      },
      tools: { alwaysAllow: ["Read"] },
      disableAllHooks: true,
    },
    [],
    {},
    [],
  );
  const { ideMessenger } = await renderWithProviders(
    <UnifiedSettingsSection section="permissions" />,
  );
  const request = vi.spyOn(ideMessenger, "request");
  // Rules are visible with where-to-edit guidance, but there is no
  // editable control whose save the host would always reject.
  expect(screen.getAllByText(/Bash\(git status\*\)/).length).toBeGreaterThan(0);
  expect(screen.getByText(/Bash\(rm\*\)/)).toBeTruthy();
  expect(screen.queryByLabelText("Allow rules")).toBeNull();
  expect(screen.queryByLabelText("Deny rules")).toBeNull();
  expect(
    screen.getAllByText(/Read-only: edit settings\.json/).length,
  ).toBeGreaterThan(0);
  // Current bypass value shows as a disabled option; it is not
  // selectable, and choosing another mode still writes.
  const modeSelect = screen.getByLabelText(
    "Default permission mode",
  ) as HTMLSelectElement;
  const bypassOption = [...modeSelect.options].find(
    (option) => option.value === "bypassPermissions",
  );
  expect(bypassOption?.disabled).toBe(true);
  fireEvent.change(modeSelect, { target: { value: "plan" } });
  await waitFor(() =>
    expect(request).toHaveBeenCalledWith("settings/update", {
      key: "permissions.defaultMode",
      value: "plan",
      layer: "user",
    }),
  );
});

test("defaultMode is read-only in the project layer (I14)", async () => {
  setLanguage("en");
  setSettingsMirror(
    { language: "en", permissions: { defaultMode: "auto" } },
    [],
    {},
    [],
  );
  await renderWithProviders(<UnifiedSettingsSection section="permissions" />);
  fireEvent.change(screen.getByLabelText("Write layer"), {
    target: { value: "project" },
  });
  expect(screen.queryByLabelText("Default permission mode")).toBeNull();
  expect(
    screen.getByText(/Read-only in this layer; switch the write layer/),
  ).toBeTruthy();
});

test("every rendered field is GUI-writable somewhere or read-only by policy (I14)", async () => {
  const { SETTINGS_FIELDS } = await import("./UnifiedSettingsSection");
  const { isGuiWritableSettingsKey } =
    await import("core/settings/writePolicy");
  for (const field of SETTINGS_FIELDS) {
    const writableLayers = (["user", "project", "local"] as const).filter(
      (layer) => isGuiWritableSettingsKey(field.key, layer),
    );
    if (field.type === "env") {
      expect(writableLayers).toEqual([]);
    }
    // No field may offer a select option the policy rejects: the
    // defaultMode options are exactly the GUI-writable modes.
    if (field.key === "permissions.defaultMode") {
      expect(field.options?.map((option) => option.value)).not.toContain(
        "bypassPermissions",
      );
    }
  }
});

test("codeMode toggle lives in the tools section and writes the unified setting", async () => {
  setLanguage("en");
  setSettingsMirror({ language: "en", codeMode: false }, [], {}, []);
  const { ideMessenger } = await renderWithProviders(
    <UnifiedSettingsSection section="tools" />,
  );
  const request = vi.spyOn(ideMessenger, "request");
  const toggle = screen.getByLabelText("Code Mode (read-only pilot)");
  expect(toggle.getAttribute("data-on")).toBe("false");
  fireEvent.click(toggle);
  await waitFor(() =>
    expect(request).toHaveBeenCalledWith("settings/update", {
      key: "codeMode",
      value: true,
      layer: "user",
    }),
  );
});
