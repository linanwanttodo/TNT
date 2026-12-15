import { screen } from "@testing-library/react";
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

  await renderWithProviders(<PluginsSection />, {
    mockIdeMessenger: messenger,
  });

  await screen.findByText("feature-dev");
  expect(screen.getByText("1.0.0")).toBeTruthy();
  expect(screen.getByText("Enabled")).toBeTruthy();
});
