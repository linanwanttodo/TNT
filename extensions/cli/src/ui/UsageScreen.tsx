import { loadOpenCodeLogin } from "core/auth/opencodeLogin.js";
import { t } from "core/i18n/index.js";
import {
  fetchQuotas,
  resolveQuotaProvider,
  sortQuotaLines,
  type QuotaLine,
  type QuotaSortMode,
} from "core/quota/providers.js";
import { readUsageSummary, usageLedgerDir } from "core/usage/usageLedger.js";
import { Box, Text, useInput } from "ink";
import React, { useEffect, useMemo, useState } from "react";

import { services } from "../services/index.js";
import { renderUsageTabs } from "../usage/usageReport.js";

import { handleCost } from "./commands/handlers/cost.js";
import { handleContext } from "./commands/handlers/management.js";
import { ScreenFrame, useTerminalSize } from "./components/ScreenFrame.js";
import { useTheme } from "./theme/tokens.js";

interface UsageScreenProps {
  onCancel: () => void;
}

type TabId = "overview" | "models" | "session" | "context" | "quota";

const TABS: readonly TabId[] = [
  "overview",
  "models",
  "session",
  "context",
  "quota",
];

function sortLabel(mode: QuotaSortMode): string {
  switch (mode) {
    case "name":
      return t("usage.quota.sortName");
    case "balance":
      return t("usage.quota.sortBalance");
    default:
      return t("usage.quota.sortDefault");
  }
}

function tabLabel(id: TabId): string {
  switch (id) {
    case "overview":
      return t("usage.tab.overview");
    case "models":
      return t("usage.tab.models");
    case "session":
      return t("usage.tab.session");
    case "context":
      return t("usage.tab.context");
    case "quota":
      return t("usage.tab.quota");
  }
}

/** Rows of body text visible at once; the rest scrolls with page keys. */
const PAGE_ROWS = 24;

/**
 * Full-screen usage panel: the calendar heatmap and daily bars on Overview,
 * the per-model table on Models, the live session spend and the context
 * breakdown on the last two tabs. Everything one command, one screen.
 */
export function UsageScreen({ onCancel }: UsageScreenProps) {
  const theme = useTheme();
  const [tabIndex, setTabIndex] = useState(0);
  const [page, setPage] = useState(0);
  const [quota, setQuota] = useState<QuotaLine[] | null>(null);
  const [quotaSort, setQuotaSort] = useState<QuotaSortMode>("default");
  const { columns } = useTerminalSize();
  const width = Math.max(40, columns - 6);

  useEffect(() => {
    const models = (services.config?.getState()?.config as any)?.models ?? [];
    const accounts = models
      .filter((model: any) => model?.provider)
      .map((model: any) => ({
        provider: String(model.provider),
        apiKey: model.apiKey as string | undefined,
        apiBase: model.apiBase as string | undefined,
      }));
    // A stored OpenCode sign-in supplies the token for an entry that was
    // added without a pasted key.
    const login = loadOpenCodeLogin();
    if (login?.accessToken) {
      for (const account of accounts) {
        if (
          !account.apiKey &&
          resolveQuotaProvider(account.provider, account.apiBase).startsWith(
            "opencode",
          )
        ) {
          account.apiKey = login.accessToken;
        }
      }
    }
    void fetchQuotas(accounts).then(setQuota);
  }, []);

  const pages = useMemo<Record<TabId, string[]>>(() => {
    const summary = readUsageSummary();
    const tabs = renderUsageTabs(summary, {
      width,
      ledgerDir: usageLedgerDir(),
    });
    let session: string[] = [];
    let context: string[] = [];
    try {
      const result = handleCost();
      if (typeof result.output === "string") {
        session = result.output.split("\n");
      }
    } catch {
      session = [];
    }
    try {
      const result = handleContext([]);
      if (typeof result.output === "string") {
        context = result.output.split("\n");
      }
    } catch {
      context = [];
    }
    return {
      overview: tabs.overview,
      models: tabs.models,
      session,
      context,
      quota:
        quota === null
          ? [t("usage.quota.loading")]
          : quota.length === 0
            ? [t("usage.quota.empty")]
            : sortQuotaLines(quota, quotaSort).map(
                (line) =>
                  `${line.label.padEnd(14)} ${line.value}${
                    line.detail ? `  (${line.detail})` : ""
                  }`,
              ),
      sessions: tabs.sessions,
    } as Record<TabId, string[]> & { sessions: string[] };
  }, [width, quota, quotaSort]);

  const tab = TABS[tabIndex];
  let lines: string[] = pages[tab] ?? [];
  if (tab === "models") {
    const sessions = (pages as Record<string, string[]>).sessions ?? [];
    lines = [...lines, "", ...sessions];
  }
  const pageCount = Math.max(1, Math.ceil(lines.length / PAGE_ROWS));
  const currentPage = Math.min(page, pageCount - 1);
  const visible = lines.slice(
    currentPage * PAGE_ROWS,
    currentPage * PAGE_ROWS + PAGE_ROWS,
  );

  useInput((input, key) => {
    if (key.escape || input === "q") {
      // esc / q leave the panel entirely.
      onCancel();
      return;
    }
    if (input === "b") {
      // b steps back: previous tab when there is one, else leave the panel.
      if (tabIndex > 0) {
        setTabIndex((index) => Math.max(0, index - 1));
        setPage(0);
      } else {
        onCancel();
      }
      return;
    }
    if (key.leftArrow || key.tab) {
      setTabIndex((index) => (index + TABS.length - 1) % TABS.length);
      setPage(0);
      return;
    }
    if (key.rightArrow) {
      setTabIndex((index) => (index + 1) % TABS.length);
      setPage(0);
      return;
    }
    if (input === "s" && tab === "quota") {
      const next: Record<QuotaSortMode, QuotaSortMode> = {
        default: "name",
        name: "balance",
        balance: "default",
      };
      setQuotaSort((mode) => next[mode]);
      return;
    }
    if (key.downArrow || input === "j") {
      setPage((value) => Math.min(pageCount - 1, value + 1));
      return;
    }
    if (key.upArrow || input === "k") {
      setPage((value) => Math.max(0, value - 1));
    }
  });

  return (
    <ScreenFrame
      footer={
        <Text color={theme.text.secondary}>
          {t("usage.screenHint")}
          {tab === "quota"
            ? ` · ${t("usage.quota.sortHint", { mode: sortLabel(quotaSort) })}`
            : ""}{" "}
          {currentPage + 1}/{pageCount}
        </Text>
      }
    >
      <Box flexDirection="row" gap={2} marginBottom={1}>
        {TABS.map((id, index) => (
          <Text
            key={id}
            color={index === tabIndex ? theme.accent : theme.text.secondary}
            bold={index === tabIndex}
          >
            {index === tabIndex ? `[ ${tabLabel(id)} ]` : tabLabel(id)}
          </Text>
        ))}
      </Box>
      <Box flexDirection="column">
        {visible.map((line, index) => (
          <Text key={index}>{line}</Text>
        ))}
      </Box>
    </ScreenFrame>
  );
}
