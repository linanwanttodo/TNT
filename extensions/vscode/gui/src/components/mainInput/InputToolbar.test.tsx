import { screen } from "@testing-library/react";
import { describe, expect, test } from "vitest";
import { renderWithProviders } from "../../util/test/render";
import InputToolbar from "./InputToolbar";

describe("InputToolbar attach control", () => {
  test("uses the Cursor-style attach button and tooltip", async () => {
    await renderWithProviders(
      <InputToolbar activeKey={null} isMainInput onFileSelected={() => {}} />,
    );

    const attach = screen.getByTestId("composer-attach-file");
    expect(attach.className).toContain("agent-composer-attach");
    expect(attach.getAttribute("aria-label")).toBeTruthy();
    expect(attach.getAttribute("data-tooltip-id")).toBeTruthy();
  });
});
