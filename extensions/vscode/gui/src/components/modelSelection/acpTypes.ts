/**
 * ACP shell types: canonical definitions live in `core/acp/types`
 * (host subtask); this module re-exports them for GUI imports and adds
 * GUI-only constants/derived shapes.
 */
import type {
  AcpConfigOption,
  AcpKernelInfo,
  AcpSessionState,
} from "core/acp/types";

export type { AcpConfigOption, AcpKernelInfo, AcpSessionState };

export type AcpSelectOption = Extract<
  AcpConfigOption,
  { type: "select" }
>["options"][number];

export type AcpSelectOptionItem = Extract<AcpSelectOption, { value: string }>;

export type AcpSelectOptionGroup = Extract<AcpSelectOption, { group: string }>;

export type AcpModesState = NonNullable<AcpSessionState["modes"]>;

/** Push payload for "acp/kernelStateChanged". */
export interface AcpKernelStateChanged {
  sessionId: string;
  configOptions?: AcpConfigOption[];
  modes?: AcpSessionState["modes"];
  notice?: string;
}

/** Id of the built-in TNT kernel. Native is the default for a new session. */
export const NATIVE_KERNEL_ID = "tnt";

export const NATIVE_KERNEL: AcpKernelInfo = {
  id: NATIVE_KERNEL_ID,
  name: "TNT",
  kind: "bundled",
  enabled: true,
  installed: true,
  builtin: true,
};
