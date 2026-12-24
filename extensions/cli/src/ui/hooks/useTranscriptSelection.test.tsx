import { AppContext, Box, Text, type DOMElement } from "ink";
import { render } from "ink-testing-library";
import React from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { TranscriptGeometry } from "../selection/inkSelection.js";
import type { MouseEvent } from "../utils/mouse.js";

import type { Key } from "./useKeypress.js";
import {
  useTranscriptSelection,
  type TranscriptSelection,
} from "./useTranscriptSelection.js";

const copyText = vi.hoisted(() => vi.fn());
vi.mock("../../utils/clipboardText.js", () => ({ copyText }));

const ROWS = 20;
const VIEWPORT = 4;

interface HarnessState {
  selection: TranscriptSelection;
  inkSelection: { toString(): string };
  scrollTop: number;
}

interface HarnessProps {
  onReady: (state: HarnessState) => void;
  onStatusMessage: (message: string) => void;
  onClick: (row: number, column: number) => void;
  scrollBy: (rows: number) => void;
  initialScroll?: number;
}

function Harness({
  onReady,
  onStatusMessage,
  onClick,
  scrollBy,
  initialScroll = 0,
}: HarnessProps) {
  const app = React.useContext(AppContext);
  const geometryRef = React.useRef<TranscriptGeometry | null>(null);
  const viewportRef = React.useRef<DOMElement>(null);
  const contentRef = React.useRef<DOMElement>(null);
  const [scrollTop, setScrollTop] = React.useState(initialScroll);

  const selection = useTranscriptSelection({
    isActive: true,
    geometry: () => geometryRef.current,
    contentHeight: ROWS,
    scrollTop,
    scrollBy: (rows) => {
      scrollBy(rows);
      setScrollTop((previous) =>
        Math.min(ROWS - VIEWPORT, Math.max(0, previous + rows)),
      );
    },
    onClick,
    onStatusMessage,
  });

  React.useLayoutEffect(() => {
    if (!viewportRef.current || !contentRef.current) return;
    geometryRef.current = {
      content: contentRef.current,
      viewport: viewportRef.current,
    };
  });

  React.useEffect(() => {
    if (!app.selection) return;
    onReady({ selection, inkSelection: app.selection, scrollTop });
  }, [app.selection, onReady, scrollTop, selection]);

  return (
    <Box flexDirection="column" height={VIEWPORT} width={30}>
      <Box
        ref={viewportRef}
        flexDirection="column"
        flexShrink={0}
        height={VIEWPORT}
        overflowY="hidden"
      >
        <Box
          ref={contentRef}
          flexDirection="column"
          flexShrink={0}
          marginTop={-scrollTop}
        >
          {Array.from({ length: ROWS }, (_, index) => (
            <Box key={index} flexShrink={0} paddingX={1}>
              <Text>{`row ${index} alpha beta`}</Text>
            </Box>
          ))}
        </Box>
      </Box>
    </Box>
  );
}

const mouse = (
  name: MouseEvent["name"],
  row: number,
  col: number,
): MouseEvent => ({
  name,
  row,
  col,
  ctrl: false,
  meta: false,
  shift: false,
});

const key = (name: string, modifiers: Partial<Key> = {}): Key => ({
  name,
  shift: false,
  alt: false,
  ctrl: false,
  cmd: false,
  insertable: false,
  sequence: "",
  ...modifiers,
});

async function mount(options: { initialScroll?: number } = {}) {
  let state: HarnessState | undefined;
  const status: string[] = [];
  const clicks: Array<[number, number]> = [];
  const scrolls: number[] = [];
  const instance = render(
    <Harness
      initialScroll={options.initialScroll}
      onStatusMessage={(message) => status.push(message)}
      onClick={(row, column) => clicks.push([row, column])}
      scrollBy={(rows) => scrolls.push(rows)}
      onReady={(next) => {
        state = next;
      }}
    />,
  );
  await new Promise((resolve) => setTimeout(resolve, 40));
  if (!state) throw new Error("the harness never mounted");
  return {
    instance,
    get state() {
      return state as HarnessState;
    },
    status,
    clicks,
    scrolls,
  };
}

beforeEach(() => {
  copyText.mockReset();
  copyText.mockResolvedValue({ channels: ["osc52"] });
  delete process.env.TNT_COPY_ON_SELECT;
});

afterEach(() => {
  delete process.env.TNT_COPY_ON_SELECT;
});

