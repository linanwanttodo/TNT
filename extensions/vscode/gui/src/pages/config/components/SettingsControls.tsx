import { ChevronDownIcon } from "@heroicons/react/24/outline";
import React from "react";
import { cn } from "../../../util/cn";

interface SettingsSwitchProps {
  checked: boolean;
  onChange: (checked: boolean) => void;
  label: string;
  disabled?: boolean;
  className?: string;
}

/**
 * Lightweight settings switch. Uses a native button so Space and Enter
 * activate it, exposes role="switch" with aria-checked, and keeps the
 * data-on attribute the existing settings tests assert on.
 */
export function SettingsSwitch({
  checked,
  onChange,
  label,
  disabled,
  className,
}: SettingsSwitchProps) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={label}
      title={label}
      disabled={disabled}
      className={cn("agent-switch", className)}
      data-on={checked}
      onClick={() => onChange(!checked)}
    />
  );
}

interface SettingsSelectProps extends Omit<
  React.SelectHTMLAttributes<HTMLSelectElement>,
  "className"
> {
  label: string;
  className?: string;
  children: React.ReactNode;
}

/**
 * Thin-bordered dropdown. The native select stays in the tree (keyboard
 * navigation, type-ahead and fireEvent.change all keep working); the
 * chevron is drawn by CSS on the wrapper.
 */
export function SettingsSelect({
  label,
  className,
  children,
  ...props
}: SettingsSelectProps) {
  return (
    <span className={cn("agent-select", className)}>
      <select
        {...props}
        aria-label={props["aria-label"] ?? label}
        className="agent-select-input"
      >
        {children}
      </select>
      <ChevronDownIcon className="agent-select-chevron" aria-hidden="true" />
    </span>
  );
}

interface SettingsFieldProps {
  label: React.ReactNode;
  htmlFor?: string;
  hint?: React.ReactNode;
  required?: boolean;
  children: React.ReactNode;
}

/** Vertical field used by the add-model drawer. */
export function SettingsField({
  label,
  htmlFor,
  hint,
  required,
  children,
}: SettingsFieldProps) {
  return (
    <div className="agent-field">
      <label className="agent-field-label" htmlFor={htmlFor}>
        {label}
        {required && (
          <span className="agent-field-required" aria-hidden="true">
            *
          </span>
        )}
      </label>
      {children}
      {hint && <span className="agent-field-hint">{hint}</span>}
    </div>
  );
}
