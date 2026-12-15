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
      <History />
    </div>
  );
}
