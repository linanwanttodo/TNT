import {
  SharedConfigSchema,
  modifyAnyConfigWithSharedConfig,
} from "core/config/sharedConfig";
import { useContext, useEffect, useState } from "react";
import { useFontSize } from "../../../components/ui";
import { IdeMessengerContext } from "../../../context/IdeMessenger";
import { useTranslation } from "../../../i18n";
import { useAppDispatch, useAppSelector } from "../../../redux/hooks";
import { updateConfig } from "../../../redux/slices/configSlice";
import { setLocalStorage } from "../../../util/localStorage";
import { UserSetting } from "../components/UserSetting";

export function UserSettingsSection() {
  const { t } = useTranslation();
  const dispatch = useAppDispatch();
  const ideMessenger = useContext(IdeMessengerContext);
  const config = useAppSelector((state) => state.config.config);

  const [showExperimental, setShowExperimental] = useState(false);

  function handleUpdate(sharedConfig: SharedConfigSchema) {
    // Optimistic update
    const updatedConfig = modifyAnyConfigWithSharedConfig(config, sharedConfig);
    dispatch(updateConfig(updatedConfig));
    // IMPORTANT no need for model role updates (separate logic for selected model roles)
    // simply because this function won't be used to update model roles

    // Actual update to core which propagates back with config update event
    ideMessenger.post("config/updateSharedConfig", sharedConfig);
  }

  // Disable autocomplete
  const disableAutocompleteInFiles = (
    config.tabAutocompleteOptions?.disableInFiles ?? []
  ).join(", ");
  const [formDisableAutocomplete, setFormDisableAutocomplete] = useState(
    disableAutocompleteInFiles,
  );

  useEffect(() => {
    // Necessary so that reformatted/trimmed values don't cause dirty state
    setFormDisableAutocomplete(disableAutocompleteInFiles);
  }, [disableAutocompleteInFiles]);

  const continueAfterToolRejection =
    config.ui?.continueAfterToolRejection ?? false;
  const codeWrap = config.ui?.codeWrap ?? false;
  const displayRawMarkdown = config.ui?.displayRawMarkdown ?? false;
  const disableSessionTitles = config.disableSessionTitles ?? false;
  const useCurrentFileAsContext =
    config.experimental?.useCurrentFileAsContext ?? false;
  const enableExperimentalTools =
    config.experimental?.enableExperimentalTools ?? false;
  const codeMode = config.experimental?.codeMode ?? false;
  const onlyUseSystemMessageTools =
    config.experimental?.onlyUseSystemMessageTools ?? false;
  const codebaseToolCallingOnly =
    config.experimental?.codebaseToolCallingOnly ?? false;

  const useAutocompleteMultilineCompletions =
    config.tabAutocompleteOptions?.multilineCompletions ?? "auto";
  const modelTimeout = config.tabAutocompleteOptions?.modelTimeout ?? 150;
  const debounceDelay = config.tabAutocompleteOptions?.debounceDelay ?? 250;
  const fontSize = useFontSize();

  const cancelChangeDisableAutocomplete = () => {
    setFormDisableAutocomplete(disableAutocompleteInFiles);
  };
  const handleDisableAutocompleteSubmit = () => {
    handleUpdate({
      disableAutocompleteInFiles: formDisableAutocomplete
        .split(",")
        .map((val) => val.trim())
        .filter((val) => !!val),
    });
  };

  return (
    <div className="agent-settings-page">
      <h1 className="agent-settings-page-title">{t("general.title")}</h1>
      <div className="space-y-6">
        {/* Chat Interface Settings */}
        <div>
          <h2 className="agent-settings-heading">{t("general.chat")}</h2>
          <div className="agent-settings-group">
            <UserSetting
              type="toggle"
              title={t("general.wrapCode")}
              description={t("general.wrapCodeDesc")}
              value={codeWrap}
              onChange={(value) => handleUpdate({ codeWrap: value })}
            />
            <UserSetting
              type="toggle"
              title={t("general.sessionTitles")}
              description={t("general.sessionTitlesDesc")}
              value={!disableSessionTitles}
              onChange={(value) =>
                handleUpdate({ disableSessionTitles: !value })
              }
            />
            <UserSetting
              type="toggle"
              title={t("general.formatMarkdown")}
              description={t("general.formatMarkdownDesc")}
              value={!displayRawMarkdown}
              onChange={(value) => handleUpdate({ displayRawMarkdown: !value })}
            />
          </div>
        </div>

        {/* Appearance Settings */}
        <div>
          <h2 className="agent-settings-heading">{t("general.appearance")}</h2>
          <div className="agent-settings-group">
            <UserSetting
              type="number"
              title={t("general.fontSize")}
              description={t("general.fontSizeDesc")}
              value={fontSize}
              onChange={(val) => {
                setLocalStorage("fontSize", val);
                handleUpdate({ fontSize: val });
              }}
              min={7}
              max={50}
            />
          </div>
        </div>

        {/* Autocomplete Settings */}
        <div>
          <h2 className="agent-settings-heading">
            {t("general.autocomplete")}
          </h2>
          <div className="agent-settings-group">
            <UserSetting
              type="select"
              title={t("general.multiline")}
              description={t("general.multilineDesc")}
              value={useAutocompleteMultilineCompletions}
              onChange={(value) =>
                handleUpdate({
                  useAutocompleteMultilineCompletions: value as
                    "auto" | "always" | "never",
                })
              }
              options={[
                { label: t("general.auto"), value: "auto" },
                { label: t("general.always"), value: "always" },
                { label: t("general.never"), value: "never" },
              ]}
            />
            <UserSetting
              type="number"
              title={t("general.timeout")}
              description={t("general.timeoutDesc")}
              value={modelTimeout}
              onChange={(val) => handleUpdate({ modelTimeout: val })}
              min={100}
              max={5000}
            />
            <UserSetting
              type="number"
              title={t("general.debounce")}
              description={t("general.debounceDesc")}
              value={debounceDelay}
              onChange={(val) => handleUpdate({ debounceDelay: val })}
              min={0}
              max={2500}
            />
            <UserSetting
              type="input"
              title={t("general.disableInFiles")}
              description={t("general.disableInFilesDesc")}
              placeholder="**/*.(txt,md)"
              value={formDisableAutocomplete}
              onChange={setFormDisableAutocomplete}
              onSubmit={handleDisableAutocompleteSubmit}
              onCancel={cancelChangeDisableAutocomplete}
              isDirty={formDisableAutocomplete !== disableAutocompleteInFiles}
              isValid={formDisableAutocomplete.trim() !== ""}
            />
          </div>
        </div>

        {/* Experimental Settings */}
        <div>
          <h2 className="agent-settings-heading">
            {t("general.experimental")}
          </h2>
          <div className="agent-settings-group">
            <div className="agent-settings-row">
              <div className="agent-settings-text">
                <span className="agent-settings-title">
                  {t("general.showExperimental")}
                </span>
                <span className="agent-settings-desc">
                  {t("general.showExperimentalDesc")}
                </span>
              </div>
              <div className="agent-settings-control">
                <button
                  type="button"
                  className="agent-switch"
                  data-on={showExperimental}
                  aria-label={t("general.showExperimental")}
                  onClick={() => setShowExperimental(!showExperimental)}
                />
              </div>
            </div>
            {showExperimental && (
              <div className="agent-settings-group my-2">
                <UserSetting
                  type="toggle"
                  title={t("general.currentFileDefault")}
                  description={t("general.currentFileDefaultDesc")}
                  value={useCurrentFileAsContext}
                  onChange={(value) =>
                    handleUpdate({ useCurrentFileAsContext: value })
                  }
                />
                <UserSetting
                  type="toggle"
                  title={t("general.experimentalTools")}
                  description={t("general.experimentalToolsDesc")}
                  value={enableExperimentalTools}
                  onChange={(value) =>
                    handleUpdate({ enableExperimentalTools: value })
                  }
                />
                <UserSetting
                  type="toggle"
                  title={t("general.codeMode")}
                  description={t("general.codeModeDesc")}
                  value={codeMode}
                  onChange={(value) => handleUpdate({ codeMode: value })}
                />
                <UserSetting
                  type="toggle"
                  title={t("general.systemToolsOnly")}
                  description={t("general.systemToolsOnlyDesc")}
                  value={onlyUseSystemMessageTools}
                  onChange={(value) =>
                    handleUpdate({ onlyUseSystemMessageTools: value })
                  }
                />
                <UserSetting
                  type="toggle"
                  title={t("general.codebaseToolOnly")}
                  description={t("general.codebaseToolOnlyDesc")}
                  value={codebaseToolCallingOnly}
                  onChange={(value) =>
                    handleUpdate({ codebaseToolCallingOnly: value })
                  }
                />
                <UserSetting
                  type="toggle"
                  title={t("general.streamAfterReject")}
                  description={t("general.streamAfterRejectDesc")}
                  value={continueAfterToolRejection}
                  onChange={(value) =>
                    handleUpdate({ continueAfterToolRejection: value })
                  }
                />
              </div>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}
