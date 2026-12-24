import { currentEngineSessionId } from "../engine/context.js";

import type { TurnUsageSnapshot } from "./usageTelemetry.js";

const turnUsageBySession = new Map<string, TurnUsageSnapshot>();
const lastTurnUsageBySession = new Map<string, TurnUsageSnapshot>();
/**
 * One ledger per delegated agent, keyed by its row dimensions. Parallel
 * dispatches write their own rows here instead of merging into the main turn's
 * ledger, so each agent's spend stays readable apart from the others.
 */
const agentTurnUsage = new Map<string, TurnUsageSnapshot>();

function ledgerSessionKey(): string {
  try {
    return currentEngineSessionId();
  } catch {
    return "";
  }
}

export function emptyRow(): TurnUsageSnapshot {
  return {
    inputTokens: 0,
    outputTokens: 0,
    cacheReadTokens: 0,
    cacheWriteTokens: 0,
    cost: 0,
    rounds: 0,
  };
}

/** A user turn begins; the per-round ledger restarts. */
export function beginTurnUsage(): void {
  turnUsageBySession.set(ledgerSessionKey(), emptyRow());
  agentTurnUsage.clear();
}

/** One provider round inside the turn joins the main row or an agent row. */
export function addTurnRound(
  agentKey: string | undefined,
  update: (row: TurnUsageSnapshot) => TurnUsageSnapshot,
): void {
  if (agentKey) {
    agentTurnUsage.set(
      agentKey,
      update(agentTurnUsage.get(agentKey) ?? emptyRow()),
    );
    return;
  }
  const sessionKey = ledgerSessionKey();
  turnUsageBySession.set(
    sessionKey,
    update(turnUsageBySession.get(sessionKey) ?? emptyRow()),
  );
}

export function agentRowKeyOf(dims: {
  agentType?: string;
  sessionId?: string;
}): string | undefined {
  if (dims.agentType === undefined && dims.sessionId === undefined) {
    return undefined;
  }
  return `${dims.agentType ?? ""}|${dims.sessionId ?? ""}`;
}

/** The turn ended; the ledger is read once and cleared. */
export function endTurnUsage(): TurnUsageSnapshot | null {
  const sessionKey = ledgerSessionKey();
  const snapshot = turnUsageBySession.get(sessionKey) ?? null;
  turnUsageBySession.delete(sessionKey);
  if (snapshot) lastTurnUsageBySession.set(sessionKey, snapshot);
  return snapshot;
}

/** The running turn's ledger, for a surface that renders it while it streams. */
export function peekTurnUsage(): TurnUsageSnapshot | null {
  return turnUsageBySession.get(ledgerSessionKey()) ?? null;
}

/** Every ledger row that has recorded at least one round. */
export function peekTurnUsageRows(): TurnUsageSnapshot[] {
  const rows: TurnUsageSnapshot[] = [];
  const turnUsage = turnUsageBySession.get(ledgerSessionKey());
  if (turnUsage && turnUsage.rounds > 0) {
    rows.push(turnUsage);
  }
  rows.push(...agentTurnUsage.values());
  return rows;
}

/** The last turn's closed ledger, for a footer that keeps showing its cost. */
export function getLastTurnUsage(): TurnUsageSnapshot | null {
  return lastTurnUsageBySession.get(ledgerSessionKey()) ?? null;
}
