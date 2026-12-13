import React from "react";

interface SettingsRowProps {
  title: string;
  description?: string;
  disabled?: boolean;
  children: React.ReactNode;
}

export function SettingsRow({
  title,
  description,
  disabled,
  children,
}: SettingsRowProps) {
  return (
    <div className="agent-settings-row" data-disabled={disabled}>
      <div className="agent-settings-text">
        <span className="agent-settings-title">{title}</span>
        {description && (
          <span className="agent-settings-desc">{description}</span>
        )}
      </div>
      <div className="agent-settings-control">{children}</div>
    </div>
  );
}
