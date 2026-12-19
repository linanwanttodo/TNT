import { fireEvent, screen } from "@testing-library/react";
import { expect, test } from "vitest";
import { MockIdeMessenger } from "../../../context/MockIdeMessenger";
import { renderWithProviders } from "../../../util/test/render";
import { PluginsSection } from "./PluginsSection";

test("discover tab lists catalogue cards with source and capability badges", async () => {
  const messenger = new MockIdeMessenger();
  await renderWithProviders(<PluginsSection />, {
    mockIdeMessenger: messenger,
  });

  // Tabs in reference order, Errors carries the real mock error count.
  expect(screen.getByRole("tab", { name: "Discover" })).toBeTruthy();
  expect(screen.getByRole("tab", { name: "Installed" })).toBeTruthy();
  expect(screen.getByRole("tab", { name: "Marketplaces" })).toBeTruthy();
  await screen.findByRole("tab", { name: "Errors (1)" });

  await screen.findByText("pr-review");
  expect(
    screen.getAllByText(/github: anthropics\/claude-plugins-official/).length,
  ).toBeGreaterThan(0);
  expect(screen.getAllByText("agents").length).toBeGreaterThan(0);
  expect(screen.getByText("hooks")).toBeTruthy();
  // Category chips come from the catalogue entries themselves.
  expect(screen.getByRole("button", { name: "development" })).toBeTruthy();
});

