import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { AskQuestionCard, AskQuestionHistoryCard } from "./AskQuestionCard";
import { normalizeAskQuestions } from "./askQuestionModel";

describe("normalizeAskQuestions", () => {
  it("reads the legacy single-question shape", () => {
    expect(
      normalizeAskQuestions({
        question: "用哪个方案？",
        options: ["A", "B"],
        defaultAnswer: "A",
      }),
    ).toEqual([
      { question: "用哪个方案？", options: ["A", "B"], defaultAnswer: "A" },
    ]);
  });

  it("reads the questions set and drops unusable entries", () => {
    expect(
      normalizeAskQuestions({
        questions: [
          { question: "Q1", options: ["x"], multiSelect: true, header: "范围" },
          { options: ["no question"] },
          "junk",
        ],
      }),
    ).toEqual([
      { question: "Q1", options: ["x"], multiSelect: true, header: "范围" },
    ]);
    expect(normalizeAskQuestions(undefined)).toEqual([]);
    expect(normalizeAskQuestions({})).toEqual([]);
  });
});

describe("AskQuestionCard", () => {
  it("submits a single-question option click immediately", () => {
    const onSubmit = vi.fn();
    render(
      <AskQuestionCard
        questions={[
          { question: "用哪个方案？", options: ["方案 A", "方案 B"] },
        ]}
        onSubmit={onSubmit}
        onCancel={vi.fn()}
      />,
    );
    fireEvent.click(screen.getByRole("button", { name: /方案 B/ }));
    expect(onSubmit).toHaveBeenCalledWith({
      answer: "方案 B",
      isCustomAnswer: false,
      answers: [
        { question: "用哪个方案？", answer: "方案 B", isCustomAnswer: false },
      ],
    });
  });

  it("submits a free-form answer as a custom answer", () => {
    const onSubmit = vi.fn();
    render(
      <AskQuestionCard
        questions={[{ question: "用哪个方案？", options: ["方案 A"] }]}
        onSubmit={onSubmit}
        onCancel={vi.fn()}
      />,
    );
    fireEvent.change(screen.getByLabelText("用哪个方案？"), {
      target: { value: "都不用，自己写" },
    });
    fireEvent.click(screen.getByRole("button", { name: /submit/i }));
    expect(onSubmit).toHaveBeenCalledWith({
      answer: "都不用，自己写",
      isCustomAnswer: true,
      answers: [
        {
          question: "用哪个方案？",
          answer: "都不用，自己写",
          isCustomAnswer: true,
        },
      ],
    });
  });

  it("toggles a multi-select set and submits the marked labels", () => {
    const onSubmit = vi.fn();
    render(
      <AskQuestionCard
        questions={[
          {
            question: "包含哪些？",
            options: ["测试", "文档", "截图"],
            multiSelect: true,
          },
        ]}
        onSubmit={onSubmit}
        onCancel={vi.fn()}
      />,
    );
    const submit = screen.getByRole("button", { name: /submit/i });
    expect((submit as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(screen.getByRole("button", { name: /测试/ }));
    fireEvent.click(screen.getByRole("button", { name: /截图/ }));
    fireEvent.click(screen.getByRole("button", { name: /截图/ })); // unmark
    fireEvent.click(screen.getByRole("button", { name: /文档/ }));
    expect(onSubmit).not.toHaveBeenCalled();
    fireEvent.click(submit);
    expect(onSubmit).toHaveBeenCalledWith({
      answer: "测试, 文档",
      isCustomAnswer: false,
      answers: [
        {
          question: "包含哪些？",
          answer: "测试, 文档",
          isCustomAnswer: false,
          selected: ["测试", "文档"],
        },
      ],
    });
  });

  it("collects a question set and folds it into Q/A blocks", () => {
    const onSubmit = vi.fn();
    render(
      <AskQuestionCard
        questions={[
          { question: "范围？", options: ["小", "大"], header: "范围" },
          { question: "备注？", freeText: true },
        ]}
        onSubmit={onSubmit}
        onCancel={vi.fn()}
      />,
    );
    // Selecting in a set does not submit until every question is answered.
    fireEvent.click(screen.getByRole("button", { name: /大/ }));
    expect(onSubmit).not.toHaveBeenCalled();
    const submit = screen.getByRole("button", { name: /submit/i });
    expect((submit as HTMLButtonElement).disabled).toBe(true);
    fireEvent.change(screen.getByLabelText("备注？"), {
      target: { value: "先做小的" },
    });
    fireEvent.click(submit);
    expect(onSubmit).toHaveBeenCalledWith({
      answer: "Q: 范围？\nA: 大\n\nQ: 备注？\nA: 先做小的",
      isCustomAnswer: true,
      answers: [
        { question: "范围？", answer: "大", isCustomAnswer: false },
        { question: "备注？", answer: "先做小的", isCustomAnswer: true },
      ],
    });
  });

  it("uses the default answer for an empty submission and can skip", () => {
    const onSubmit = vi.fn();
    const onCancel = vi.fn();
    render(
      <AskQuestionCard
        questions={[{ question: "分支名？", defaultAnswer: "lotus/ide-tools" }]}
        onSubmit={onSubmit}
        onCancel={onCancel}
      />,
    );
    fireEvent.click(screen.getByRole("button", { name: /submit/i }));
    expect(onSubmit).toHaveBeenCalledWith({
      answer: "lotus/ide-tools",
      isCustomAnswer: false,
      answers: [
        {
          question: "分支名？",
          answer: "lotus/ide-tools",
          isCustomAnswer: false,
        },
      ],
    });
    fireEvent.click(screen.getByRole("button", { name: /skip/i }));
    expect(onCancel).toHaveBeenCalledTimes(1);
  });
});

describe("AskQuestionHistoryCard", () => {
  function historyState(status: string, content?: string) {
    return {
      toolCallId: "ask-1",
      toolCall: {
        id: "ask-1",
        type: "function",
        function: { name: "AskQuestion", arguments: "{}" },
      },
      status,
      parsedArgs: { question: "用哪个方案？", options: ["方案 A", "方案 B"] },
      output: content
        ? [{ name: "Tool Result", description: "", content }]
        : undefined,
    } as any;
  }

  it("marks the option the tool result quotes and shows the answer", () => {
    render(
      <AskQuestionHistoryCard
        toolCallState={historyState("done", 'User selected option 2: "方案 B"')}
      />,
    );
    expect(screen.getByText("用哪个方案？")).toBeTruthy();
    expect(
      screen
        .getByText("方案 B")
        .closest(".agent-ask-option")
        ?.getAttribute("data-marked"),
    ).toBe("true");
    expect(
      screen
        .getByText("方案 A")
        .closest(".agent-ask-option")
        ?.getAttribute("data-marked"),
    ).toBe("false");
    expect(screen.getByText(/User selected option 2/)).toBeTruthy();
  });

  it("reports waiting while the ask is still open", () => {
    render(<AskQuestionHistoryCard toolCallState={historyState("calling")} />);
    expect(screen.getByText(/waiting for your answer/i)).toBeTruthy();
  });
});
