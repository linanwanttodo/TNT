import { t } from "core/i18n/index.js";
import { Box, Text, type DOMElement } from "ink";
import React, { useRef } from "react";

import { useClickRegion } from "../hooks/useClickRegion.js";
import { useTerminalSize } from "../hooks/useTerminalSize.js";
import type {
  ContextMenuAction,
  ContextMenuItem,
} from "../selection/contextMenu.js";
import { useTheme } from "../theme/tokens.js";

export interface ContextMenuView {
  row: number;
  col: number;
  items: ContextMenuItem[];
  selectedIndex: number;
}

interface ContextMenuItemRowProps {
  action: ContextMenuAction;
  label: string;
  enabled: boolean;
  selected: boolean;
  onAction: (action: ContextMenuAction) => void;
}

const ContextMenuItemRow: React.FC<ContextMenuItemRowProps> = ({
  action,
  label,
  enabled,
  selected,
  onAction,
}) => {
  const theme = useTheme();
  const ref = useRef<DOMElement>(null);
  useClickRegion(ref, () => {
    if (enabled) onAction(action);
  });
  const color = enabled
    ? selected
      ? theme.text.inverse
      : theme.text.primary
    : theme.text.subtle;
  return (
    <Box ref={ref} paddingX={1}>
      <Text
        color={color}
        backgroundColor={selected && enabled ? theme.text.primary : undefined}
        inverse={false}
      >
        {label}
      </Text>
    </Box>
  );
};

export const ContextMenu: React.FC<{
  menu: ContextMenuView | null;
  onAction: (action: ContextMenuAction) => void;
}> = ({ menu, onAction }) => {
  const theme = useTheme();
  const { rows, columns } = useTerminalSize();
  if (!menu) return null;
  const width = Math.min(
    columns,
    Math.max(12, ...menu.items.map((item) => t(item.labelKey).length + 4)),
  );
  const height = menu.items.length + 2;
  const top = Math.max(0, Math.min(menu.row - 1, rows - height));
  const left = Math.max(0, Math.min(menu.col - 1, columns - width));

  return (
    <Box
      position="absolute"
      marginTop={top}
      marginLeft={left}
      width={width}
      borderStyle="round"
      borderColor={theme.border.focus}
      flexDirection="column"
    >
      {menu.items.map((item, index) => (
        <ContextMenuItemRow
          key={item.id}
          action={item.id}
          label={t(item.labelKey)}
          enabled={item.enabled}
          selected={index === menu.selectedIndex}
          onAction={onAction}
        />
      ))}
    </Box>
  );
};
