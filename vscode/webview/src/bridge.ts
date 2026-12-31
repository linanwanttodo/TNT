import type { HostMessage, WebviewMessage } from "@shared/protocol"
import { createMockBridge } from "./mock"

export interface Bridge {
  post(message: WebviewMessage): void
  onMessage(listener: (message: HostMessage) => void): () => void
}

declare function acquireVsCodeApi(): {
  postMessage(message: unknown): void
  getState(): unknown
  setState(state: unknown): void
}

function createVsCodeBridge(): Bridge {
  const api = acquireVsCodeApi()
  const listeners = new Set<(message: HostMessage) => void>()
  window.addEventListener("message", (event) => {
    const message = event.data as HostMessage
    if (!message || typeof message !== "object") return
    for (const listener of listeners) listener(message)
  })
  return {
    post(message) {
      api.postMessage(message)
    },
    onMessage(listener) {
      listeners.add(listener)
      return () => listeners.delete(listener)
    },
  }
}

function createBridge(): Bridge {
  if (typeof acquireVsCodeApi === "function") return createVsCodeBridge()
  return createMockBridge()
}

export const bridge = createBridge()
