import { fireEvent, screen } from "@testing-library/react";
import { expect, test } from "vitest";
import { MockIdeMessenger } from "../../../context/MockIdeMessenger";
import { renderWithProviders } from "../../../util/test/render";
import { PluginsSection } from "./PluginsSection";

test("renders plugin names, versions and enabled state", async () => {
  const messenger = new MockIdeMessenger();
  messenger.responses["plugins/list"] = {
    plugins: [
      {
        id: "feature-dev@official",
        name: "feature-dev",
        version: "1.0.0",
        description: "Feature workflow",
        enabled: true,
      },
    ],
  } as any;
  // The stateful mock handler would otherwise answer from its fixtures.
  delete messenger.responseHandlers["plugins/list"];

  await renderWithProviders(<PluginsSection />, {
    mockIdeMessenger: messenger,
  });

  await screen.findByText("feature-dev");
  expect(screen.getByText("1.0.0")).toBeTruthy();
  expect(screen.getByText("Enabled")).toBeTruthy();
});

test("search, preview, confirm installs through the trust gate", async () => {
  const messenger = new MockIdeMessenger();
  await renderWithProviders(<PluginsSection />, {
    mockIdeMessenger: messenger,
  });

  await screen.findByText("feature-dev");
  fireEvent.change(screen.getByPlaceholderText(/Search the marketplace/), {
    target: { value: "pr-review" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Search" }));

  await screen.findByText("pr-review");
  fireEvent.click(screen.getByRole("button", { name: "Install" }));

  // Confirmation shows provenance before anything installs.
  await screen.findByText("Install pr-review?");
  expect(
    screen.getByText("github: anthropics/claude-plugins-official"),
  ).toBeTruthy();
  expect(screen.getByText("agents, hooks")).toBeTruthy();
  expect(
    messenger.mockPlugins.some((plugin) => plugin.name === "pr-review"),
  ).toBe(false);

  fireEvent.click(screen.getAllByRole("button", { name: "Install" })[0]);
  await screen.findByText(/Installed pr-review@claude-plugins-official/);
  expect(
    messenger.mockPlugins.some((plugin) => plugin.name === "pr-review"),
  ).toBe(true);
});

test("toggle switch disables and uninstall removes after confirmation", async () => {
  const messenger = new MockIdeMessenger();
  await renderWithProviders(<PluginsSection />, {
    mockIdeMessenger: messenger,
  });

  await screen.findByText("feature-dev");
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
