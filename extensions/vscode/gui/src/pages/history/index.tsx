import { useNavigate } from "react-router-dom";
import { History } from "../../components/History";
import { PageHeader } from "../../components/PageHeader";
import { useTranslation } from "../../i18n";
import { getFontSize } from "../../util";

export default function HistoryPage() {
  const { t } = useTranslation();
  const navigate = useNavigate();

  return (
    <div
      className="flex flex-1 flex-col overflow-auto"
      style={{ fontSize: getFontSize() }}
    >
      <PageHeader
        showBorder
        onTitleClick={() => navigate("/")}
        title={t("history.pageTitle")}
      />
      <button
        onClick={() => navigate("/automation")}
        style={{
          alignSelf: "flex-start",
          margin: "8px 16px 0",
          background: "transparent",
          border: "1px solid var(--vscode-panel-border, #4444)",
          borderRadius: 4,
          padding: "4px 10px",
          cursor: "pointer",
          color: "inherit",
        }}
      >
        ⏰ Automation (scheduled tasks)
      </button>
      <History />
    </div>
  );
}
