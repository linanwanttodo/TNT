import { getLocale, t } from "core/i18n/index.js";
import {
  COMMON_SETTING_FIELDS,
  cycleSettingValue,
  executeConfigCommand,
  formatSettingValue,
  settingsValueAt,
  type CommonSettingField,
  type ConfigCommandPorts,
} from "core/settings/configCommand.js";
import { Box, Text } from "ink";
import React, { useMemo, useState } from "react";

import { configCommandPorts } from "./commands/handlers/config.js";
import { Selector, type SelectorOption } from "./Selector.js";

interface ConfigOption extends SelectorOption {
  field: CommonSettingField;
}

/**
 * TUI `/config` panel: browse common settings with their source layer,
 * Enter cycles enum/boolean values through the shared executor (the same
 * one the text form `/config set ...` uses). Number/string fields are
 * shown read-only here; edit them with `/config set <key> <value>`.
 */
export function ConfigSelector({
  onCancel,
  ports,
}: {
  onCancel: () => void;
  ports?: ConfigCommandPorts;
}) {
  const resolvedPorts = useMemo(() => ports ?? configCommandPorts(), [ports]);
  const zh = getLocale() === "zh-CN";
  const [selectedIndex, setSelectedIndex] = useState(0);
  const [revision, setRevision] = useState(0);
  const [notice, setNotice] = useState<string | undefined>(undefined);

  const { settings, sources } = useMemo(
    () => resolvedPorts.load(),
    [resolvedPorts, revision],
  );

  const options: ConfigOption[] = COMMON_SETTING_FIELDS.map((field) => {
    const value = settingsValueAt(settings, field.key) ?? field.defaultValue;
    const source = sources?.[field.key]?.scope ?? "default";
    const cyclable = field.type === "enum" || field.type === "boolean";
    return {
      id: field.key,
      field,
      name: `${zh ? field.labelZh : field.label}  ${formatSettingValue(value)}  [${source}]${cyclable ? "" : t("config.selector.readonly")}`,
    };
  });

  return (
    <Box flexDirection="column">
      <Selector
        title={t("config.selector.title")}
        options={options}
        selectedIndex={selectedIndex}
        loading={false}
        error={null}
        notice={notice}
        onNavigate={setSelectedIndex}
        onCancel={onCancel}
        onSelect={(option) => {
          const current =
            settingsValueAt(settings, option.field.key) ??
            option.field.defaultValue;
          const next = cycleSettingValue(option.field, current);
          if (next === undefined) {
            setNotice(t("config.selector.editHint", { key: option.field.key }));
            return;
          }
          const result = executeConfigCommand(
            ["set", option.field.key, String(next)],
            resolvedPorts,
            zh,
          );
          setNotice(result.output);
          setRevision((value) => value + 1);
        }}
      />
      {notice ? <Text dimColor>{notice}</Text> : null}
    </Box>
  );
}
