import { useDispatch } from "react-redux";
import AddDocsDialog from "../../../components/dialogs/AddDocsDialog";
import { setDialogMessage, setShowDialog } from "../../../redux/slices/uiSlice";
import { useTranslation } from "../../../i18n";
import { ConfigHeader } from "../components/ConfigHeader";
import DocsIndexingStatuses from "./docs/DocsSection";

export function DocsSection() {
  const { t } = useTranslation();
  const dispatch = useDispatch();

  function handleAddDocs() {
    dispatch(setShowDialog(true));
    dispatch(setDialogMessage(<AddDocsDialog />));
  }

  return (
    <div>
      <ConfigHeader
        title={t("docs.title")}
        onAddClick={handleAddDocs}
        addButtonTooltip={t("docs.add")}
        variant="sm"
      />

      <div className="agent-settings-group">
        <div className="py-2">
          <DocsIndexingStatuses />
        </div>
      </div>
    </div>
  );
}
