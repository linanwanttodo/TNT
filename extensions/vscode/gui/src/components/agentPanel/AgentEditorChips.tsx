import { Squares2X2Icon } from "@heroicons/react/24/outline";
import { useTranslation } from "../../i18n";
import { useAppDispatch, useAppSelector } from "../../redux/hooks";
import { setWorkflowPanelOpen } from "../../redux/slices/workflowSlice";
import { ModeSelect } from "../ModeSelect";

export function AgentEditorChips() {
  const { t } = useTranslation();
  const dispatch = useAppDispatch();
  const workflowOpen = useAppSelector((state) => state.workflow.panelOpen);
  return (
    <div className="agent-editor-chips">
      <ModeSelect />
      <button
        type="button"
        className="agent-editor-chip"
        data-active={workflowOpen}
        onClick={() => dispatch(setWorkflowPanelOpen(!workflowOpen))}
      >
        <Squares2X2Icon className="h-3.5 w-3.5" aria-hidden="true" />
        <span>{t("agentPanel.chip.multitask")}</span>
      </button>
    </div>
  );
}