test("search, preview, confirm installs through the trust gate", async () => {
  const messenger = new MockIdeMessenger();
  await renderWithProviders(<PluginsSection />, {
    mockIdeMessenger: messenger,
  });

  await screen.findByText("pr-review");
  fireEvent.change(screen.getByPlaceholderText(/Search the marketplace/), {
    target: { value: "pr-review" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Search" }));

  await screen.findByText("pr-review");
  fireEvent.click(screen.getByRole("button", { name: "Install" }));

  // Confirmation shows provenance, dependencies and the trust note
  // before anything installs.
  await screen.findByText("Install pr-review?");
  expect(
    screen.getByText("github: anthropics/claude-plugins-official"),
  ).toBeTruthy();
  expect(screen.getByText("agents, hooks")).toBeTruthy();
  expect(
    screen.getByText(/feature-dev@claude-plugins-official from marketplace/),
  ).toBeTruthy();
  expect(screen.getByText(/Only install plugins you trust/)).toBeTruthy();
  expect(
    messenger.mockPlugins.some((plugin) => plugin.name === "pr-review"),
  ).toBe(false);

  fireEvent.click(screen.getAllByRole("button", { name: "Install" })[0]);
  await screen.findByText(/Installed pr-review@claude-plugins-official/);
  expect(
    messenger.mockPlugins.some((plugin) => plugin.name === "pr-review"),
  ).toBe(true);
});

test("detail page shows capabilities, token estimate and actions", async () => {
  const messenger = new MockIdeMessenger();
  await renderWithProviders(<PluginsSection />, {
    mockIdeMessenger: messenger,
  });

  await screen.findByText("feature-dev");
  fireEvent.click(screen.getByLabelText("Details for feature-dev"));

  await screen.findByText("Capabilities");
  expect(screen.getByText("feature-plan, feature-ship")).toBeTruthy();
  expect(screen.getByText("code-architect")).toBeTruthy();
  expect(screen.getByText("PreToolUse")).toBeTruthy();
  expect(screen.getByText(/Context cost estimate: ~1234 tokens/)).toBeTruthy();
  expect(screen.getByText(/4936 chars \/ 4/)).toBeTruthy();

  fireEvent.click(screen.getByRole("button", { name: "Back" }));
  await screen.findByText("pr-review");
});

test("catalogue-only detail declares capabilities without inventing names", async () => {
  const messenger = new MockIdeMessenger();
  await renderWithProviders(<PluginsSection />, {
    mockIdeMessenger: messenger,
  });

  await screen.findByText("pr-review");
  fireEvent.click(screen.getByLabelText("Details for pr-review"));

  await screen.findByText(/names are listed after install/);
  expect(screen.queryByText(/Context cost estimate/)).toBeNull();
  expect(screen.getByText(/Only install plugins you trust/)).toBeTruthy();
});

test("installed tab toggles and uninstalls after confirmation", async () => {
  const messenger = new MockIdeMessenger();
  await renderWithProviders(<PluginsSection />, {
    mockIdeMessenger: messenger,
  });

  await screen.findByText("pr-review");
  fireEvent.click(screen.getByRole("tab", { name: "Installed" }));
  await screen.findByText("legacy-lint");
  expect(screen.getByText("Enabled")).toBeTruthy();
  expect(screen.getByText("skills 2")).toBeTruthy();

  fireEvent.click(screen.getByLabelText("Disable feature-dev"));
  await screen.findByText(/Disabled feature-dev@/);
  expect(
    messenger.mockPlugins.find((plugin) => plugin.name === "feature-dev")
      ?.enabled,
  ).toBe(false);

  fireEvent.click(screen.getByLabelText("Uninstall feature-dev"));
  await screen.findByText("Uninstall feature-dev?");
  fireEvent.click(screen.getByRole("button", { name: "Uninstall" }));
  await screen.findByText(/Uninstalled feature-dev@/);
  expect(
    messenger.mockPlugins.some((plugin) => plugin.name === "feature-dev"),
  ).toBe(false);
});

test("marketplaces tab shows stats and adds, refreshes, removes sources", async () => {
  const messenger = new MockIdeMessenger();
  await renderWithProviders(<PluginsSection />, {
    mockIdeMessenger: messenger,
  });

  await screen.findByText("pr-review");
  fireEvent.click(screen.getByRole("tab", { name: "Marketplaces" }));

  await screen.findByText("claude-plugins-official");
  expect(screen.getByText(/2 available · 1 installed/)).toBeTruthy();
  expect(screen.getByText(/updated 20m ago/)).toBeTruthy();
  expect(
    screen.getByText("github anthropics/claude-plugins-official"),
  ).toBeTruthy();
  // The broken source shows its real error instead of a fake count.
  expect(screen.getByText(/catalogue unreadable/)).toBeTruthy();
  expect(screen.getByText(/manifest is not valid JSON/)).toBeTruthy();

  fireEvent.change(
    screen.getByPlaceholderText(/owner\/repo or git\/url\/file\/directory/),
    { target: { value: "acme/team-plugins" } },
  );
  fireEvent.click(screen.getByRole("button", { name: "Add marketplace" }));
  await screen.findByText(/Added marketplace team-plugins/);
  expect(
    messenger.mockMarketplaces.some((m) => m.name === "team-plugins"),
  ).toBe(true);

  fireEvent.click(
    screen.getByLabelText("Refresh marketplace claude-plugins-official"),
  );
  await screen.findByText(/Refreshed marketplace claude-plugins-official/);

  fireEvent.click(screen.getByLabelText("Remove marketplace community"));
  await screen.findByText("Remove marketplace community?");
  fireEvent.click(screen.getByRole("button", { name: "Remove" }));
  await screen.findByText(/Removed marketplace community/);
  expect(messenger.mockMarketplaces.some((m) => m.name === "community")).toBe(
    false,
  );
});

test("errors tab lists real catalogue errors", async () => {
  const messenger = new MockIdeMessenger();
  await renderWithProviders(<PluginsSection />, {
    mockIdeMessenger: messenger,
  });

  await screen.findByRole("tab", { name: "Errors (1)" });
  fireEvent.click(screen.getByRole("tab", { name: "Errors (1)" }));
  await screen.findByText("broken-market");
  expect(
    screen.getByText(/Marketplace catalogue could not be read/),
  ).toBeTruthy();
});
