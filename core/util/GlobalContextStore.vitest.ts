// core/util/GlobalContext.test.ts
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import fs from "node:fs";
import { GlobalContext } from "./GlobalContext";
import { getGlobalContextFilePath } from "./paths";

describe("GlobalContext", () => {
  let globalContext: GlobalContext;
  const globalContextFilePath = getGlobalContextFilePath();

  beforeEach(() => {
    // Remove the global context file if it exists
    if (fs.existsSync(globalContextFilePath)) {
      fs.unlinkSync(globalContextFilePath);
    }
    globalContext = new GlobalContext();
  });

  afterEach(() => {
    // Clean up
    if (fs.existsSync(globalContextFilePath)) {
      fs.unlinkSync(globalContextFilePath);
    }
  });

  it("should update and get a boolean value correctly", () => {
    globalContext.update("indexingPaused", true);
    const value = globalContext.get("indexingPaused");
    expect(value).toBe(true);
  });

  it("should update and get an object value correctly", () => {
    const workspaceIdentifier = "workspace-1";
    globalContext.update("lastSelectedProfileForWorkspace", {
      [workspaceIdentifier]: "profile-1",
    });

    const value = globalContext.get("lastSelectedProfileForWorkspace");
    expect(value).toEqual({ "workspace-1": "profile-1" });
  });

  it("should handle non-existent global context file gracefully on get", () => {
    const value = globalContext.get("indexingPaused");
    expect(value).toBeUndefined();
  });

  it("should handle non-existent global context file gracefully on update", () => {
    globalContext.update("indexingPaused", true);
    const value = globalContext.get("indexingPaused");
    expect(value).toBe(true);
  });

  it("should overwrite existing values", () => {
    globalContext.update("indexingPaused", true);
    expect(globalContext.get("indexingPaused")).toBe(true);

    globalContext.update("indexingPaused", false);
    expect(globalContext.get("indexingPaused")).toBe(false);
  });

  it("should handle JSON parsing errors gracefully on get", () => {
    fs.writeFileSync(globalContextFilePath, "{ invalid json }");
    const consoleWarnMock = vi
      .spyOn(console, "warn")
      .mockImplementation(() => {});
    const value = globalContext.get("indexingPaused");
    expect(value).toBeUndefined();
    expect(consoleWarnMock).toHaveBeenCalledWith(
      expect.stringContaining("file preserved, not deleted"),
    );
    consoleWarnMock.mockRestore();
  });

  it("preserves corrupted file on get (never deletes user state)", () => {
    fs.writeFileSync(globalContextFilePath, "{ invalid json }");
    const consoleWarnMock = vi
      .spyOn(console, "warn")
      .mockImplementation(() => {});
    expect(globalContext.get("indexingPaused")).toBeUndefined();
    // Audit #15/#20: read must not destroy the file; it may hold OAuth
    // tokens / selections the user can repair by hand.
    expect(fs.existsSync(globalContextFilePath)).toBe(true);
    expect(fs.readFileSync(globalContextFilePath, "utf-8")).toBe(
      "{ invalid json }",
    );
    consoleWarnMock.mockRestore();
  });

  it("refuses to overwrite corrupted file on update and throws", () => {
    fs.writeFileSync(globalContextFilePath, "{ invalid json }");
    expect(() => globalContext.update("indexingPaused", true)).toThrow(
      /Refusing to overwrite malformed/,
    );
    expect(fs.readFileSync(globalContextFilePath, "utf-8")).toBe(
      "{ invalid json }",
    );
  });

  it("should update and retrieve multiple values correctly", () => {
    globalContext.update("indexingPaused", true);
    globalContext.update("hasDismissedConfigTsNoticeJetBrains", false);

    expect(globalContext.get("indexingPaused")).toBe(true);
    expect(globalContext.get("hasDismissedConfigTsNoticeJetBrains")).toBe(
      false,
    );
  });

  it("should handle updating hasAlreadyCreatedAPromptFile correctly", () => {
    globalContext.update("hasAlreadyCreatedAPromptFile", true);
    expect(globalContext.get("hasAlreadyCreatedAPromptFile")).toBe(true);
  });

  it("should not crash or throw when getting a key that hasn't been set", () => {
    expect(globalContext.get("hasAlreadyCreatedAPromptFile")).toBeUndefined();
  });

  describe("salvage functionality (read-only)", () => {
    const corruptedWithSharedConfig = (sharedConfig: string) =>
      `{\n  "indexingPaused": true,\n  "sharedConfig": ${sharedConfig},\n  "corrupted": { invalid json\n}`;

    it("salvages allowAnonymousTelemetry on read without touching the file", () => {
      const content = corruptedWithSharedConfig(
        '{"allowAnonymousTelemetry": false}',
      );
      fs.writeFileSync(globalContextFilePath, content);
      const consoleWarnMock = vi
        .spyOn(console, "warn")
        .mockImplementation(() => {});
      expect(globalContext.get("sharedConfig")).toEqual({
        allowAnonymousTelemetry: false,
      });
      expect(globalContext.getSharedConfig().allowAnonymousTelemetry).toBe(
        false,
      );
      expect(fs.readFileSync(globalContextFilePath, "utf-8")).toBe(content);
      consoleWarnMock.mockRestore();
    });

    it("update on corrupted file throws even when salvage is possible", () => {
      const content = corruptedWithSharedConfig(
        '{"allowAnonymousTelemetry": false}',
      );
      fs.writeFileSync(globalContextFilePath, content);
      expect(() => globalContext.update("indexingPaused", false)).toThrow(
        /Refusing to overwrite malformed/,
      );
      expect(fs.readFileSync(globalContextFilePath, "utf-8")).toBe(content);
    });

    it("does not salvage an invalid allowAnonymousTelemetry", () => {
      fs.writeFileSync(
        globalContextFilePath,
        corruptedWithSharedConfig(
          '{"allowAnonymousTelemetry": "not-a-boolean"}',
        ),
      );
      const consoleWarnMock = vi
        .spyOn(console, "warn")
        .mockImplementation(() => {});
      expect(globalContext.get("sharedConfig")).toBeUndefined();
      consoleWarnMock.mockRestore();
    });

    it("completely unparseable content: get undefined, update throws, file kept", () => {
      fs.writeFileSync(
        globalContextFilePath,
        "complete garbage not json at all",
      );
      const consoleWarnMock = vi
        .spyOn(console, "warn")
        .mockImplementation(() => {});
      expect(globalContext.get("indexingPaused")).toBeUndefined();
      expect(() => globalContext.update("indexingPaused", true)).toThrow(
        /Refusing to overwrite malformed/,
      );
      expect(fs.readFileSync(globalContextFilePath, "utf-8")).toBe(
        "complete garbage not json at all",
      );
      consoleWarnMock.mockRestore();
    });
  });
});
