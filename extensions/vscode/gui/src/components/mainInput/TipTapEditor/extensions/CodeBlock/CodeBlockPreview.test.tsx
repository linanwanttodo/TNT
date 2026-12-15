import { screen } from "@testing-library/react";
import { NodeViewProps } from "@tiptap/react";
import { ContextItemWithId } from "core";
import { beforeEach, describe, it, vi } from "vitest";
import { renderWithProviders } from "../../../../../util/test/render";
import { CodeBlockPreview } from "./CodeBlockPreview";

const postIde = vi.fn();

vi.mock("../../../../../context/MockIdeMessenger", async (importOriginal) => {
  const original = (await importOriginal()) as any;
  return {
    ...original,
    MockIdeMessenger: class MockedMockIdeMessenger
      extends original.MockIdeMessenger
    {
      post(...args: any[]) {
        postIde(...args);
      }
    },
  };
});

describe("CodeBlockPreview", () => {
  const createMockContextItem = (
    overrides: Partial<ContextItemWithId> = {},
  ): ContextItemWithId => ({
    content: "console.log('test');",
    name: "test.ts",
    description: "Test file",
    id: {
      providerTitle: "file",
      itemId: "test-item-id",
    },
    uri: {
      type: "file",
      value: "/test/test.ts",
    },
    ...overrides,
  });

  const createMockNodeViewProps = (
    item: ContextItemWithId,
    selected = false,
  ): NodeViewProps => ({
    node: {
      attrs: {
        item,
      },
    } as any,
    view: {} as any,
    getPos: vi.fn(() => 0),
    innerDecorations: {} as any,
    editor: {} as any,
    extension: {} as any,
    HTMLAttributes: {},
    decorations: [] as any,
    selected,
    updateAttributes: vi.fn(),
    deleteNode: vi.fn(),
  });

  beforeEach(async () => {
    vi.clearAllMocks();
  });

  it("renders a compact chip instead of the selected code", async () => {
    const item = createMockContextItem({
      name: "pom.xml (19-22)",
      content: "<dependency>\n  <groupId>example</groupId>\n</dependency>",
    });
    const props = createMockNodeViewProps(item);

    await renderWithProviders(<CodeBlockPreview {...props} />);

    expect(screen.getByText("pom.xml (19-22)")).toBeTruthy();
    expect(screen.queryByText(/groupId/)).toBeNull();
    expect(
      document.querySelector(".agent-context-chip-icon svg"),
    ).not.toBeNull();
  });

  it("removes the chip without opening the file", async () => {
    const item = createMockContextItem();
    const props = createMockNodeViewProps(item);

    await renderWithProviders(<CodeBlockPreview {...props} />);

    screen.getByRole("button", { name: /remove test.ts/i }).click();

    expect(props.deleteNode).toHaveBeenCalled();
    expect(postIde).not.toHaveBeenCalled();
  });

  it("opens file when title is clicked", async () => {
    const item = createMockContextItem({
      id: { providerTitle: "file", itemId: "test-id" },
      uri: { type: "file", value: "/test/file.ts" },
      name: "test.ts",
    });
    const props = createMockNodeViewProps(item);

    await renderWithProviders(<CodeBlockPreview {...props} />);

    const title = screen.getByText("test.ts");
    title.click();

    expect(postIde).toHaveBeenCalled();
    expect(postIde).toHaveBeenCalledWith("showFile", {
      filepath: "/test/file.ts",
    });
  });
});
