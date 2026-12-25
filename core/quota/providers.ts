/**
 * Remaining balance / quota lookups for the providers that expose one.
 *
 * Every configured vendor produces a line, including the ones with no API for
 * balances: those explain where to look instead of leaving a blank row. The
 * panel can sort the lines by the default vendor order, by name, or by the
 * numeric balance where the vendor reports one.
 */
import crypto from "crypto";
import os from "os";

import { t } from "../i18n/index.js";

export interface QuotaAccount {
  provider: string;
  apiKey?: string;
  apiBase?: string;
}

export type QuotaStatus = "ok" | "unknown" | "no-key" | "unsupported";

export interface QuotaLine {
  /** Canonical quota vendor id, e.g. "opencode-go" or "moonshot". */
  provider: string;
  /** Display name for the row. */
  label: string;
  /** Human-readable remaining balance or usage, already formatted. */
  value: string;
  /** Secondary line: reset time, plan, or why it is unknown. */
  detail?: string;
  status: QuotaStatus;
  /** Numeric remaining balance in USD (or the vendor's currency) for sorting. */
  remaining?: number;
  sort?: number;
}

export type QuotaSortMode = "default" | "name" | "balance";

const DISPLAY_NAMES: Record<string, string> = {
  deepseek: "DeepSeek",
  openrouter: "OpenRouter",
  "opencode-go": "OpenCode Go",
  opencode: "OpenCode Zen",
  moonshot: "Moonshot Kimi",
  siliconflow: "SiliconFlow",
  openai: "OpenAI",
  anthropic: "Anthropic",
  gemini: "Google Gemini",
  zhipu: "Zhipu GLM",
  dashscope: "Qwen / DashScope",
  minimax: "MiniMax",
  xiaomi: "Xiaomi MiMo",
  groq: "Groq",
  together: "Together AI",
  fireworks: "Fireworks AI",
  mistral: "Mistral AI",
  nebius: "Nebius AI",
  stepfun: "StepFun",
  baichuan: "Baichuan",
  "01ai": "01.AI",
};

const DEFAULT_BASES: Record<string, string> = {
  deepseek: "https://api.deepseek.com",
  openrouter: "https://openrouter.ai/api/v1",
  openai: "https://api.openai.com/v1",
  anthropic: "https://api.anthropic.com",
  "opencode-go": "https://opencode.ai/zen/go/v1",
  opencode: "https://opencode.ai/zen/v1",
  moonshot: "https://api.moonshot.cn/v1",
  siliconflow: "https://api.siliconflow.cn/v1",
};

/** Hostnames that identify a vendor when the provider field is generic. */
const HOST_VENDORS: Array<[RegExp, string]> = [
  [/^api\.deepseek\.com$/i, "deepseek"],
  [/^openrouter\.ai$/i, "openrouter"],
  [/^api\.openai\.com$/i, "openai"],
  [/^api\.anthropic\.com$/i, "anthropic"],
  [/^generativelanguage\.googleapis\.com$/i, "gemini"],
  [/^api\.moonshot\.cn$/i, "moonshot"],
  [/^api\.siliconflow\.cn$/i, "siliconflow"],
  [/^api\.z\.ai$/i, "zhipu"],
  [/^open\.bigmodel\.cn$/i, "zhipu"],
  [/^dashscope\.aliyuncs\.com$/i, "dashscope"],
  [/^api\.minimax/i, "minimax"],
  [/^api\.xiaomimimo\.com$/i, "xiaomi"],
  [/^api\.groq\.com$/i, "groq"],
  [/^api\.together\.xyz$/i, "together"],
  [/^api\.fireworks\.ai$/i, "fireworks"],
  [/^api\.mistral\.ai$/i, "mistral"],
  [/^api\.tokenfactory\.nebius\.com$/i, "nebius"],
  [/^api\.stepfun\.com$/i, "stepfun"],
  [/^api\.baichuan-ai\.com$/i, "baichuan"],
  [/^api\.lingyiwanwu\.com$/i, "01ai"],
];

