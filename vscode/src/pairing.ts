import type { PairedDevice, PairingCode, PairingCodeStatus, PairingStatus } from "../shared/protocol"

const PAIRING_PATH = "/link-pair/v0/pairing"
const DEVICES_PATH = "/link-pair/v0/devices"

function endpoint(serverUrl: string, path: string): string {
  return serverUrl.trim().replace(/\/+$/, "") + path
}

async function readJson(response: Response): Promise<Record<string, unknown> | undefined> {
  const text = await response.text()
  if (!text) return undefined
  try {
    const parsed: unknown = JSON.parse(text)
    return parsed && typeof parsed === "object" ? (parsed as Record<string, unknown>) : undefined
  } catch {
    return undefined
  }
}

function fail(response: Response, body: Record<string, unknown> | undefined): never {
  const detail = typeof body?.error === "string" ? body.error : response.statusText || `HTTP ${response.status}`
  throw new Error(detail)
}

function toDevice(raw: unknown): PairedDevice | undefined {
  if (!raw || typeof raw !== "object") return undefined
  const entry = raw as Record<string, unknown>
  const id = typeof entry.id === "string" ? entry.id : typeof entry.deviceId === "string" ? entry.deviceId : ""
  if (!id) return undefined
  return {
    id,
    displayName: typeof entry.displayName === "string" && entry.displayName ? entry.displayName : id,
    platform: typeof entry.platform === "string" && entry.platform ? entry.platform : "unknown",
    pairedAt: typeof entry.pairedAt === "number" ? entry.pairedAt : 0,
    lastSeen: typeof entry.lastSeen === "number" ? entry.lastSeen : 0,
  }
}

export async function createPairingCode(serverUrl: string, hostId?: string): Promise<PairingCode> {
  const response = await fetch(endpoint(serverUrl, PAIRING_PATH), {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(hostId ? { hostId } : {}),
  })
  const body = await readJson(response)
  if (!response.ok) fail(response, body)
  const expiresInSeconds = typeof body?.expiresInSeconds === "number" ? body.expiresInSeconds : 300
  if (typeof body?.code !== "string" || typeof body?.qrPayload !== "string") {
    throw new Error("Relay returned an invalid pairing response")
  }
  return {
    code: body.code,
    expiresAt:
      typeof body.expiresAt === "string"
        ? body.expiresAt
        : new Date(Date.now() + expiresInSeconds * 1000).toISOString(),
    expiresInSeconds,
    relayUrl: typeof body.relayUrl === "string" ? body.relayUrl : "",
    qrPayload: body.qrPayload,
  }
}

export async function getPairingStatus(serverUrl: string, code: string): Promise<PairingStatus> {
  const url = `${endpoint(serverUrl, PAIRING_PATH)}?code=${encodeURIComponent(code)}`
  const response = await fetch(url)
  const body = await readJson(response)
  if (response.status === 404) return { code, status: "expired", expiresInSeconds: 0 }
  if (!response.ok) fail(response, body)
  const raw = body?.status
  const status: PairingCodeStatus = raw === "paired" || raw === "scanned" || raw === "expired" ? raw : "pending"
  return {
    code: typeof body?.code === "string" ? body.code : code,
    status,
    expiresInSeconds: typeof body?.expiresInSeconds === "number" ? body.expiresInSeconds : 0,
    deviceId: typeof body?.deviceId === "string" ? body.deviceId : undefined,
  }
}

export async function listPairedDevices(serverUrl: string): Promise<PairedDevice[]> {
  const response = await fetch(endpoint(serverUrl, DEVICES_PATH))
  const body = await readJson(response)
  if (!response.ok) fail(response, body)
  const raw = Array.isArray(body?.devices) ? body.devices : []
  return raw.map(toDevice).filter((device): device is PairedDevice => Boolean(device))
}

export async function removePairedDevice(serverUrl: string, deviceId: string): Promise<void> {
  const response = await fetch(endpoint(serverUrl, `${DEVICES_PATH}/${encodeURIComponent(deviceId)}`), {
    method: "DELETE",
  })
  const body = await readJson(response)
  if (!response.ok) fail(response, body)
}
