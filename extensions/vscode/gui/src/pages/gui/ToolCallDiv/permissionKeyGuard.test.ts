import { afterEach, describe, expect, it } from "vitest";

import {
  permissionActionIndexForCard,
  permissionActionIndexForKey,
  registerPermissionCard,
} from "./permissionKeyGuard";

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

describe("permissionActionIndexForCard (audit round2: multi-card)", () => {
  const unregisters: Array<() => void> = [];
  const mount = (cardId: string) => {
    unregisters.push(registerPermissionCard(cardId));
  };
  afterEach(() => {
    while (unregisters.length > 0) unregisters.pop()!();
  });

  const inCard = (cardId: string) => ({
    tagName: "BUTTON",
    closest: (selector: string) =>
      selector.includes("data-permission-card-id")
        ? { dataset: { permissionCardId: cardId } }
        : null,
  });

  it("one digit answers only the most recently mounted card", () => {
    mount("card-a");
    mount("card-b");
    const event = { key: "1", target: body };
    expect(permissionActionIndexForCard("card-a", event, body)).toBe(-1);
    expect(permissionActionIndexForCard("card-b", event, body)).toBe(0);
  });

  it("focus inside a card makes that card the one that answers", () => {
    mount("card-a");
    mount("card-b");
    const focused = inCard("card-a");
    const event = { key: "3", target: focused };
    expect(permissionActionIndexForCard("card-a", event, focused)).toBe(2);
    expect(permissionActionIndexForCard("card-b", event, focused)).toBe(-1);
  });

  it("unmounting the current card hands digits to the previous one", () => {
    mount("card-a");
    const unmountB = registerPermissionCard("card-b");
    unmountB();
    const event = { key: "1", target: body };
    expect(permissionActionIndexForCard("card-b", event, body)).toBe(-1);
    expect(permissionActionIndexForCard("card-a", event, body)).toBe(0);
  });

  it("typing still wins, and unregistered cards never answer", () => {
    mount("card-a");
    expect(
      permissionActionIndexForCard(
        "card-a",
        { key: "1", target: input },
        input,
      ),
    ).toBe(-1);
    expect(
      permissionActionIndexForCard("card-x", { key: "1", target: body }, body),
    ).toBe(-1);
  });
});
