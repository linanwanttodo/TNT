import { fireEvent, screen } from "@testing-library/react";
import { expect, test } from "vitest";
import { MockIdeMessenger } from "../../../context/MockIdeMessenger";
import { renderWithProviders } from "../../../util/test/render";
import { McpSection } from "./McpSection";

test("lists mcp.json servers with enable state and toggles one", async () => {
  const messenger = new MockIdeMessenger();
  await renderWithProviders(<McpSection />, {
    mockIdeMessenger: messenger,
  });

  await screen.findByText("filesystem");
  expect(screen.getByText("memory")).toBeTruthy();
  fireEvent.click(screen.getByLabelText("Enable memory"));
  await screen.findByText(/Enabled MCP server memory/);
  expect(
    messenger.mockMcpServers.find((server) => server.name === "memory")
      ?.enabled,
  ).toBe(true);
});

test("search, preview, confirm installs; remove needs confirmation", async () => {
  const messenger = new MockIdeMessenger();
  await renderWithProviders(<McpSection />, {
    mockIdeMessenger: messenger,
  });

  await screen.findByText("filesystem");
  fireEvent.change(screen.getByPlaceholderText(/Search MCP servers/), {
    target: { value: "github" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Search" }));

  await screen.findByText("GitHub");
  fireEvent.click(screen.getByRole("button", { name: "Install" }));
  await screen.findByText("Install MCP server GitHub?");
  expect(
    screen.getByText("npx -y @modelcontextprotocol/server-github"),
  ).toBeTruthy();
  expect(screen.getByText("GITHUB_PERSONAL_ACCESS_TOKEN")).toBeTruthy();
  expect(
    messenger.mockMcpServers.some((server) => server.name === "github"),
  ).toBe(false);

  fireEvent.click(screen.getAllByRole("button", { name: "Install" })[0]);
  await screen.findByText(/Installed MCP server github/);
  expect(
    messenger.mockMcpServers.some((server) => server.name === "github"),
  ).toBe(true);

  fireEvent.click(screen.getByLabelText("Remove github"));
  await screen.findByText("Remove MCP server github?");
  fireEvent.click(screen.getByRole("button", { name: "Remove" }));
  await screen.findByText(/Removed MCP server github/);
  expect(
    messenger.mockMcpServers.some((server) => server.name === "github"),
  ).toBe(false);
});