const CHECK_CONSOLE: Record<string, string> = {
  openai: "platform.openai.com/usage",
  anthropic: "console.anthropic.com/settings/usage",
  gemini: "aistudio.google.com/usage",
  zhipu: "open.bigmodel.cn/usercenter",
  dashscope: "bailian.console.aliyun.com",
  minimax: "platform.minimaxi.com",
  xiaomi: "platform.xiaomimimo.com",
  groq: "console.groq.com/settings/billing",
  together: "api.together.ai/settings/billing",
  fireworks: "fireworks.ai/account/billing",
  mistral: "console.mistral.ai/billing",
  nebius: "console.nebius.ai",
  stepfun: "platform.stepfun.com",
  baichuan: "platform.baichuan-ai.com",
  "01ai": "platform.lingyiwanwu.com",
};

function hostOf(apiBase: string | undefined): string | undefined {
  if (!apiBase) return undefined;
  try {
    return new URL(apiBase).hostname.toLowerCase();
  } catch {
    return undefined;
  }
}

/**
 * The vendor a configured model actually talks to. Setup presets often record
 * `provider: openai` plus a vendor URL, so the URL is what tells Moonshot from
 * OpenAI and OpenCode Go from Zen.
 */
export function resolveQuotaProvider(
  provider: string,
  apiBase?: string,
): string {
  const normalized = provider.trim().toLowerCase();
  const host = hostOf(apiBase);
  if (host === "opencode.ai") {
    const path = apiBase ? new URL(apiBase).pathname.toLowerCase() : "";
    return path.includes("/go") ? "opencode-go" : "opencode";
  }
  if (normalized === "opencode") {
    const path = apiBase ? new URL(apiBase).pathname.toLowerCase() : "";
    return path.includes("/go") ? "opencode-go" : "opencode";
  }
  if (host) {
    for (const [pattern, vendor] of HOST_VENDORS) {
      if (pattern.test(host)) return vendor;
    }
  }
  if (normalized === "qwen" || normalized === "dashscope") return "dashscope";
  if (normalized === "01.ai" || normalized === "lingyiwanwu") return "01ai";
  if (normalized === "google" || normalized === "google-generative-ai") {
    return "gemini";
  }
  if (normalized === "glm") return "zhipu";
  return normalized || "unknown";
}

export function quotaLabel(provider: string): string {
  return DISPLAY_NAMES[provider] ?? provider;
}

