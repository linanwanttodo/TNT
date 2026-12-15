import { screen } from "@testing-library/react";
import { expect, test } from "vitest";
import { renderWithProviders } from "../../util/test/render";
import ConfigPage from "./index";

test("settings navigation opens the MCP page", async () => {
  await renderWithProviders(<ConfigPage />, {
    routerProps: { initialEntries: ["/config?tab=mcp"] } as any,
  });

  expect(
    screen.getByText("Connect MCP servers and manage the tools they expose"),
  ).toBeTruthy();
  expect(screen.getByRole("button", { name: "MCP" })).toBeTruthy();
});
