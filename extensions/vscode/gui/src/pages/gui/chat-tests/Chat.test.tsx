import { act, fireEvent, screen } from "@testing-library/react";
import { addAndSelectMockLlm } from "../../../util/test/config";
import { renderWithProviders } from "../../../util/test/render";
import { sessionSlice } from "../../../redux/slices/sessionSlice";
import {
  getElementByTestId,
  getElementByText,
  sendInputWithMockedResponse,
} from "../../../util/test/utils";
import { Chat } from "../Chat";

test("should render input box", async () => {
  await renderWithProviders(<Chat />);
  await getElementByTestId("tnt-input-box-main-editor-input");
});

test("context usage button is hidden until a message exists, then opens and closes", async () => {
  const { store, ideMessenger } = await renderWithProviders(<Chat />);

  expect(screen.queryByLabelText("Context usage")).not.toBeInTheDocument();

  await act(async () => {
    addAndSelectMockLlm(store, ideMessenger);
  });

  await sendInputWithMockedResponse(ideMessenger, "User input", [
    { role: "assistant", content: "Expected response" },
  ]);

  await act(async () => {
    store.dispatch(sessionSlice.actions.setContextPercentage(0.13));
  });

  const trigger = await screen.findByLabelText("Context usage");
  await act(() => {
    fireEvent.click(trigger);
  });
  expect(await screen.findByText("Context Usage")).toBeInTheDocument();

  const close = screen.getByLabelText("Close context usage");
  await act(() => {
    fireEvent.click(close);
  });
  expect(screen.queryByText("Context Usage")).not.toBeInTheDocument();
});

test("should be able to toggle modes", async () => {
  await renderWithProviders(<Chat />);
  await getElementByText("Manual");

  // Simulate cmd+. keyboard shortcut to toggle modes
  act(() => {
    document.dispatchEvent(
      new KeyboardEvent("keydown", {
        key: ".",
        metaKey: true, // cmd key on Mac
      }),
    );
  });

  // Check that it switched to Accept edits mode
  await getElementByText("Accept edits");

  act(() => {
    document.dispatchEvent(
      new KeyboardEvent("keydown", {
        key: ".",
        metaKey: true, // cmd key on Mac
      }),
    );
  });

  // The second press moves to Plan mode
  await getElementByText("Plan");

  act(() => {
    document.dispatchEvent(
      new KeyboardEvent("keydown", {
        key: ".",
        metaKey: true, // cmd key on Mac
      }),
    );
  });

  // The third press moves to Auto mode
  await getElementByText("Auto");

  act(() => {
    document.dispatchEvent(
      new KeyboardEvent("keydown", {
        key: ".",
        metaKey: true, // cmd key on Mac
      }),
    );
  });

  // The fourth press moves to Bypass permissions
  await getElementByText("Bypass permissions");

  act(() => {
    document.dispatchEvent(
      new KeyboardEvent("keydown", {
        key: ".",
        metaKey: true, // cmd key on Mac
      }),
    );
  });
  await getElementByText("Manual");
});

test("should send a message and receive a response", async () => {
  const { ideMessenger, store } = await renderWithProviders(<Chat />);

  // First add and select the mock LLM
  await act(async () => {
    addAndSelectMockLlm(store, ideMessenger);
  });

  const CONTENT = "Expected response";
  const INPUT = "User input";

  await sendInputWithMockedResponse(ideMessenger, INPUT, [
    { role: "assistant", content: CONTENT },
  ]);

  await getElementByText(CONTENT);
  await getElementByText(INPUT);
  expect(
    document.querySelectorAll('[data-testid^="tnt-input-box-"]'),
  ).toHaveLength(1);
});