function baseOf(account: QuotaAccount, provider: string): string {
  return (account.apiBase ?? DEFAULT_BASES[provider] ?? "").replace(/\/+$/, "");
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

function line(
  provider: string,
  status: QuotaStatus,
  value: string,
  detail?: string,
  remaining?: number,
): QuotaLine {
  return {
    provider,
    label: quotaLabel(provider),
    value,
    detail,
    status,
    remaining,
  };
}

function notAvailable(provider: string, status: QuotaStatus, detail: string) {
  return line(provider, status, t("quota.notAvailable"), detail);
}

async function deepseekQuota(
  account: QuotaAccount,
  fetchImpl: typeof fetch,
): Promise<QuotaLine> {
  const provider = "deepseek";
  if (!account.apiKey) {
    return notAvailable(provider, "no-key", t("quota.noKey"));
  }
  const body = (await getJson(
    `${baseOf(account, provider)}/user/balance`,
    { Authorization: `Bearer ${account.apiKey}` },
    fetchImpl,
  )) as Json | null;
  const info = body?.balance_infos?.[0];
  if (!info) {
    return notAvailable(provider, "unknown", t("quota.unavailable"));
  }
  const remaining = Number(info.total_balance);
  return line(
    provider,
    "ok",
    `${info.total_balance} ${info.currency ?? ""}`.trim(),
    info.topped_up_balance
      ? `topped up ${info.topped_up_balance}, granted ${info.granted_balance}`
      : undefined,
    Number.isFinite(remaining) ? remaining : undefined,
  );
}

async function openrouterQuota(
  account: QuotaAccount,
  fetchImpl: typeof fetch,
): Promise<QuotaLine> {
  const provider = "openrouter";
  if (!account.apiKey) {
    return notAvailable(provider, "no-key", t("quota.noKey"));
  }
  const body = (await getJson(
    `${baseOf(account, provider)}/credits`,
    { Authorization: `Bearer ${account.apiKey}` },
    fetchImpl,
  )) as Json | null;
  const data = body?.data;
  if (!data) {
    return notAvailable(provider, "unknown", t("quota.unavailable"));
  }
  const total = Number(data.total_credits ?? 0);
  const used = Number(data.total_usage ?? 0);
  const left = total - used;
  return line(
    provider,
    "ok",
    `$${left.toFixed(2)} left`,
    `total $${total.toFixed(2)}, used $${used.toFixed(2)}`,
    left,
  );
}

async function moonshotQuota(
  account: QuotaAccount,
  fetchImpl: typeof fetch,
): Promise<QuotaLine> {
  const provider = "moonshot";
  if (!account.apiKey) {
    return notAvailable(provider, "no-key", t("quota.noKey"));
  }
  const body = (await getJson(
    `${baseOf(account, provider)}/users/me/balance`,
    { Authorization: `Bearer ${account.apiKey}` },
    fetchImpl,
  )) as Json | null;
  const info = body?.data;
  if (!info) {
    return notAvailable(provider, "unknown", t("quota.unavailable"));
  }
  const available = Number(info.available_balance);
  const parts: string[] = [];
  if (info.voucher_balance !== undefined) {
    parts.push(`voucher ${info.voucher_balance}`);
  }
  if (info.cash_balance !== undefined) {
    parts.push(`cash ${info.cash_balance}`);
  }
  return line(
    provider,
    "ok",
    `${info.available_balance ?? "?"} available`,
    parts.length > 0 ? parts.join(", ") : undefined,
    Number.isFinite(available) ? available : undefined,
  );
}

async function siliconflowQuota(
  account: QuotaAccount,
  fetchImpl: typeof fetch,
): Promise<QuotaLine> {
  const provider = "siliconflow";
  if (!account.apiKey) {
    return notAvailable(provider, "no-key", t("quota.noKey"));
  }
  const body = (await getJson(
    `${baseOf(account, provider)}/user/info`,
    { Authorization: `Bearer ${account.apiKey}` },
    fetchImpl,
  )) as Json | null;
  const info = body?.data;
  if (!info) {
    return notAvailable(provider, "unknown", t("quota.unavailable"));
  }
  const balance = info.balance ?? info.totalBalance;
  if (balance === undefined) {
    return notAvailable(provider, "unknown", t("quota.unavailable"));
  }
  const numeric = Number(balance);
  const charge = info.chargeBalance;
  return line(
    provider,
    "ok",
    `${balance}`,
    charge !== undefined ? `recharged ${charge}` : undefined,
    Number.isFinite(numeric) ? numeric : undefined,
  );
}

/**
 * The per-device identifier OpenCode counts its free tier against. It matches
 * the header the OpenCode adapter sends with requests.
 */
function openCodeSessionId(): string {
  if (process.env.TNT_INSTALL_ID) return process.env.TNT_INSTALL_ID;
  let user = "tnt";
  try {
    user = os.userInfo().username;
  } catch {
    // A container without a passwd entry still needs an id.
  }
  return crypto
    .createHash("sha256")
    .update(`${os.hostname()}:${user}`)
    .digest("hex")
    .slice(0, 32);
}

async function opencodeQuota(
  account: QuotaAccount,
  fetchImpl: typeof fetch,
  go: boolean,
): Promise<QuotaLine> {
  const provider = go ? "opencode-go" : "opencode";
  if (!go) {
    return notAvailable(provider, "unsupported", t("quota.opencodeZen"));
  }
  if (!account.apiKey) {
    return notAvailable(provider, "no-key", t("quota.opencodeGoLogin"));
  }
  const base = baseOf(account, provider);
  const body = (await getJson(
    `${base}/usage`,
    {
      Authorization: `Bearer ${account.apiKey}`,
      "x-opencode-session": openCodeSessionId(),
    },
    fetchImpl,
  )) as Json | null;
  if (!body) {
    return notAvailable(provider, "unknown", t("quota.unavailable"));
  }
  const usage = (body.usage ?? body) as Json;
  const parts: string[] = [];
  for (const key of ["rolling", "weekly", "monthly"]) {
    const window = usage[key];
    if (window && typeof window.percent === "number") {
      const left = Math.max(0, 100 - window.percent);
      const rounded = Number.isInteger(left) ? left : Number(left.toFixed(1));
      parts.push(`${key} ${rounded}% left`);
    }
  }
  return line(
    provider,
    parts.length > 0 ? "ok" : "unknown",
    parts.length > 0 ? parts.join(" · ") : t("quota.notAvailable"),
    parts.length > 0 ? t("quota.opencodeGoPlan") : t("quota.unavailable"),
  );
}

/** Vendors that intentionally have no balance endpoint, with where to look. */
function unsupportedQuota(provider: string): QuotaLine {
  const consoleUrl = CHECK_CONSOLE[provider];
  // OpenAI, Anthropic and Gemini API keys carry no billing scope, so no
  // balance can ever be read; their usage pages are the only answer.
  const detail = consoleUrl
    ? t("quota.checkConsole", { url: consoleUrl })
    : t("quota.noBalanceApi");
  return notAvailable(provider, "unsupported", detail);
}

/** Default display order; smaller ranks come first. */
export function quotaProviderOrder(): string[] {
  return [
    "deepseek",
    "moonshot",
    "siliconflow",
    "openrouter",
    "opencode-go",
    "opencode",
  ];
}

export async function fetchQuotaLine(
  account: QuotaAccount,
  fetchImpl: typeof fetch = fetch,
): Promise<QuotaLine> {
  const provider = resolveQuotaProvider(account.provider, account.apiBase);
  const resolved: QuotaAccount = { ...account, provider };
  switch (provider) {
    case "deepseek":
      return deepseekQuota(resolved, fetchImpl);
    case "openrouter":
      return openrouterQuota(resolved, fetchImpl);
    case "moonshot":
      return moonshotQuota(resolved, fetchImpl);
    case "siliconflow":
      return siliconflowQuota(resolved, fetchImpl);
    case "opencode-go":
      return opencodeQuota(resolved, fetchImpl, true);
    case "opencode":
      return opencodeQuota(resolved, fetchImpl, false);
    default:
      return unsupportedQuota(provider);
  }
}

export function sortQuotaLines(
  lines: readonly QuotaLine[],
  mode: QuotaSortMode = "default",
): QuotaLine[] {
  const order = quotaProviderOrder();
  const rank = (provider: string): number => {
    const index = order.indexOf(provider);
    return index < 0 ? order.length : index;
  };
  const sorted = [...lines];
  switch (mode) {
    case "name":
      return sorted.sort((a, b) => a.label.localeCompare(b.label));
    case "balance":
      return sorted.sort((a, b) => {
        const aHas = typeof a.remaining === "number";
        const bHas = typeof b.remaining === "number";
        if (aHas && bHas) {
          return (b.remaining as number) - (a.remaining as number);
        }
        if (aHas !== bHas) return aHas ? -1 : 1;
        return a.label.localeCompare(b.label);
      });
    default:
      return sorted.sort(
        (a, b) =>
          rank(a.provider) - rank(b.provider) || a.label.localeCompare(b.label),
      );
  }
}

export interface FetchQuotasOptions {
  fetchImpl?: typeof fetch;
  sort?: QuotaSortMode;
}

export async function fetchQuotas(
  accounts: readonly QuotaAccount[],
  options: FetchQuotasOptions = {},
): Promise<QuotaLine[]> {
  const fetchImpl = options.fetchImpl ?? fetch;
  const seen = new Set<string>();
  const unique = accounts.filter((account) => {
    const key = resolveQuotaProvider(account.provider, account.apiBase);
    if (seen.has(key)) return false;
    seen.add(key);
    return true;
  });
  const lines = await Promise.all(
    unique.map((account) => fetchQuotaLine(account, fetchImpl)),
  );
  return sortQuotaLines(lines, options.sort ?? "default");
}
