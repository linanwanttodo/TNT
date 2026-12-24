import type {
  UsageBySession,
  UsageDaily,
  UsageSummary,
} from "core/usage/usageSummary";
import { shiftDay, sumUsageTotals } from "core/usage/usageSummary";
import { formatUsageCost, formatUsageTokens } from "core/usage/usageFormat";
import { Fragment, useContext, useEffect, useMemo, useState } from "react";
import { EmptyState } from "../../../components/ui";
import { IdeMessengerContext } from "../../../context/IdeMessenger";
import { useTranslation } from "../../../i18n";
import { ConfigHeader } from "../components/ConfigHeader";

type SortKey = "cost" | "totalTokens" | "requests" | "lastUsedAt";
type SortDirection = "asc" | "desc";
type RangeDays = 7 | 30;

const HEATMAP_WEEKS_MAX = 53;
const HEATMAP_LEVEL_OPACITY = [0, 0.25, 0.45, 0.7, 1];

function heatmapLevel(value: number, max: number): number {
  if (!(value > 0) || !(max > 0)) return 0;
  const ratio = value / max;
  if (ratio >= 0.75) return 4;
  if (ratio >= 0.5) return 3;
  if (ratio >= 0.25) return 2;
  return 1;
}

function buildHeatmapColumns(
  daily: UsageDaily[],
  today: string,
  weeks: number,
): (UsageDaily | null)[][] {
  const byDay = new Map(daily.map((point) => [point.day, point]));
  const [year, month, date] = today.split("-").map(Number);
  const weekday = (new Date(year, month - 1, date).getDay() + 6) % 7;
  const firstMonday = shiftDay(today, -weekday - (weeks - 1) * 7);
  const columns: (UsageDaily | null)[][] = [];
  for (let column = 0; column < weeks; column += 1) {
    const rows: (UsageDaily | null)[] = [];
    for (let row = 0; row < 7; row += 1) {
      const day = shiftDay(firstMonday, column * 7 + row);
      rows.push(day > today ? null : (byDay.get(day) ?? null));
    }
    columns.push(rows);
  }
  return columns;
}

function shortSessionId(sessionId: string, fallback: string): string {
  if (!sessionId) return fallback;
  return sessionId.length > 8 ? `${sessionId.slice(0, 8)}...` : sessionId;
}

function formatTimestamp(timestamp: number): string {
  return new Date(timestamp).toLocaleString();
}

function sortSessions(
  sessions: UsageBySession[],
  key: SortKey,
  direction: SortDirection,
): UsageBySession[] {
  const factor = direction === "asc" ? 1 : -1;
  return [...sessions].sort((a, b) => {
    const difference = a[key] - b[key];
    return difference !== 0
      ? difference * factor
      : a.sessionId.localeCompare(b.sessionId);
  });
}

function RangeButton(props: {
  active: boolean;
  label: string;
  onClick: () => void;
}) {
  return (
    <button
      type="button"
      aria-pressed={props.active}
      onClick={props.onClick}
      className={`rounded border px-3 py-1 text-xs ${
        props.active
          ? "border-transparent bg-[var(--vscode-button-background)] text-[var(--vscode-button-foreground)]"
          : "border-[var(--vscode-input-border,transparent)] bg-transparent text-inherit opacity-75"
      }`}
    >
      {props.label}
    </button>
  );
}

