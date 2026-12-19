import { ArrowLeftIcon, PuzzlePieceIcon } from "@heroicons/react/24/outline";
import type { PluginDetailView } from "core/protocol/coreWebview";
import { Button } from "../../../components/ui";
import { useTranslation } from "../../../i18n";
import { ManageSwitch } from "./ManageControls";

/**
 * One plugin's detail page: provenance, capability list (real names from
 * the installed tree, declared kinds only before install), the
 * file-based token estimate when measurable, dependency trust
 * disclosure, and install / enable / uninstall actions.
 */
export function PluginDetail({
  detail,
  busy,
  onBack,
  onInstall,
  onToggle,
  onUninstall,
}: {
  detail: PluginDetailView;
  busy: boolean;
  onBack: () => void;
  onInstall: () => void;
  onToggle: (enabled: boolean) => void;
  onUninstall: () => void;
}) {
  const { t } = useTranslation();
  const names = detail.componentNames;
  const groups: { label: string; values: string[] }[] = names
    ? [
        { label: t("plugins.capSkills"), values: names.skills },
        { label: t("plugins.capAgents"), values: names.agents },
        { label: t("plugins.capHooks"), values: names.hooks },
        { label: t("plugins.capMcp"), values: names.mcpServers },
        { label: t("plugins.capCommands"), values: names.commands },
      ].filter((group) => group.values.length > 0)
    : [];
  const rows: { label: string; value: string }[] = [
    { label: t("plugins.fieldId"), value: detail.id },
    ...(detail.version
      ? [{ label: t("plugins.fieldVersion"), value: detail.version }]
      : []),
    ...(detail.marketplace
      ? [
          {
            label: t("plugins.fieldMarketplace"),
            value: detail.marketplace,
          },
        ]
      : []),
    ...(detail.source
      ? [{ label: t("plugins.fieldSource"), value: detail.source }]
      : []),
    ...(detail.author
      ? [{ label: t("plugins.fieldAuthor"), value: detail.author }]
      : []),
    ...(detail.category
      ? [{ label: t("plugins.fieldCategory"), value: detail.category }]
      : []),
    ...(detail.tags?.length
      ? [{ label: t("plugins.fieldTags"), value: detail.tags.join(", ") }]
      : []),
    ...(detail.installs !== undefined
      ? [
          {
            label: t("plugins.installedBadge"),
            value: t("plugins.installs", { count: detail.installs }),
          },
        ]
      : []),
    ...(detail.dependencySources.length
      ? [
          {
            label: t("plugins.fieldDependencies"),
            value: detail.dependencySources.join("\n"),
          },
        ]
      : detail.dependencies.length
        ? [
            {
              label: t("plugins.fieldDependencies"),
              value: detail.dependencies.join(", "),
            },
          ]
        : []),
  ];
  return (
    <div>
      <Button
        variant="ghost"
        size="sm"
        className="text-description-muted hover:enabled:text-foreground mb-2 h-6 gap-1 px-1.5"
        onClick={onBack}
      >
        <ArrowLeftIcon className="h-3.5 w-3.5" />
        {t("plugins.back")}
      </Button>
      <div className="agent-settings-group">
        <div className="agent-settings-row">
          <div className="flex min-w-0 items-center gap-3">
            <PuzzlePieceIcon className="text-description h-5 w-5 flex-shrink-0" />
            <div className="min-w-0">
              <div className="flex flex-wrap items-baseline gap-2">
                <span className="text-base">{detail.name}</span>
                {detail.version && (
                  <span className="text-description-muted text-xs">
                    {detail.version}
                  </span>
                )}
                {detail.installed && (
                  <span
                    className="agent-plugin-state"
                    data-enabled={detail.enabled}
                  >
                    {detail.enabled
                      ? t("plugins.enabled")
                      : t("plugins.disabled")}
                  </span>
                )}
              </div>
              {detail.description && (
                <div className="text-description-muted text-xs">
                  {detail.description}
                </div>
              )}
            </div>
          </div>
          <div className="flex flex-shrink-0 items-center gap-2">
            {detail.installed ? (
              <>
                <ManageSwitch
                  enabled={!!detail.enabled}
                  disabled={busy}
                  label={t(
                    detail.enabled
                      ? "plugins.disableLabel"
                      : "plugins.enableLabel",
                    { name: detail.name },
                  )}
                  onChange={onToggle}
                />
                <Button
                  variant="outline"
                  size="sm"
                  disabled={busy}
                  onClick={onUninstall}
                >
                  {t("plugins.uninstall")}
                </Button>
              </>
            ) : (
              <Button
                variant="primary"
                size="sm"
                disabled={busy}
                onClick={onInstall}
              >
                {busy ? t("manage.working") : t("plugins.install")}
              </Button>
            )}
          </div>
        </div>
        <div className="py-2">
          <dl className="agent-manage-confirm-rows">
            {rows.map((row) => (
              <div className="agent-manage-confirm-row" key={row.label}>
                <dt>{row.label}</dt>
                <dd style={{ whiteSpace: "pre-line" }}>{row.value}</dd>
              </div>
            ))}
          </dl>
        </div>
        <div className="py-2">
          <div className="mb-1 text-sm">{t("plugins.capabilities")}</div>
          {groups.length > 0 ? (
            <dl className="agent-manage-confirm-rows">
              {groups.map((group) => (
                <div className="agent-manage-confirm-row" key={group.label}>
                  <dt>{group.label}</dt>
                  <dd>{group.values.join(", ")}</dd>
                </div>
              ))}
            </dl>
          ) : detail.componentTypes?.length ? (
            <div className="text-description-muted text-xs">
              {detail.componentTypes.join(", ")} —{" "}
              {t("plugins.capDeclaredOnly")}
            </div>
          ) : (
            <div className="text-description-muted text-xs">
              {t("plugins.capNone")}
            </div>
          )}
          {detail.tokenEstimate && (
            <div className="text-description-muted mt-1 text-xs">
              {t("plugins.tokenEstimate", {
                tokens: detail.tokenEstimate.tokens,
                chars: detail.tokenEstimate.chars,
              })}
            </div>
          )}
          {!detail.installed && detail.source && (
            <div className="agent-settings-hint mt-2">
              {t("plugins.trustNote")}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
