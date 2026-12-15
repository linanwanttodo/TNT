import { ArrowPathIcon, PuzzlePieceIcon } from "@heroicons/react/24/outline";
import { useContext, useEffect, useState } from "react";
import { Button, EmptyState } from "../../../components/ui";
import { IdeMessengerContext } from "../../../context/IdeMessenger";
import { useTranslation } from "../../../i18n";
import { useAppSelector } from "../../../redux/hooks";
import { ConfigHeader } from "../components/ConfigHeader";

interface InstalledPlugin {
  id: string;
  name: string;
  version?: string;
  description?: string;
  enabled: boolean;
}

export function PluginsSection() {
  const { t } = useTranslation();
  const ideMessenger = useContext(IdeMessengerContext);
  const config = useAppSelector((store) => store.config.config);
  const [plugins, setPlugins] = useState<InstalledPlugin[]>([]);
  const [error, setError] = useState<string | undefined>();
  const [loading, setLoading] = useState(true);

  async function loadPlugins() {
    setLoading(true);
    try {
      const response = await ideMessenger.request("plugins/list", undefined);
      if (response.status === "error") {
        throw new Error(response.error);
      }
      setPlugins(response.content.plugins);
      setError(response.content.error);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    void loadPlugins();
  }, [config.slashCommands?.length]);

  return (
    <div className="agent-settings-page">
      <ConfigHeader
        title={t("plugins.title")}
        subtext={t("plugins.subtitle")}
        className="mb-2"
      />
      <div className="mb-3 flex items-center justify-between">
        <span className="agent-settings-hint">
          {t("plugins.installed", { count: plugins.length })}
          {plugins.length > 0
            ? t("plugins.enabledCount", {
                count: plugins.filter((plugin) => plugin.enabled).length,
              })
            : ""}
        </span>
        <Button
          variant="ghost"
          size="sm"
          className="text-description-muted hover:enabled:text-foreground h-6 gap-1 px-1.5"
          disabled={loading}
          onClick={() => void loadPlugins()}
        >
          <ArrowPathIcon className="h-3.5 w-3.5" />
          {t("plugins.refresh")}
        </Button>
      </div>

      {error && (
        <div className="agent-settings-group mb-3">
          <EmptyState message={t("plugins.readError", { error })} />
        </div>
      )}

      {plugins.length > 0 ? (
        <div className="agent-settings-group">
          {plugins.map((plugin) => (
            <div className="agent-settings-row" key={plugin.id}>
              <div className="flex min-w-0 items-center gap-3">
                <PuzzlePieceIcon className="text-description h-4 w-4 flex-shrink-0" />
                <div className="min-w-0">
                  <div className="flex items-baseline gap-2">
                    <span className="truncate text-sm">{plugin.name}</span>
                    {plugin.version && (
                      <span className="text-description-muted text-xs">
                        {plugin.version}
                      </span>
                    )}
                  </div>
                  <div className="text-description-muted truncate text-xs">
                    {plugin.description || plugin.id}
                  </div>
                </div>
              </div>
              <span
                className="agent-plugin-state"
                data-enabled={plugin.enabled}
              >
                {plugin.enabled ? t("plugins.enabled") : t("plugins.disabled")}
              </span>
            </div>
          ))}
        </div>
      ) : (
        !loading &&
        !error && (
          <div className="agent-settings-group">
            <EmptyState message={t("plugins.empty")} />
          </div>
        )
      )}
    </div>
  );
}
