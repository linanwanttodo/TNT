import { screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { renderWithProviders } from "../../../util/test/render";
import { Chat } from "../Chat";

function setSurface(surface: "editor" | undefined) {
  (window as { tntAgentSurface?: string }).tntAgentSurface = surface;
}

describe("editor-area Agent panel surface", () => {
  afterEach(() => {
    setSurface(undefined);
  });

  it("shows the centred empty composer with context controls", async () => {
    setSurface("editor");
    const { container } = await renderWithProviders(<Chat />);

    const shell = container.querySelector(".agent-shell");
    expect(shell?.getAttribute("data-surface")).toBe("editor");
    expect(container.querySelector(".agent-editor-center")).not.toBeNull();
    expect(container.querySelector(".agent-editor-chips")).not.toBeNull();
    expect(await screen.findByText("main")).toBeInTheDocument();
    expect(await screen.findByText("This computer")).toBeInTheDocument();
  });

  it("opens the plus menu with modes, attach and MCP", async () => {
    setSurface("editor");
    const { user } = await renderWithProviders(<Chat />);

    await user.click(screen.getByLabelText("Add context"));

    expect(
      await screen.findByPlaceholderText("Search skills, context, chats…"),
    ).toBeInTheDocument();
    expect(screen.getByText("Plan")).toBeInTheDocument();
    expect(screen.getByText("Debug")).toBeInTheDocument();
    expect(screen.getAllByText("Multitask").length).toBeGreaterThan(0);
    expect(screen.getByText("Ask")).toBeInTheDocument();
    expect(screen.getByText("Attach")).toBeInTheDocument();
    expect(screen.getByText("MCP")).toBeInTheDocument();
  });

  it("opens the machine popover with local, remote and connect options", async () => {
    setSurface("editor");
    const { user } = await renderWithProviders(<Chat />);

    await user.click(await screen.findByText("This computer"));

    expect(await screen.findByText("devbox")).toBeInTheDocument();
    expect(screen.getByText("Connect to remote host…")).toBeInTheDocument();
  });

  it("opens the branch popover with search and create branch", async () => {
    setSurface("editor");
    const { user } = await renderWithProviders(<Chat />);

    await user.click(await screen.findByText("main"));

    expect(
      await screen.findByPlaceholderText("Search branches…"),
    ).toBeInTheDocument();
    expect(await screen.findByText("feat/agent-panel")).toBeInTheDocument();
    expect(screen.getByText("Create branch")).toBeInTheDocument();
  });

  it("keeps the sidebar surface without the editor chrome", async () => {
    setSurface(undefined);
    const { container } = await renderWithProviders(<Chat />);

    expect(
      container.querySelector(".agent-shell")?.getAttribute("data-surface"),
    ).toBeNull();
    expect(container.querySelector(".agent-editor-center")).toBeNull();
  });
});
