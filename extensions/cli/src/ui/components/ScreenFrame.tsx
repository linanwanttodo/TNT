import { Box, Text, useStdout } from "ink";
import React, { useEffect, useState } from "react";

import { useTheme } from "../theme/tokens.js";

const DEFAULT_COLUMNS = 80;
const DEFAULT_ROWS = 24;

/** Terminal size that follows a window resize while a full-screen panel is open. */
export function useTerminalSize(): { columns: number; rows: number } {
  const { stdout } = useStdout();
  const [size, setSize] = useState({
    columns: stdout?.columns ?? DEFAULT_COLUMNS,
    rows: stdout?.rows ?? DEFAULT_ROWS,
  });

  useEffect(() => {
    if (!stdout) {
      return;
    }
    const onResize = () => {
      setSize({
        columns: stdout.columns ?? DEFAULT_COLUMNS,
        rows: stdout.rows ?? DEFAULT_ROWS,
      });
    };
    stdout.on("resize", onResize);
    return () => {
      stdout.off("resize", onResize);
    };
  }, [stdout]);

  return size;
}

interface ScreenFrameProps {
  children: React.ReactNode;
  /** Key hints pinned to the bottom border of the frame. */
  footer?: React.ReactNode;
}

/**
 * The shared shell for a full-screen panel: a rounded frame that keeps one
 * column and one row of air between the panel and the terminal edges, and
 * reflows when the window is resized.
 */
export function ScreenFrame({ children, footer }: ScreenFrameProps) {
  const theme = useTheme();
  const { columns } = useTerminalSize();
  const frameWidth = Math.max(20, columns - 2);

  return (
    <Box flexDirection="column" alignItems="center" width={columns}>
      <Box
        flexDirection="column"
        width={frameWidth}
        borderStyle="round"
        borderColor={theme.border.default}
        paddingX={1}
      >
        {children}
        {footer ? (
          <Box marginTop={1}>
            <Text color={theme.text.subtle}>{footer}</Text>
          </Box>
        ) : null}
      </Box>
    </Box>
  );
}
