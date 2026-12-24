import * as fs from "node:fs";
import * as path from "node:path";
import { describe, expect, test } from "vitest";

const pkg = JSON.parse(
  fs.readFileSync(path.join(__dirname, "..", "package.json"), "utf8"),
);

describe("editor context menu", () => {
  test("TNT actions are direct, prominent top items", () => {
    const editorContext = pkg.contributes.menus["editor/context"];
    expect(Array.isArray(editorContext)).toBe(true);
    expect(editorContext[0]).toEqual({
      command: "tnt.focusContinueInputWithoutClear",
      group: "0_tnt@1",
    });
    expect(editorContext[1]).toEqual({
      command: "tnt.focusEdit",
      group: "0_tnt@2",
      when: "!editorReadonly",
    });
    expect(editorContext.some((item: any) => item.submenu)).toBe(false);
    for (const item of editorContext) {
      expect(item.group.startsWith("0_tnt")).toBe(true);
    }
  });

  test("Edit is titled Edit and runs the inline edit command", () => {
    const edit = pkg.contributes.commands.find(
      (command: any) => command.command === "tnt.focusEdit",
    );
    expect(edit.title).toBe("Edit");
    const addToChat = pkg.contributes.commands.find(
      (command: any) =>
        command.command === "tnt.focusContinueInputWithoutClear",
    );
    expect(addToChat.title).toBe("Add to Chat");
  });
});
