import { useTranslation } from "../../../i18n";
import { Button } from "../../../components/ui";

/** Small on/off switch used by the plugin/MCP management rows. */
export function ManageSwitch({
  enabled,
  disabled,
  label,
  onChange,
}: {
  enabled: boolean;
  disabled?: boolean;
  label: string;
  onChange: (enabled: boolean) => void;
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={enabled}
      aria-label={label}
      title={label}
      disabled={disabled}
      className="agent-manage-switch"
      data-enabled={enabled}
      onClick={() => onChange(!enabled)}
    >
      <span className="agent-manage-switch-thumb" />
    </button>
  );
}

export interface ConfirmRow {
  label: string;
  value: string;
}

/**
 * The trust-gate confirmation: provenance rows the user reviews before an
 * install/uninstall actually runs. Rendered inline (not a portal) so it
 * works the same in the webview, tests and the preview.
 */
export function ManageConfirm({
  title,
  rows,
  confirmLabel,
  busy,
  danger,
  onConfirm,
  onCancel,
}: {
  title: string;
  rows: ConfirmRow[];
  confirmLabel: string;
  busy?: boolean;
  danger?: boolean;
  onConfirm: () => void;
  onCancel: () => void;
}) {
  const { t } = useTranslation();
  return (
    <div className="agent-manage-confirm" role="alertdialog" aria-label={title}>
      <div className="agent-manage-confirm-title">{title}</div>
      <dl className="agent-manage-confirm-rows">
        {rows.map((row) => (
          <div className="agent-manage-confirm-row" key={row.label}>
            <dt>{row.label}</dt>
            <dd>{row.value}</dd>
          </div>
        ))}
      </dl>
      <div className="agent-manage-confirm-actions">
        <Button variant="ghost" size="sm" disabled={busy} onClick={onCancel}>
          {t("manage.cancel")}
        </Button>
        <Button
          variant={danger ? "outline" : "primary"}
          size="sm"
          disabled={busy}
          onClick={onConfirm}
        >
          {busy ? t("manage.working") : confirmLabel}
        </Button>
      </div>
    </div>
  );
}