export function UsageSection() {
  const { t } = useTranslation();
  const ideMessenger = useContext(IdeMessengerContext);
  const [summary, setSummary] = useState<UsageSummary | null>(null);
  const [failed, setFailed] = useState(false);
  const [range, setRange] = useState<RangeDays>(30);
  const [sortKey, setSortKey] = useState<SortKey>("cost");
  const [sortDirection, setSortDirection] = useState<SortDirection>("desc");
  const [expandedSession, setExpandedSession] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    ideMessenger
      .request("usage/getStats", undefined)
      .then((result) => {
        if (cancelled) return;
        if (result.status === "success") {
          setSummary(result.content);
        } else {
          setFailed(true);
        }
      })
      .catch(() => {
        if (!cancelled) setFailed(true);
      });
    return () => {
      cancelled = true;
    };
  }, [ideMessenger]);

  const rangePoints = useMemo(() => {
    if (!summary) return [];
    return summary.daily.slice(-range);
  }, [summary, range]);

  const rangeTotals = useMemo(() => sumUsageTotals(rangePoints), [rangePoints]);

  const dailyRows = useMemo(
    () => [...rangePoints].reverse().filter((point) => point.requests > 0),
    [rangePoints],
  );

  const heatmapWeeks = useMemo(() => {
    if (!summary) return 1;
    return Math.max(
      1,
      Math.min(HEATMAP_WEEKS_MAX, Math.floor(summary.daily.length / 7) || 1),
    );
  }, [summary]);

  const heatmap = useMemo(() => {
    if (!summary) return [];
    return buildHeatmapColumns(summary.daily, summary.today, heatmapWeeks);
  }, [summary, heatmapWeeks]);

  const heatmapMax = useMemo(() => {
    if (!summary) return 0;
    return Math.max(0, ...summary.daily.map((point) => point.totalTokens));
  }, [summary]);

  const sortedSessions = useMemo(() => {
    if (!summary) return [];
    return sortSessions(summary.sessions, sortKey, sortDirection);
  }, [summary, sortKey, sortDirection]);

  const toggleSort = (key: SortKey) => {
    if (key === sortKey) {
      setSortDirection((current) => (current === "desc" ? "asc" : "desc"));
    } else {
      setSortKey(key);
      setSortDirection("desc");
    }
  };

  const sortIndicator = (key: SortKey) =>
    key === sortKey ? (sortDirection === "desc" ? " v" : " ^") : "";

  const header = (
    <ConfigHeader
      title={t("usage.title")}
      subtext={t("usage.subtitle")}
      showAddButton={false}
    />
  );

  if (failed) {
    return (
      <div>
        {header}
        <EmptyState message={t("usage.loadError")} />
      </div>
    );
  }

  if (!summary) {
    return (
      <div>
        {header}
        <EmptyState message={t("usage.loading")} />
      </div>
    );
  }

  if (summary.totals.requests === 0) {
    return (
      <div>
        {header}
        <EmptyState message={t("usage.empty")} />
      </div>
    );
  }

  const estimatedCount =
    rangeTotals.unpricedRequests + rangeTotals.estimatedRequests;

  return (
    <div className="flex flex-col gap-6">
      {header}

      <div className="flex flex-wrap items-center gap-2">
        <RangeButton
          active={range === 7}
          label={t("usage.range7")}
          onClick={() => setRange(7)}
        />
        <RangeButton
          active={range === 30}
          label={t("usage.range30")}
          onClick={() => setRange(30)}
        />
      </div>

      <div className="grid grid-cols-2 gap-3 md:grid-cols-4">
        {[
          {
            label: t("usage.totalTokens"),
            value: formatUsageTokens(rangeTotals.totalTokens),
          },
          {
            label: t("usage.totalCost"),
            value: formatUsageCost(rangeTotals.cost),
          },
          {
            label: t("usage.totalRequests"),
            value: String(rangeTotals.requests),
          },
          {
            label: t("usage.activeDays"),
            value: String(
              rangePoints.filter((point) => point.requests > 0).length,
            ),
          },
        ].map((card) => (
          <div
            key={card.label}
            className="rounded border border-[var(--vscode-input-border,transparent)] p-3"
          >
            <div className="text-description text-xs">{card.label}</div>
            <div className="text-lg font-semibold">{card.value}</div>
          </div>
        ))}
      </div>

      {estimatedCount > 0 && (
        <div className="text-description text-xs">
          {t("usage.estimatedNote", { count: estimatedCount })}
        </div>
      )}

      <section aria-label={t("usage.heatmap.title")}>
        <h3 className="mb-2 text-sm font-semibold">
          {t("usage.heatmap.title")}
        </h3>
        <div className="overflow-x-auto pb-1">
          <div
            className="grid w-max grid-flow-col grid-rows-7 gap-[2px]"
            data-testid="usage-heatmap"
          >
            {heatmap.flatMap((column, columnIndex) =>
              column.map((cell, rowIndex) => {
                if (!cell) {
                  return (
                    <div
                      key={`${columnIndex}-${rowIndex}`}
                      className="h-[11px] w-[11px]"
                    />
                  );
                }
                const level = heatmapLevel(cell.totalTokens, heatmapMax);
                const label = t("usage.heatmap.cellLabel", {
                  date: cell.day,
                  tokens: formatUsageTokens(cell.totalTokens),
                  cost: formatUsageCost(cell.cost),
                });
                return (
                  <div
                    key={cell.day}
                    data-level={level}
                    title={label}
                    aria-label={label}
                    className="h-[11px] w-[11px] rounded-[2px]"
                    style={{
                      backgroundColor:
                        level === 0
                          ? "var(--vscode-editorWidget-background, rgba(127,127,127,0.2))"
                          : "var(--vscode-charts-green, #2ea043)",
                      opacity: level === 0 ? 1 : HEATMAP_LEVEL_OPACITY[level],
                    }}
                  />
                );
              }),
            )}
          </div>
        </div>
        <div className="text-description mt-1 flex items-center gap-1 text-xs">
          <span>{t("usage.heatmap.legendLess")}</span>
          {[0, 1, 2, 3, 4].map((level) => (
            <span
              key={level}
              className="inline-block h-[10px] w-[10px] rounded-[2px]"
              style={{
                backgroundColor:
                  level === 0
                    ? "var(--vscode-editorWidget-background, rgba(127,127,127,0.2))"
                    : "var(--vscode-charts-green, #2ea043)",
                opacity: level === 0 ? 1 : HEATMAP_LEVEL_OPACITY[level],
              }}
            />
          ))}
          <span>{t("usage.heatmap.legendMore")}</span>
        </div>
      </section>

      <section aria-label={t("usage.daily.title")}>
        <h3 className="mb-2 text-sm font-semibold">{t("usage.daily.title")}</h3>
        {dailyRows.length === 0 ? (
          <EmptyState message={t("usage.daily.empty")} />
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full border-collapse text-sm">
              <thead>
                <tr className="text-description text-left text-xs">
                  <th className="py-1 pr-3">{t("usage.table.date")}</th>
                  <th className="py-1 pr-3 text-right">
                    {t("usage.table.requests")}
                  </th>
                  <th className="py-1 pr-3 text-right">
                    {t("usage.table.input")}
                  </th>
                  <th className="py-1 pr-3 text-right">
                    {t("usage.table.output")}
                  </th>
                  <th className="py-1 text-right">{t("usage.table.cost")}</th>
                </tr>
              </thead>
              <tbody>
                {dailyRows.map((point) => (
                  <tr
                    key={point.day}
                    className="border-t border-[var(--vscode-input-border,transparent)]"
                  >
                    <td className="py-1 pr-3">{point.day}</td>
                    <td className="py-1 pr-3 text-right">{point.requests}</td>
                    <td className="py-1 pr-3 text-right">
                      {formatUsageTokens(point.inputTokens)}
                    </td>
                    <td className="py-1 pr-3 text-right">
                      {formatUsageTokens(point.outputTokens)}
                    </td>
                    <td className="py-1 text-right">
                      {formatUsageCost(point.cost)}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      <section aria-label={t("usage.sessions.title")}>
        <h3 className="mb-2 text-sm font-semibold">
          {t("usage.sessions.title")}
        </h3>
        <p className="text-description mb-2 text-xs">
          {t("usage.sessions.hint")}
        </p>
        {sortedSessions.length === 0 ? (
          <EmptyState message={t("usage.sessions.empty")} />
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full border-collapse text-sm">
              <thead>
                <tr className="text-description text-left text-xs">
                  <th className="py-1 pr-3">{t("usage.table.session")}</th>
                  <th className="py-1 pr-3 text-right">
                    <button
                      type="button"
                      className="underline-offset-2 hover:underline"
                      onClick={() => toggleSort("requests")}
                    >
                      {t("usage.table.requests")}
                      {sortIndicator("requests")}
                    </button>
                  </th>
                  <th className="py-1 pr-3 text-right">
                    <button
                      type="button"
                      className="underline-offset-2 hover:underline"
                      onClick={() => toggleSort("totalTokens")}
                    >
                      {t("usage.table.tokens")}
                      {sortIndicator("totalTokens")}
                    </button>
                  </th>
                  <th className="py-1 pr-3 text-right">
                    <button
                      type="button"
                      className="underline-offset-2 hover:underline"
                      onClick={() => toggleSort("cost")}
                    >
                      {t("usage.table.cost")}
                      {sortIndicator("cost")}
                    </button>
                  </th>
                  <th className="py-1 text-right">
                    <button
                      type="button"
                      className="underline-offset-2 hover:underline"
                      onClick={() => toggleSort("lastUsedAt")}
                    >
                      {t("usage.table.lastUsed")}
                      {sortIndicator("lastUsedAt")}
                    </button>
                  </th>
                </tr>
              </thead>
              <tbody>
                {sortedSessions.map((session) => {
                  const open = expandedSession === session.sessionId;
                  const sessionLabel = shortSessionId(
                    session.sessionId,
                    t("usage.unknownSession"),
                  );
                  return (
                    <Fragment key={session.sessionId || "unknown"}>
                      <tr className="border-t border-[var(--vscode-input-border,transparent)]">
                        <td className="py-1 pr-3">
                          <button
                            type="button"
                            aria-expanded={open}
                            className="flex items-center gap-1 underline-offset-2 hover:underline"
                            onClick={() =>
                              setExpandedSession(
                                open ? null : session.sessionId,
                              )
                            }
                          >
                            <span>{open ? "v" : ">"}</span>
                            <span>{sessionLabel}</span>
                          </button>
                        </td>
                        <td className="py-1 pr-3 text-right">
                          {session.requests}
                        </td>
                        <td className="py-1 pr-3 text-right">
                          {formatUsageTokens(session.totalTokens)}
                        </td>
                        <td className="py-1 pr-3 text-right">
                          {formatUsageCost(session.cost)}
                        </td>
                        <td className="py-1 text-right">
                          {formatTimestamp(session.lastUsedAt)}
                        </td>
                      </tr>
                      {open && (
                        <tr>
                          <td colSpan={5} className="pb-3 pl-4">
                            <div className="rounded border border-[var(--vscode-input-border,transparent)] p-3 text-xs">
                              <div className="mb-2 font-semibold">
                                {t("usage.sessionDetail")}
                              </div>
                              <div className="mb-2 flex flex-wrap gap-x-4 gap-y-1">
                                <span>
                                  {t("usage.table.firstUsed")}:{" "}
                                  {formatTimestamp(session.firstUsedAt)}
                                </span>
                                <span>
                                  {t("usage.table.input")}:{" "}
                                  {formatUsageTokens(session.inputTokens)}
                                </span>
                                <span>
                                  {t("usage.table.output")}:{" "}
                                  {formatUsageTokens(session.outputTokens)}
                                </span>
                                <span>
                                  {t("usage.table.cache")}:{" "}
                                  {formatUsageTokens(session.cacheReadTokens)} /{" "}
                                  {formatUsageTokens(session.cacheWriteTokens)}
                                </span>
                              </div>
                              <table className="w-full border-collapse text-xs">
                                <thead>
                                  <tr className="text-description text-left">
                                    <th className="py-1 pr-3">
                                      {t("usage.table.model")}
                                    </th>
                                    <th className="py-1 pr-3 text-right">
                                      {t("usage.table.requests")}
                                    </th>
                                    <th className="py-1 pr-3 text-right">
                                      {t("usage.table.tokens")}
                                    </th>
                                    <th className="py-1 text-right">
                                      {t("usage.table.cost")}
                                    </th>
                                  </tr>
                                </thead>
                                <tbody>
                                  {session.models.map((model) => (
                                    <tr key={model.model}>
                                      <td className="py-1 pr-3">
                                        {model.model}
                                      </td>
                                      <td className="py-1 pr-3 text-right">
                                        {model.requests}
                                      </td>
                                      <td className="py-1 pr-3 text-right">
                                        {formatUsageTokens(model.totalTokens)}
                                      </td>
                                      <td className="py-1 text-right">
                                        {formatUsageCost(model.cost)}
                                      </td>
                                    </tr>
                                  ))}
                                </tbody>
                              </table>
                            </div>
                          </td>
                        </tr>
                      )}
                    </Fragment>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </section>

      <section aria-label={t("usage.models.title")}>
        <h3 className="mb-2 text-sm font-semibold">
          {t("usage.models.title")}
        </h3>
        <div className="overflow-x-auto">
          <table className="w-full border-collapse text-sm">
            <thead>
              <tr className="text-description text-left text-xs">
                <th className="py-1 pr-3">{t("usage.table.model")}</th>
                <th className="py-1 pr-3 text-right">
                  {t("usage.table.requests")}
                </th>
                <th className="py-1 pr-3 text-right">
                  {t("usage.table.tokens")}
                </th>
                <th className="py-1 text-right">{t("usage.table.cost")}</th>
              </tr>
            </thead>
            <tbody>
              {summary.models.map((model) => (
                <tr
                  key={model.model}
                  className="border-t border-[var(--vscode-input-border,transparent)]"
                >
                  <td className="py-1 pr-3">{model.model}</td>
                  <td className="py-1 pr-3 text-right">{model.requests}</td>
                  <td className="py-1 pr-3 text-right">
                    {formatUsageTokens(model.totalTokens)}
                  </td>
                  <td className="py-1 text-right">
                    {formatUsageCost(model.cost)}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>
    </div>
  );
}
