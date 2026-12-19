import { describe, expect, it } from "vitest";

import { permissionActionIndexForKey } from "./permissionKeyGuard";

const body = { tagName: "BODY" };
const button = { tagName: "BUTTON" };
const input = { tagName: "INPUT" };
const textarea = { tagName: "TEXTAREA" };
const composer = {
  tagName: "DIV",
  isContentEditable: true,
};
const composerChild = {
  tagName: "SPAN",
  closest: (selector: string) =>
    selector.includes("contenteditable") ? composer : null,
};

describe("permissionActionIndexForKey (audit #16)", () => {
  it("answers number keys when not typing", () => {
    expect(permissionActionIndexForKey({ key: "1", target: body }, body)).toBe(
      0,
    );
    expect(
      permissionActionIndexForKey({ key: "3", target: button }, button),
    ).toBe(2);
    expect(permissionActionIndexForKey({ key: "5", target: body }, null)).toBe(
      4,
    );
  });

  it("digits typed in inputs/composer never approve", () => {
    for (const editable of [input, textarea, composer, composerChild]) {
      expect(
        permissionActionIndexForKey({ key: "1", target: editable }, editable),
      ).toBe(-1);
      expect(
        permissionActionIndexForKey({ key: "3", target: body }, editable),
      ).toBe(-1);
    }
  });

  it("ignores modified, repeated and non-number keys", () => {
    expect(
      permissionActionIndexForKey(
        { key: "1", ctrlKey: true, target: body },
        body,
      ),
    ).toBe(-1);
    expect(
      permissionActionIndexForKey(
        { key: "1", metaKey: true, target: body },
        body,
      ),
    ).toBe(-1);
    expect(
      permissionActionIndexForKey(
        { key: "1", repeat: true, target: body },
        body,
      ),
    ).toBe(-1);
    expect(permissionActionIndexForKey({ key: "a", target: body }, body)).toBe(
      -1,
    );
    expect(permissionActionIndexForKey({ key: "6", target: body }, body)).toBe(
      -1,
    );
  });
});
