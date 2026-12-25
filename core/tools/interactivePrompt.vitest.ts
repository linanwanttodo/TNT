import { describe, expect, it } from "vitest";

import { detectInteractivePrompt } from "./interactivePrompt.js";

describe("detectInteractivePrompt", () => {
  it("recognises sudo and plain password prompts as masked secrets", () => {
    const sudo = detectInteractivePrompt(
      "Reading package lists...\n[sudo] password for lin: ",
    );
    expect(sudo).toEqual({
      kind: "password",
      masked: true,
      prompt: "[sudo] password for lin:",
    });

    const plain = detectInteractivePrompt("Password: ");
    expect(plain?.kind).toBe("password");
    expect(plain?.masked).toBe(true);

    const ssh = detectInteractivePrompt("lin@box's password: ");
    expect(ssh?.masked).toBe(true);

    const passphrase = detectInteractivePrompt(
      "Enter passphrase for key '/home/lin/.ssh/id_ed25519': ",
    );
    expect(passphrase?.masked).toBe(true);

    const chinese = detectInteractivePrompt("请输入密码：");
    expect(chinese?.kind).toBe("password");
    expect(chinese?.masked).toBe(true);
  });

  it("recognises y/n confirmations as non-masked answers", () => {
    for (const line of [
      "Proceed? [Y/n] ",
      "Overwrite file? (y/N) ",
      "Are you sure you want to remove the package? [y/N]",
      "Do you want to continue? ",
      "是否继续？[y/N]",
    ]) {
      const detected = detectInteractivePrompt(`Some output\n${line}`);
      expect(detected, line).toEqual({
        kind: "confirmation",
        masked: false,
        prompt: line.trim(),
      });
    }
  });

  it("recognises an unfinished value prompt at the end of the output", () => {
    const detected = detectInteractivePrompt("Choose a branch: ");
    expect(detected).toEqual({
      kind: "input",
      masked: false,
      prompt: "Choose a branch:",
    });
  });

  it("does not treat an ordinary line followed by a newline as a prompt", () => {
    expect(detectInteractivePrompt("Building project:\n")).toBeUndefined();
    expect(detectInteractivePrompt("Done.\n")).toBeUndefined();
    expect(
      detectInteractivePrompt("error: something failed\n"),
    ).toBeUndefined();
    expect(
      detectInteractivePrompt("log: Do you want to continue? done\n"),
    ).toBeUndefined();
  });

  it("ignores colour escapes and carriage-return redraws", () => {
    const coloured = detectInteractivePrompt(
      "\u001b[33m[sudo] password for lin:\u001b[0m ",
    );
    expect(coloured?.kind).toBe("password");
    expect(coloured?.prompt).toBe("[sudo] password for lin:");

    const redrawn = detectInteractivePrompt(
      "progress 10%\rprogress 50%\rProceed? [Y/n] ",
    );
    expect(redrawn?.kind).toBe("confirmation");
    expect(redrawn?.prompt).toBe("Proceed? [Y/n]");
  });

  it("returns no prompt for empty output", () => {
    expect(detectInteractivePrompt("")).toBeUndefined();
    expect(detectInteractivePrompt("   \n")).toBeUndefined();
  });
});
