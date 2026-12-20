import { describe, expect, it, vi } from "vitest";

import * as vscode from "vscode";

import {
  StatusBarStatus,
  setFimModelStatus,
  setupStatusBar,
} from "../statusBar";

vi.mock("../../util/battery", () => ({
  Battery: class {},
}));

vi.mock("vscode", () => {
  const item = {
    text: "",
    tooltip: "",
    command: "",
    show: vi.fn(),
  };
  return {
    StatusBarAlignment: { Right: 2 },
    ConfigurationTarget: { Global: 1 },
    window: {
      createStatusBarItem: vi.fn(() => item),
    },
    workspace: {
      getConfiguration: vi.fn(() => ({
        get: vi.fn((_key: string, fallback?: unknown) => fallback),
      })),
      onDidChangeConfiguration: vi.fn(),
    },
    __item: item,
  };
});

const item = (vscode as any).__item;

describe("status bar FIM model availability", () => {
  it("shows an explicit warning when no completion model is available", () => {
    setupStatusBar(StatusBarStatus.Enabled);
    setFimModelStatus({
      available: false,
      reason: "补全模型「missing」未找到。",
    });
    expect(item.text).toContain("$(warning)");
    expect(item.text).toContain("无补全模型");
    expect(item.tooltip).toContain("missing");
    expect(item.tooltip).toContain("模型配置页");
    expect(item.command).toBe("tnt.openConfigPage");
  });

  it("recovers the enabled state once a model is available", () => {
    setFimModelStatus({ available: true, modelTitle: "fim-a" });
    expect(item.text).toBe("$(check) TNT");
    expect(item.command).toBe("tnt.openTabAutocompleteConfigMenu");
  });

  it("disabled state wins over the no-model warning", () => {
    setFimModelStatus({ available: false });
    setupStatusBar(StatusBarStatus.Disabled);
    expect(item.text).toBe("$(circle-slash) TNT");
    setupStatusBar(StatusBarStatus.Enabled);
    expect(item.text).toContain("无补全模型");
  });
});
