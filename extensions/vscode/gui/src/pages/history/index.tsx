import { useContext } from "react";
import { useNavigate } from "react-router-dom";
import { History } from "../../components/History";
import { IdeMessengerContext } from "../../context/IdeMessenger";
import { PageHeader } from "../../components/PageHeader";
import { useTranslation } from "../../i18n";
import { getFontSize } from "../../util";
import { ROUTES } from "../../util/navigation";

export default function HistoryPage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const ideMessenger = useContext(IdeMessengerContext);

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
      <div className="flex items-center justify-between gap-2 px-3 pt-2">
        <button
          type="button"
          className="border-command-border cursor-pointer rounded-md border border-solid bg-transparent px-3 py-1 text-inherit hover:brightness-125"
          onClick={() => ideMessenger.post("scheduled/openEditor", undefined)}
        >
          {t("scheduled.openFromHistory")}
        </button>
        <button
          type="button"
          className="border-command-border cursor-pointer rounded-md border border-solid bg-transparent px-3 py-1 text-inherit hover:brightness-125"
          onClick={() => navigate(ROUTES.MEETING)}
        >
          {t("tabs.meeting")}
        </button>
      </div>
      <History />
    </div>
  );
}
