import { useEffect, useState } from "react";
import { getLocalStorage, setLocalStorage } from "../../util/localStorage";

export type WorkflowDirection = "vertical" | "horizontal";

/**
 * Timeline direction preference, persisted under the unified-settings key
 * name `ui.workflowDirection` in GUI local storage (the settings page is
 * on another branch and not wired to this yet; the panel toggle is the
 * current entry point). Default horizontal, matching the reference panel.
 */
export function getWorkflowDirection(): WorkflowDirection {
  return getLocalStorage("ui.workflowDirection") === "vertical"
    ? "vertical"
    : "horizontal";
}

export function setWorkflowDirection(direction: WorkflowDirection): void {
  setLocalStorage("ui.workflowDirection", direction);
}

export function useWorkflowDirection(): [
  WorkflowDirection,
  (direction: WorkflowDirection) => void,
] {
  const [direction, setDirection] =
    useState<WorkflowDirection>(getWorkflowDirection);

  useEffect(() => {
    const listener = (event: Event) => {
      const detail = (event as CustomEvent).detail;
      if (detail?.key === "ui.workflowDirection") {
        setDirection(detail.value === "vertical" ? "vertical" : "horizontal");
      }
    };
    window.addEventListener("localStorageChange", listener);
    return () => window.removeEventListener("localStorageChange", listener);
  }, []);

  return [
    direction,
    (next) => {
      setDirection(next);
      setWorkflowDirection(next);
    },
  ];
}
