import type { IIdeMessenger } from "../../context/IdeMessenger";
import type {
  AcpConfigOption,
  AcpKernelInfo,
  AcpModesState,
  AcpSessionState,
} from "./acpTypes";

/**
 * Typed wrappers over the `acp/*` webview messages (contract in
 * `core/protocol/coreWebview.ts`, types in `core/acp/types`).
 * Every helper throws on an error response so callers surface the failure
 * instead of pretending the kernel switched.
 */

async function acpRequest<T>(
  messenger: IIdeMessenger,
  messageType:
    | "acp/listKernels"
    | "acp/openSession"
    | "acp/setConfigOption"
    | "acp/setMode"
    | "acp/closeSession"
    | "acp/manageKernel",
  data: unknown,
): Promise<T> {
  const result = await messenger.request(messageType, data as never);
  if (result.status === "error") {
    throw new Error(result.error);
  }
  return result.content as T;
}

export function listKernels(
  messenger: IIdeMessenger,
): Promise<{ kernels: AcpKernelInfo[] }> {
  return acpRequest(messenger, "acp/listKernels", undefined);
}

export function openAcpSession(
  messenger: IIdeMessenger,
  sessionId: string,
  kernelId: string,
  locked?: boolean,
): Promise<AcpSessionState> {
  return acpRequest(messenger, "acp/openSession", {
    sessionId,
    kernelId,
    locked,
  });
}

export function setAcpConfigOption(
  messenger: IIdeMessenger,
  sessionId: string,
  configId: string,
  value: string | boolean,
): Promise<{ configOptions: AcpConfigOption[] }> {
  return acpRequest(messenger, "acp/setConfigOption", {
    sessionId,
    configId,
    value,
  });
}

export function setAcpMode(
  messenger: IIdeMessenger,
  sessionId: string,
  modeId: string,
): Promise<{ modes: AcpModesState | null | undefined }> {
  return acpRequest(messenger, "acp/setMode", { sessionId, modeId });
}

export function closeAcpSession(
  messenger: IIdeMessenger,
  sessionId: string,
): Promise<void> {
  return acpRequest(messenger, "acp/closeSession", { sessionId });
}

export interface ManageKernelInput {
  action: "add" | "remove" | "setEnabled";
  kernel?: {
    id: string;
    name: string;
    command: string;
    args?: string[];
    env?: Record<string, string>;
  };
  kernelId?: string;
  enabled?: boolean;
}

export function manageKernel(
  messenger: IIdeMessenger,
  input: ManageKernelInput,
): Promise<{ kernels: AcpKernelInfo[] }> {
  return acpRequest(messenger, "acp/manageKernel", input);
}
