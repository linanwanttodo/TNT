import { describe, expect, it } from "vitest";

import { handleTaskBoard } from "./taskBoard.js";

describe("handleTaskBoard", () => {
  it("opens the unified board instead of the team-only task list", () => {
    expect(handleTaskBoard()).toEqual({ openTaskBoard: true });
  });
});
