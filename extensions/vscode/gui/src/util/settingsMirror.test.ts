import { beforeEach, describe, expect, it, vi } from "vitest";

import { setLocalStorage } from "./localStorage";
import {
  collectLocalStoragePrefs,
  getSettingsMirror,
  reportLocalStoragePrefs,
  setSettingsMirror,
  subscribeSettingsMirror,
  UI_SETTING_DEFAULTS,
  uiSubmitWithCtrlEnter,
  uiUsageSummary,
} from "./settingsMirror";

beforeEach(() => {
  localStorage.clear();
  setSettingsMirror({}, []);
});

describe("collectLocalStoragePrefs", () => {
  it("collects language/fontSize and only live agentSettingsPrefs fields", () => {
    setLocalStorage("language", "zh");
    setLocalStorage("fontSize", 14);
    setLocalStorage("agentSettingsPrefs", {
      submitWithCtrlEnter: true,
      newMessages: "queue",
      queuedMessages: "steer",
      usageSummary: "always",
      // Dead switches must never be reported.
      agentAutocomplete: true,
      webSearchTool: true,
      waitForMcpAuth: false,
    });

    expect(collectLocalStoragePrefs()).toEqual({
      language: "zh",
      fontSize: 14,
      agentSettingsPrefs: {
        submitWithCtrlEnter: true,
        newMessages: "queue",
        queuedMessages: "steer",
        usageSummary: "always",
      },
    });
  });

  it("returns undefined when nothing legacy exists", () => {
    expect(collectLocalStoragePrefs()).toBeUndefined();
  });

  it("omits agentSettingsPrefs when only dead switches are set", () => {
    setLocalStorage("agentSettingsPrefs", { webFetchTool: true });
    expect(collectLocalStoragePrefs()).toBeUndefined();
  });

  it("still collects after the marker: re-reporting is idempotent", () => {
    setLocalStorage("language", "en");
    setLocalStorage("settingsLocalStorageReportedV1", true);
    expect(collectLocalStoragePrefs()).toEqual({ language: "en" });
  });
});

describe("reportLocalStoragePrefs", () => {
  it("reports, clears legacy keys in S3, and sets the marker on ack", async () => {
    setLocalStorage("language", "zh");
    setLocalStorage("fontSize", 13);
    setLocalStorage("agentSettingsPrefs", { usageSummary: "never" });
    const request = vi.fn(async () => ({
      applied: ["language", "ui.fontSize", "ui.usageSummary"],
      ignored: [],
    }));

    await expect(reportLocalStoragePrefs(request)).resolves.toBe(true);

    expect(request).toHaveBeenCalledTimes(1);
    expect(request).toHaveBeenCalledWith({
      language: "zh",
      fontSize: 13,
      agentSettingsPrefs: { usageSummary: "never" },
    });
    expect(localStorage.getItem("language")).toBeNull();
    expect(localStorage.getItem("fontSize")).toBeNull();
    expect(localStorage.getItem("agentSettingsPrefs")).toBeNull();
    expect(
      JSON.parse(localStorage.getItem("settingsLocalStorageReportedV1")!),
    ).toBe(true);

    // Legacy keys are gone; a later launch has nothing to report.
    await expect(reportLocalStoragePrefs(request)).resolves.toBe(true);
    expect(request).toHaveBeenCalledTimes(1);
  });

  it("keeps legacy keys and marker unset when the host errors", async () => {
    setLocalStorage("language", "zh");
    const request = vi.fn(async () => undefined);

    await expect(reportLocalStoragePrefs(request)).resolves.toBe(false);

    expect(localStorage.getItem("language")).not.toBeNull();
    expect(localStorage.getItem("settingsLocalStorageReportedV1")).toBeNull();
  });

  it("keeps legacy keys when the request throws", async () => {
    setLocalStorage("fontSize", 15);
    const request = vi.fn(async () => {
      throw new Error("host gone");
    });

    await expect(reportLocalStoragePrefs(request)).resolves.toBe(false);
    expect(localStorage.getItem("fontSize")).not.toBeNull();
    expect(localStorage.getItem("settingsLocalStorageReportedV1")).toBeNull();
  });

  it("does not set the marker when there is nothing to report", async () => {
    const request = vi.fn(async () => ({ applied: [], ignored: [] }));

    await expect(reportLocalStoragePrefs(request)).resolves.toBe(true);

    expect(request).not.toHaveBeenCalled();
    expect(localStorage.getItem("settingsLocalStorageReportedV1")).toBeNull();
  });

  it("dedupes concurrent calls", async () => {
    setLocalStorage("language", "en");
    let resolveRequest: (value: {
      applied: string[];
      ignored: string[];
    }) => void = () => undefined;
    const request = vi.fn(
      () =>
        new Promise<{ applied: string[]; ignored: string[] }>((resolve) => {
          resolveRequest = resolve;
        }),
    );

    const first = reportLocalStoragePrefs(request);
    const second = reportLocalStoragePrefs(request);
    resolveRequest({ applied: ["language"], ignored: [] });

    await expect(first).resolves.toBe(true);
    await expect(second).resolves.toBe(true);
    expect(request).toHaveBeenCalledTimes(1);
  });
});

