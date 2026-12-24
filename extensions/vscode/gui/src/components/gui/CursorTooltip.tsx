import { cloneElement, CSSProperties, ReactElement, useId } from "react";
import ReactDOM from "react-dom";
import { ITooltip, Tooltip } from "react-tooltip";

export const CURSOR_TOOLTIP_CLASS = "agent-cursor-tooltip";
export const CursorTooltipStyles: CSSProperties = {
  fontSize: 11,
  lineHeight: "16px",
  backgroundColor: "var(--tnt-bg-elevated, #202020)",
  borderRadius: 6,
  color: "var(--tnt-text-primary, #e5e5e5)",
  padding: "4px 8px",
  zIndex: 1000,
  maxWidth: "80vw",
  textAlign: "center",
  boxShadow: "var(--tnt-shadow-popup)",
  pointerEvents: "none",
};

/**
 * Cursor-style tooltip for composer controls: compact dark elevated pill with
 * a subtle border instead of the host theme's grey outlined tooltip.
 */
export function CursorToolTip({
  children,
  content,
  ...props
}: Omit<ITooltip, "id" | "children" | "content"> & {
  content: ITooltip["children"];
  children: ReactElement;
}) {
  const tooltipId = useId();
  const combinedStyles = {
    ...CursorTooltipStyles,
    ...props.style,
  };
  const tooltipPortalDiv = document.getElementById("tooltip-portal-div");
  const childrenWithTooltipId = cloneElement(children, {
    "data-tooltip-id": tooltipId,
  });

  return (
    <>
      {childrenWithTooltipId}
      {tooltipPortalDiv &&
        ReactDOM.createPortal(
          <Tooltip
            {...props}
            id={tooltipId}
            className={CURSOR_TOOLTIP_CLASS}
            noArrow
            style={combinedStyles}
            opacity={1}
            delayShow={150}
          >
            {content}
          </Tooltip>,
          tooltipPortalDiv,
        )}
    </>
  );
}
