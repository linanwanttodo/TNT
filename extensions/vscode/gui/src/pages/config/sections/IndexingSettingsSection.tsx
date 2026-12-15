import {
  SharedConfigSchema,
  modifyAnyConfigWithSharedConfig,
} from "core/config/sharedConfig";
import { useContext } from "react";
import Alert from "../../../components/gui/Alert";
import { IdeMessengerContext } from "../../../context/IdeMessenger";
import { useTranslation } from "../../../i18n";
import { useAppDispatch, useAppSelector } from "../../../redux/hooks";
import { updateConfig } from "../../../redux/slices/configSlice";
import { ConfigHeader } from "../components/ConfigHeader";
import { UserSetting } from "../components/UserSetting";
import IndexingProgress from "../features/indexing";
import { DocsSection } from "./DocsSection";

function CodebaseSubSection() {
  const { t } = useTranslation();
  const config = useAppSelector((state) => state.config.config);

  return (
    <div>
      <div className="mb-4 flex items-center justify-between">
        <h3 className="mb-0 text-sm font-semibold">{t("indexing.codebase")}</h3>
      </div>

      <div className="agent-settings-group">
        <div className="py-2">
          {config.disableIndexing ? (
            <div className="p-1">
              <p className="text-center font-semibold">
                {t("indexing.disabled")}
              </p>
            </div>
          ) : (
            <IndexingProgress />
          )}
        </div>
      </div>
    </div>
  );
}

function EnableIndexingSetting() {
  const { t } = useTranslation();
  const dispatch = useAppDispatch();
  const ideMessenger = useContext(IdeMessengerContext);
  const config = useAppSelector((state) => state.config.config);

  function handleUpdate(sharedConfig: SharedConfigSchema) {
    const updatedConfig = modifyAnyConfigWithSharedConfig(config, sharedConfig);
    dispatch(updateConfig(updatedConfig));
    ideMessenger.post("config/updateSharedConfig", sharedConfig);
  }

  const disableIndexing = config.disableIndexing ?? false;
  const disableIndexingToggle = false;

  return (
    <div className="flex flex-col gap-4">
      <UserSetting
        title={t("indexing.enable")}
        type="toggle"
        description={
          <div className="text-foreground">{t("indexing.enableDesc")}</div>
        }
        value={!disableIndexing}
        disabled={disableIndexingToggle}
        onChange={(value) => handleUpdate({ disableIndexing: !value })}
      />
    </div>
  );
}

export function IndexingSettingsSection() {
  const { t } = useTranslation();
  const config = useAppSelector((state) => state.config.config);
  const disableIndexing = config.disableIndexing ?? false;

  return (
    <div className="agent-settings-page">
      <ConfigHeader title={t("indexing.title")} />

      <Alert type="warning" className="mb-6">
        <div>
          <div className="-mt-0.5 text-sm font-medium">
            {t("indexing.deprecated")}
          </div>
          <div className="mt-1 text-xs">
            {t("indexing.learnHow", {
              link: t("indexing.learnLink"),
            })}
          </div>
        </div>
      </Alert>

      <div className="agent-settings-group mb-8">
        <EnableIndexingSetting />
      </div>

      {!disableIndexing && (
        <div className="space-y-8">
          <CodebaseSubSection />
          <DocsSection />
        </div>
      )}
    </div>
  );
}