describe("transcript selection", () => {
  it("selects the rows a press-drag-release crosses and copies them", async () => {
    const harness = await mount();
    try {
      harness.state.selection.handleMouse(mouse("left-press", 1, 2));
      harness.state.selection.handleMouse(mouse("left-drag", 2, 4));
      harness.state.selection.handleMouse(mouse("left-drag", 3, 8));
      harness.state.selection.handleMouse(mouse("left-release", 3, 8));
      await new Promise((resolve) => setTimeout(resolve, 20));

      expect(harness.state.inkSelection.toString()).toContain("row 1 alpha");
      expect(harness.state.selection.rows).toEqual({ start: 0, end: 2 });
      expect(copyText).toHaveBeenCalledTimes(1);
      expect(copyText.mock.calls[0]![0]).toBe(
        "row 0 alpha beta\nrow 1 alpha beta\nrow 2",
      );
      expect(harness.status).toEqual(["copied 3 lines"]);
      expect(harness.clicks).toEqual([]);
    } finally {
      harness.instance.unmount();
    }
  });

  it("keeps a press that never moved as a click", async () => {
    const harness = await mount();
    try {
      harness.state.selection.handleMouse(mouse("left-press", 2, 3));
      harness.state.selection.handleMouse(mouse("left-release", 2, 3));
      await new Promise((resolve) => setTimeout(resolve, 20));

      // Click regions take 1-based terminal coordinates.
      expect(harness.clicks).toEqual([[2, 3]]);
      expect(copyText).not.toHaveBeenCalled();
      expect(harness.state.selection.rows).toBeNull();
    } finally {
      harness.instance.unmount();
    }
  });

  it("clears an existing highlight when the next press is a plain click", async () => {
    const harness = await mount();
    try {
      harness.state.selection.handleMouse(mouse("left-press", 1, 2));
      harness.state.selection.handleMouse(mouse("left-drag", 2, 4));
      harness.state.selection.handleMouse(mouse("left-release", 2, 4));
      await new Promise((resolve) => setTimeout(resolve, 20));
      expect(harness.state.selection.rows).not.toBeNull();

      harness.state.selection.handleMouse(mouse("left-press", 3, 3));
      await new Promise((resolve) => setTimeout(resolve, 20));
      expect(harness.state.selection.rows).toBeNull();
      expect(harness.state.inkSelection.toString()).toBe("");

      harness.state.selection.handleMouse(mouse("left-release", 3, 3));
      await new Promise((resolve) => setTimeout(resolve, 20));
      expect(harness.clicks).toEqual([[3, 3]]);
    } finally {
      harness.instance.unmount();
    }
  });

  it("clears the highlight after an explicit copy", async () => {
    const harness = await mount();
    try {
      harness.state.selection.handleMouse(mouse("left-press", 1, 2));
      harness.state.selection.handleMouse(mouse("left-drag", 2, 4));
      harness.state.selection.handleMouse(mouse("left-release", 2, 4));
      await new Promise((resolve) => setTimeout(resolve, 20));
      copyText.mockClear();

      expect(
        harness.state.selection.handleKeypress(
          key("c", { ctrl: true, shift: true }),
        ),
      ).toBe(true);
      await new Promise((resolve) => setTimeout(resolve, 20));
      expect(copyText).toHaveBeenCalledTimes(1);
      expect(harness.state.selection.rows).toBeNull();
    } finally {
      harness.instance.unmount();
    }
  });

  it("leaves the clipboard alone when copy-on-select is off", async () => {
    process.env.TNT_COPY_ON_SELECT = "0";
    const harness = await mount();
    try {
      harness.state.selection.handleMouse(mouse("left-press", 1, 2));
      harness.state.selection.handleMouse(mouse("left-drag", 2, 4));
      harness.state.selection.handleMouse(mouse("left-release", 2, 4));
      await new Promise((resolve) => setTimeout(resolve, 20));

      expect(copyText).not.toHaveBeenCalled();
      expect(harness.state.selection.rows).not.toBeNull();
    } finally {
      harness.instance.unmount();
    }
  });

  it("scrolls while the drag rests past the last row", async () => {
    const harness = await mount();
    try {
      harness.state.selection.handleMouse(mouse("left-press", 1, 2));
      harness.state.selection.handleMouse(mouse("left-drag", 2, 4));
      // Below the four-row viewport: the view has to follow the pointer.
      harness.state.selection.handleMouse(mouse("left-drag", 9, 4));
      await new Promise((resolve) => setTimeout(resolve, 220));

      expect(harness.scrolls.length).toBeGreaterThan(0);
      expect(harness.scrolls[0]).toBe(1);
      expect(harness.state.scrollTop).toBeGreaterThan(0);

      harness.state.selection.handleMouse(mouse("left-release", 9, 4));
      await new Promise((resolve) => setTimeout(resolve, 20));
      const scrolled = harness.scrolls.length;
      await new Promise((resolve) => setTimeout(resolve, 160));
      expect(harness.scrolls.length).toBe(scrolled);
    } finally {
      harness.instance.unmount();
    }
  });

  it("extends a drawn range from the keyboard and clears it with escape", async () => {
    const harness = await mount();
    try {
      // Shift+arrows need a range to extend; the drag provides it.
      expect(
        harness.state.selection.handleKeypress(key("up", { shift: true })),
      ).toBe(false);

      harness.state.selection.handleMouse(mouse("left-press", 2, 2));
      harness.state.selection.handleMouse(mouse("left-drag", 2, 6));
      harness.state.selection.handleMouse(mouse("left-release", 2, 6));
      await new Promise((resolve) => setTimeout(resolve, 20));
      expect(harness.state.selection.rows).toEqual({ start: 1, end: 1 });

      expect(
        harness.state.selection.handleKeypress(key("up", { shift: true })),
      ).toBe(true);
      await new Promise((resolve) => setTimeout(resolve, 20));
      expect(harness.state.inkSelection.toString()).not.toBe("");
      expect(harness.state.selection.rows).toEqual({ start: 0, end: 1 });

      expect(harness.state.selection.handleKeypress(key("escape"))).toBe(true);
      await new Promise((resolve) => setTimeout(resolve, 20));
      expect(harness.state.selection.rows).toBeNull();
      expect(harness.state.inkSelection.toString()).toBe("");
      // With nothing selected, escape belongs to the rest of the app.
      expect(harness.state.selection.handleKeypress(key("escape"))).toBe(false);
    } finally {
      harness.instance.unmount();
    }
  });

  it("leaves shift+arrows alone until a range exists", async () => {
    const harness = await mount();
    try {
      const { selection } = harness.state;
      expect(selection.handleKeypress(key("end", { shift: true }))).toBe(false);
      expect(selection.handleKeypress(key("home", { shift: true }))).toBe(
        false,
      );
    } finally {
      harness.instance.unmount();
    }
  });

  it("gives the keyboard back as soon as the composer is typed into", async () => {
    const harness = await mount();
    try {
      harness.state.selection.handleMouse(mouse("left-press", 1, 2));
      harness.state.selection.handleMouse(mouse("left-drag", 3, 6));
      harness.state.selection.handleMouse(mouse("left-release", 3, 6));
      await new Promise((resolve) => setTimeout(resolve, 20));
      expect(harness.state.selection.rows).not.toBeNull();

      const typed = key("a", { insertable: true, sequence: "a" });
      expect(harness.state.selection.handleKeypress(typed)).toBe(false);
      await new Promise((resolve) => setTimeout(resolve, 20));
      expect(harness.state.selection.rows).toBeNull();
      // With the range gone, Shift+arrows belong to the input again.
      expect(
        harness.state.selection.handleKeypress(key("left", { shift: true })),
      ).toBe(false);
    } finally {
      harness.instance.unmount();
    }
  });

  it("copies on ctrl+shift+c", async () => {
    const harness = await mount();
    try {
      harness.state.selection.handleMouse(mouse("left-press", 1, 2));
      harness.state.selection.handleMouse(mouse("left-drag", 3, 6));
      harness.state.selection.handleMouse(mouse("left-release", 3, 6));
      copyText.mockClear();

      expect(
        harness.state.selection.handleKeypress(
          key("c", { ctrl: true, shift: true }),
        ),
      ).toBe(true);
      await new Promise((resolve) => setTimeout(resolve, 20));
      expect(copyText).toHaveBeenCalledTimes(1);
    } finally {
      harness.instance.unmount();
    }
  });

  it("selects the whole transcript", async () => {
    const harness = await mount();
    try {
      harness.state.selection.selectAll();
      await new Promise((resolve) => setTimeout(resolve, 20));
      expect(harness.state.selection.rows).toEqual({ start: 0, end: ROWS - 1 });
      const text = harness.state.inkSelection.toString();
      expect(text).toContain("row 0 alpha beta");
      expect(text).toContain(`row ${ROWS - 1} alpha beta`);
    } finally {
      harness.instance.unmount();
    }
  });

  it("reports the rows it covers so the transcript can keep them mounted", async () => {
    const harness = await mount({ initialScroll: 6 });
    try {
      harness.state.selection.handleMouse(mouse("left-press", 1, 2));
      harness.state.selection.handleMouse(mouse("left-drag", 3, 6));
      harness.state.selection.handleMouse(mouse("left-release", 3, 6));
      await new Promise((resolve) => setTimeout(resolve, 20));
      // Screen rows 1..3 at scrollTop 6 are conversation rows 6..8.
      expect(harness.state.selection.rows).toEqual({ start: 6, end: 8 });
    } finally {
      harness.instance.unmount();
    }
  });
});