describe("settings mirror", () => {
  it("stores the latest settings and notifies subscribers", () => {
    const listener = vi.fn();
    const unsubscribe = subscribeSettingsMirror(listener);

    setSettingsMirror({ language: "zh-CN" }, ["language"]);

    expect(getSettingsMirror()).toMatchObject({
      settings: { language: "zh-CN" },
      changedKeys: ["language"],
      sources: {},
      layers: [],
    });
    expect(listener).toHaveBeenCalledWith(
      expect.objectContaining({ settings: { language: "zh-CN" } }),
    );

    unsubscribe();
    setSettingsMirror({}, []);
    expect(listener).toHaveBeenCalledTimes(1);
  });
});

describe("ui switch consumers read the mirror (audit #20)", () => {
  it("defaults are unified: submitWithCtrlEnter=true, usageSummary=auto", () => {
    expect(UI_SETTING_DEFAULTS).toEqual({
      submitWithCtrlEnter: true,
      usageSummary: "auto",
    });
    setSettingsMirror({}, []);
    expect(uiSubmitWithCtrlEnter()).toBe(true);
    expect(uiUsageSummary()).toBe("auto");
  });

  it("mirror values win over defaults and localStorage", () => {
    setLocalStorage("agentSettingsPrefs", {
      submitWithCtrlEnter: true,
      usageSummary: "always",
    });
    setSettingsMirror(
      { ui: { submitWithCtrlEnter: false, usageSummary: "never" } },
      [],
    );
    expect(uiSubmitWithCtrlEnter()).toBe(false);
    expect(uiUsageSummary()).toBe("never");
  });
});

describe("settings mirror load errors (re-audit #20)", () => {
  it("stores host load errors and clears them on a clean push", () => {
    setSettingsMirror(
      { language: "en" },
      [],
      {},
      [],
      ["/home/user/.tnt/settings.json: invalid JSON"],
    );
    expect(getSettingsMirror().errors).toEqual([
      "/home/user/.tnt/settings.json: invalid JSON",
    ]);
    setSettingsMirror({ language: "en" }, [], {}, [], []);
    expect(getSettingsMirror().errors).toEqual([]);
    // A push without errors means the file parses again.
    setSettingsMirror({ language: "en" }, []);
    expect(getSettingsMirror().errors).toEqual([]);
  });
});

describe("reportLocalStoragePrefs ignored ack (I16)", () => {
  it("keeps every legacy key when the host ignores the whole report", async () => {
    setLocalStorage("language", "zh");
    setLocalStorage("fontSize", 13);
    setLocalStorage("agentSettingsPrefs", { usageSummary: "never" });
    // Malformed settings.json on the host: nothing applied.
    const request = vi.fn(async () => ({
      applied: [],
      ignored: ["language", "ui.fontSize", "agentSettingsPrefs.usageSummary"],
    }));

    await expect(reportLocalStoragePrefs(request)).resolves.toBe(false);

    expect(localStorage.getItem("language")).not.toBeNull();
    expect(localStorage.getItem("fontSize")).not.toBeNull();
    expect(localStorage.getItem("agentSettingsPrefs")).not.toBeNull();
    expect(localStorage.getItem("settingsLocalStorageReportedV1")).toBeNull();
  });

  it("deletes only settled keys and keeps ignored prefs for retry", async () => {
    setLocalStorage("language", "zh");
    setLocalStorage("fontSize", 13);
    setLocalStorage("agentSettingsPrefs", {
      usageSummary: "never",
      newMessages: "queue",
    });
    const request = vi.fn(async () => ({
      applied: ["language", "ui.usageSummary"],
      ignored: ["ui.fontSize", "agentSettingsPrefs.newMessages"],
    }));

    await expect(reportLocalStoragePrefs(request)).resolves.toBe(false);

    expect(localStorage.getItem("language")).toBeNull();
    expect(localStorage.getItem("fontSize")).not.toBeNull();
    // Settled field dropped from the blob, ignored field retained.
    expect(JSON.parse(localStorage.getItem("agentSettingsPrefs")!)).toEqual({
      newMessages: "queue",
    });
    expect(localStorage.getItem("settingsLocalStorageReportedV1")).toBeNull();

    // Retry after the host is fixed settles the rest.
    const retry = vi.fn(async () => ({
      applied: ["ui.fontSize", "ui.newMessages"],
      ignored: [],
    }));
    await expect(reportLocalStoragePrefs(retry)).resolves.toBe(true);
    expect(localStorage.getItem("fontSize")).toBeNull();
    expect(localStorage.getItem("agentSettingsPrefs")).toBeNull();
    expect(
      JSON.parse(localStorage.getItem("settingsLocalStorageReportedV1")!),
    ).toBe(true);
  });
});
