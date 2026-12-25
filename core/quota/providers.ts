/**
 * Remaining balance / quota lookups for the providers that expose one.
 * Only providers with a configured key (or a free tier that identifies the
 * machine) are queried; anything else is reported as unavailable rather than
 * hidden, so the panel shows what is configured at a glance.
 */

export interface QuotaAccount {
  provider: string;
  apiKey?: string;
  apiBase?: string;
}

export interface QuotaLine {
  provider: string;
  /** Human-readable remaining balance or usage, already formatted. */
  value: string;
  /** Optional secondary line: reset time, plan, or why it is unknown. */
  detail?: string;
  sort?: number;
}

const DEFAULT_BASES: Record<string, string> = {
  deepseek: "https://api.deepseek.com",
  openrouter: "https://openrouter.ai/api/v1",
  openai: "https://api.openai.com/v1",
  anthropic: "https://api.anthropic.com",
  opencode: "https://opencode.ai/zen/go",
};

function baseOf(account: QuotaAccount): string {
  const base = account.apiBase ?? DEFAULT_BASES[account.provider] ?? "";
  return base.replace(/\/+$/, "");
}

async function getJson(
  url: string,
  headers: Record<string, string>,
  fetchImpl: typeof fetch,
): Promise<unknown | null> {
  try {
    const response = await fetchImpl(url, { headers });
    if (!response.ok) {
      return null;
    }
    return (await response.json()) as unknown;
  } catch {
    return null;
  }
}

type Json = Record<string, any>;

async function deepseekQuota(
  account: QuotaAccount,
  fetchImpl: typeof fetch,
): Promise<QuotaLine> {
  if (!account.apiKey) {
    return { provider: "deepseek", value: "-", detail: "no API key" };
  }
  const body = (await getJson(
    `${baseOf(account)}/user/balance`,
    { Authorization: `Bearer ${account.apiKey}` },
    fetchImpl,
  )) as Json | null;
  const info = body?.balance_infos?.[0];
  if (!info) {
    return { provider: "deepseek", value: "-", detail: "balance unavailable" };
  }
  return {
    provider: "deepseek",
    value: `${info.total_balance} ${info.currency ?? ""}`.trim(),
    detail: info.topped_up_balance
      ? `topped up ${info.topped_up_balance}, granted ${info.granted_balance}`
      : undefined,
  };
}

async function openrouterQuota(
  account: QuotaAccount,
  fetchImpl: typeof fetch,
): Promise<QuotaLine> {
  if (!account.apiKey) {
    return { provider: "openrouter", value: "-", detail: "no API key" };
  }
  const body = (await getJson(
    `${baseOf(account)}/credits`,
    { Authorization: `Bearer ${account.apiKey}` },
    fetchImpl,
  )) as Json | null;
  const data = body?.data;
  if (!data) {
    return {
      provider: "openrouter",
      value: "-",
      detail: "credits unavailable",
    };
  }
  const total = Number(data.total_credits ?? 0);
  const used = Number(data.total_usage ?? 0);
  return {
    provider: "openrouter",
    value: `$${(total - used).toFixed(2)} left`,
    detail: `total $${total.toFixed(2)}, used $${used.toFixed(2)}`,
  };
}

async function opencodeQuota(
  _account: QuotaAccount,
  fetchImpl: typeof fetch,
): Promise<QuotaLine> {
  const body = (await getJson(
    "https://opencode.ai/zen/go/v1/usage",
    {},
    fetchImpl,
  )) as Json | null;
  if (!body) {
    return { provider: "opencode", value: "-", detail: "usage unavailable" };
  }
  const parts: string[] = [];
  for (const key of ["rolling", "weekly", "monthly"]) {
    const window = body[key];
    if (window && typeof window.percent === "number") {
      parts.push(`${key} ${100 - Math.round(window.percent)}% left`);
    }
  }
  return {
    provider: "opencode",
    value: parts.length > 0 ? parts.join(" · ") : "-",
    detail: "free tier, per-device daily quota",
  };
}

/** 查询顺序即面板里的默认顺序；sort 小的排前面。 */
export function quotaProviderOrder(): string[] {
  return ["deepseek", "opencode", "openrouter"];
}

export async function fetchQuotaLine(
  account: QuotaAccount,
  fetchImpl: typeof fetch = fetch,
): Promise<QuotaLine> {
  switch (account.provider) {
    case "deepseek":
      return deepseekQuota(account, fetchImpl);
    case "openrouter":
      return openrouterQuota(account, fetchImpl);
    case "opencode":
      return opencodeQuota(account, fetchImpl);
    default:
      return {
        provider: account.provider,
        value: "-",
        detail: "no balance endpoint",
      };
  }
}

export async function fetchQuotas(
  accounts: readonly QuotaAccount[],
  fetchImpl: typeof fetch = fetch,
): Promise<QuotaLine[]> {
  const seen = new Set<string>();
  const unique = accounts.filter((account) => {
    if (seen.has(account.provider)) {
      return false;
    }
    seen.add(account.provider);
    return true;
  });
  const lines = await Promise.all(
    unique.map((account) => fetchQuotaLine(account, fetchImpl)),
  );
  return lines.sort((a, b) => a.provider.localeCompare(b.provider));
}
