/**
 * Geometry for the model selector popover. Pure so the anchoring rules can be
 * tested without a DOM: the panel opens below the trigger when there is room,
 * flips above when the bottom edge would clip, clamps horizontally to the
 * viewport, and reports the height it may occupy so long lists scroll inside
 * the panel instead of pushing past the window edge.
 */

export interface PopoverAnchor {
  left: number;
  top: number;
  right: number;
  bottom: number;
  width: number;
  height: number;
}

export interface PopoverSize {
  width: number;
  height: number;
}

export interface PopoverPosition {
  left: number;
  top: number;
  width: number;
  maxHeight: number;
  placement: "above" | "below";
}

export const POPOVER_GAP = 6;
export const POPOVER_MARGIN = 8;

function clamp(value: number, min: number, max: number): number {
  if (max < min) {
    return min;
  }
  return Math.min(Math.max(value, min), max);
}

export function computePopoverPosition(options: {
  anchor: PopoverAnchor;
  panel: PopoverSize;
  viewport: PopoverSize;
  gap?: number;
  margin?: number;
}): PopoverPosition {
  const gap = options.gap ?? POPOVER_GAP;
  const margin = options.margin ?? POPOVER_MARGIN;
  const { anchor, panel, viewport } = options;

  const width = Math.max(0, Math.min(panel.width, viewport.width - margin * 2));
  const left = clamp(
    anchor.left,
    margin,
    Math.max(margin, viewport.width - width - margin),
  );

  const spaceBelow = viewport.height - anchor.bottom - gap - margin;
  const spaceAbove = anchor.top - gap - margin;
  const placement: "above" | "below" =
    spaceBelow >= panel.height || spaceBelow >= spaceAbove ? "below" : "above";
  const available = Math.max(
    0,
    placement === "below" ? spaceBelow : spaceAbove,
  );
  const maxHeight = available;
  const height = Math.min(panel.height, maxHeight);
  const top =
    placement === "below"
      ? anchor.bottom + gap
      : Math.max(margin, anchor.top - gap - height);

  return { left, top, width, maxHeight, placement };
}
