import { fireEvent, render, screen } from "@testing-library/react";
import ThinkingBlockPeek from "./ThinkingBlockPeek";

test("keeps completed reasoning collapsed until its toggle is pressed", () => {
  render(
    <ThinkingBlockPeek
      content="First consider the cache."
      index={0}
      prevItem={null}
    />,
  );

  const block = screen.getByTestId("thinking-block-peek");
  expect(block.querySelector(".agent-thinking-content")).toBeNull();

  fireEvent.click(screen.getByRole("button", { name: "Thought" }));

  expect(block.querySelector(".agent-thinking-content")?.textContent).toContain(
    "First consider the cache.",
  );

  const chevron = block.querySelector("svg");
  expect(chevron?.classList.contains("agent-thinking-chevron")).toBe(true);
  expect(chevron?.classList.contains("agent-thinking-chevron-open")).toBe(true);
});
