import * as fs from "node:fs";
import * as path from "node:path";
import { describe, expect, test } from "vitest";

const pkg = JSON.parse(
  fs.readFileSync(path.join(__dirname, "..", "..", "package.json"), "utf8"),
);

const COMMAND = "tnt.generateCommitMessage";

describe("source control commit message action", () => {
  test("is a Source Control view title button", () => {
    const title = pkg.contributes.menus["scm/title"];
    expect(Array.isArray(title)).toBe(true);
    expect(title).toContainEqual({
      command: COMMAND,
      group: "navigation",
      when: "config.git.enabled && scmProvider == git",
    });
  });

  test("is not also contributed inside the input box", () => {
    const inputBox = pkg.contributes.menus["scm/inputBox"] ?? [];
    expect(inputBox.some((item: any) => item.command === COMMAND)).toBe(false);
  });

  test("has a codicon and a title for the button tooltip", () => {
    const command = pkg.contributes.commands.find(
      (item: any) => item.command === COMMAND,
    );
    expect(command).toBeDefined();
    expect(command.icon).toMatch(/^\$\(.+\)$/);
    expect(command.title.length).toBeGreaterThan(0);
  });

  test("is registered and activated on demand", () => {
    expect(pkg.activationEvents).toContain(`onCommand:${COMMAND}`);
  });
});
