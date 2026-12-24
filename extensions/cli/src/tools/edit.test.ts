import * as fs from "fs";
import * as os from "os";
import * as path from "path";

import { forgetSeenFiles, markFileAsSeen } from "core/tools/fileState.js";
import { TntError, TntErrorReason } from "core/util/errors.js";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  calculateLinesOfCodeDiff,
  getLanguageFromFilePath,
} from "core/telemetry/utils.js";

import { editTool } from "core/tools/edit.js";
import { generateDiff } from "core/tools/writeFile.js";

// The write goes through the shared atomic helper in core, which the suite's
// fs mock cannot reach, so the file it wrote is inspected through the real fs.
const actualFs = await vi.importActual<typeof import("fs")>("fs");

// Mock the dependencies
vi.mock("core/telemetry/telemetryService.js");
vi.mock("core/telemetry/utils.js");
vi.mock("core/tools/writeFile.js");
vi.mock("fs", async () => {
  const actual = await vi.importActual("fs");
  return {
    ...actual,
    existsSync: vi.fn(),
    readFileSync: vi.fn(),
    writeFileSync: vi.fn(),
    unlinkSync: vi.fn(),
    realpathSync: vi.fn(),
  };
});

describe("editTool", () => {
  // `/tmp` is not a directory on Windows - the write there died with `ENOENT`
  // on `D:\tmp\...`, which is a fixture bug and not a tool behaviour.
  const testFilePath = path.join(os.tmpdir(), "test-edit-file.txt");
  const originalContent = "Hello world\nThis is a test file\nGoodbye world";

  beforeEach(() => {
    vi.clearAllMocks();
    // Mock fs functions to simulate file operations
    vi.mocked(fs.existsSync).mockReturnValue(true);
    vi.mocked(fs.readFileSync).mockReturnValue(originalContent);
    vi.mocked(fs.writeFileSync).mockImplementation(() => {});
    vi.mocked(fs.realpathSync).mockImplementation((path) => path.toString());

    // Setup utility mocks with proper return values
    vi.mocked(calculateLinesOfCodeDiff).mockReturnValue({
      added: 1,
      removed: 0,
    });
    vi.mocked(getLanguageFromFilePath).mockReturnValue("javascript");
    vi.mocked(generateDiff).mockReturnValue("mocked diff");
  });

  afterEach(() => {
    vi.clearAllMocks();
    forgetSeenFiles();
    actualFs.rmSync(testFilePath, { force: true });
  });

  describe("preprocess", () => {
    it("should throw error if file has not been read", async () => {
      const args = {
        file_path: testFilePath,
        old_string: "Hello world",
        new_string: "Hi there",
      };

      const error = await editTool.preprocess!(args).catch((e) => e);
      expect(error).toBeInstanceOf(TntError);
      expect(error.reason).toBe(TntErrorReason.EditToolFileNotRead);
    });

    it("should throw error if file does not exist", async () => {
      const nonExistentFile = path.join(os.tmpdir(), "non-existent-file.txt");
      markFileAsSeen(nonExistentFile);
      vi.mocked(fs.existsSync).mockReturnValue(false);

      const args = {
        file_path: nonExistentFile,
        old_string: "Hello",
        new_string: "Hi",
      };

      const error = await editTool.preprocess!(args).catch((e) => e);
      expect(error).toBeInstanceOf(TntError);
      expect(error.reason).toBe(TntErrorReason.FileNotFound);
    });

    it("should throw error if old_string is not found", async () => {
      markFileAsSeen(testFilePath);
      vi.mocked(fs.readFileSync).mockReturnValue("Different content");

      const args = {
        file_path: testFilePath,
        old_string: "Not found",
        new_string: "Hi there",
      };

      const error = await editTool.preprocess!(args).catch((e) => e);
      expect(error).toBeInstanceOf(TntError);
      expect(error.reason).toBe(TntErrorReason.FindAndReplaceOldStringNotFound);
      // The failure the model reads says what the file has and what to do,
      // not just that the search failed.
      expect(error.message).toContain('Searched for the line "Not found"');
      expect(error.message).toContain("Read the file again");
    });

    it("should throw error if old_string appears multiple times and replace_all is false", async () => {
      markFileAsSeen(testFilePath);

      const args = {
        file_path: testFilePath,
        old_string: "world",
        new_string: "universe",
        replace_all: false,
      };

      const error = await editTool.preprocess!(args).catch((e) => e);
      expect(error).toBeInstanceOf(TntError);
      expect(error.reason).toBe(
        TntErrorReason.FindAndReplaceMultipleOccurrences,
      );
    });

    it("names the lines of every match when old_string is not unique", async () => {
      markFileAsSeen(testFilePath);

      const error = await editTool.preprocess!({
        file_path: testFilePath,
        old_string: "world",
        new_string: "universe",
        replace_all: false,
      }).catch((e) => e);

      // "world" sits on lines 1 and 3 of the fixture; without the positions
      // the model has to search the file itself for disambiguating context.
      expect(error.message).toContain("Error: old_string is not unique");
      expect(error.message).toContain("lines 1, 3");
      expect(error.message).toContain("Next step:");
      expect(error.message).toContain("replace_all=true");
    });

    it("structures a miss as what, why and next step, keeping the context", async () => {
      markFileAsSeen(testFilePath);
      vi.mocked(fs.readFileSync).mockReturnValue("Different content");

      const error = await editTool.preprocess!({
        file_path: testFilePath,
        old_string: "Not found",
        new_string: "Hi there",
      }).catch((e) => e);

      expect(error.message).toMatch(
        /^Error: old_string was not found[\s\S]*Why: Searched for the line "Not found"[\s\S]*Next step: read .* again/,
      );
    });

    it("should throw error if old_string and new_string are the same", async () => {
      markFileAsSeen(testFilePath);

      const args = {
        file_path: testFilePath,
        old_string: "Hello world",
        new_string: "Hello world",
      };

      const error = await editTool.preprocess!(args).catch((e) => e);
      expect(error).toBeInstanceOf(TntError);
      expect(error.reason).toBe(
        TntErrorReason.FindAndReplaceIdenticalOldAndNewStrings,
      );
    });

    it("should successfully preprocess valid single replacement", async () => {
      markFileAsSeen(testFilePath);

      const args = {
        file_path: testFilePath,
        old_string: "Hello world",
        new_string: "Hi there",
      };

      const result = await editTool.preprocess!(args);

      expect(result.args).toMatchObject({
        resolvedPath: testFilePath,
        newContent: "Hi there\nThis is a test file\nGoodbye world",
        oldContent: originalContent,
        oldString: "Hello world",
        newString: "Hi there",
        replaceAll: false,
      });
      expect(result.preview).toHaveLength(2);
      expect(result.preview?.[0]).toEqual({
        type: "text",
        content: "Will make the following changes:",
      });
      expect(result.preview?.[1]).toEqual({
        type: "diff",
        content: "mocked diff",
      });
    });

    it("should successfully preprocess replace_all", async () => {
      markFileAsSeen(testFilePath);

      const args = {
        file_path: testFilePath,
        old_string: "world",
        new_string: "universe",
        replace_all: true,
      };

      const result = await editTool.preprocess!(args);

      expect(result.args.newContent).toBe(
        "Hello universe\nThis is a test file\nGoodbye universe",
      );
    });

    it("keeps the replacement recipe for a safe rebase after approval", async () => {
      markFileAsSeen(testFilePath);

      const result = await editTool.preprocess!({
        file_path: testFilePath,
        old_string: "Hello world",
        new_string: "Hi there",
      });

      expect(result.args).toMatchObject({
        oldString: "Hello world",
        newString: "Hi there",
        replaceAll: false,
      });
    });
  });

  describe("run", () => {
    it("should successfully write file and return success message", async () => {
      const newContent = "Hi there\nThis is a test file\nGoodbye world";
      const args = {
        resolvedPath: testFilePath,
        newContent,
        oldContent: originalContent,
      };

      const result = await editTool.run(args);

      expect(result).toBe(
        `Successfully edited ${testFilePath}\nDiff:\nmocked diff`,
      );
      expect(actualFs.readFileSync(testFilePath, "utf-8")).toBe(newContent);
    });

    it("should throw error if file write fails", async () => {
      const args = {
        // A missing parent directory fails the real write; the suite's fs mock
        // only governs the calls this package makes itself.
        resolvedPath: path.join(`${testFilePath}-missing-dir`, "file.txt"),
        newContent: "new content",
        oldContent: originalContent,
      };

      const error = await editTool.run(args).catch((e) => e);
      expect(error).toBeInstanceOf(TntError);
      expect(error.reason).toBe(TntErrorReason.FileWriteError);
    });

    it("replays the replacement on a file changed during approval", async () => {
      const changed = "Header added externally\nHello world\nGoodbye world";
      const args = {
        resolvedPath: testFilePath,
        newContent: "Hi there\nThis is a test file\nGoodbye world",
        oldContent: originalContent,
        oldString: "Hello world",
        newString: "Hi there",
        replaceAll: false,
      };
      actualFs.writeFileSync(testFilePath, changed);
      vi.mocked(fs.readFileSync).mockReturnValue(changed);

      const result = await editTool.run(args);

      expect(result).toContain(`Successfully edited ${testFilePath}`);
      expect(actualFs.readFileSync(testFilePath, "utf-8")).toBe(
        "Header added externally\nHi there\nGoodbye world",
      );
    });

    it("refuses a stale replacement whose anchor no longer exists", async () => {
      const changed = "Header added externally\nGoodbye world";
      const args = {
        resolvedPath: testFilePath,
        newContent: "Hi there\nThis is a test file\nGoodbye world",
        oldContent: originalContent,
        oldString: "Hello world",
        newString: "Hi there",
        replaceAll: false,
      };
      actualFs.writeFileSync(testFilePath, changed);
      vi.mocked(fs.readFileSync).mockReturnValue(changed);

      const error = await editTool.run(args).catch((e) => e);

      expect(error).toBeInstanceOf(TntError);
      expect(error.reason).toBe(TntErrorReason.FindAndReplaceOldStringNotFound);
      expect(actualFs.readFileSync(testFilePath, "utf-8")).toBe(changed);
    });
  });

  describe("markFileAsSeen", () => {
    it("should allow editing after marking file as read", async () => {
      markFileAsSeen(testFilePath);

      const args = {
        file_path: testFilePath,
        old_string: "Hello world",
        new_string: "Hi there",
      };

      const result = await editTool.preprocess!(args);
      expect(result.args.newContent).toContain("Hi there");
    });
  });
});
