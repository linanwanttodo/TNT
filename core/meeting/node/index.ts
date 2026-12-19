export {
  AcpClient,
  AcpRpcError,
  buildAgentEnv,
  type AcpClientOptions,
} from "./acpClient.js";
export {
  AcpMemberSession,
  createAcpMemberRunner,
  type AcpMemberOptions,
} from "./acpMember.js";
export {
  listKernels,
  parseKernelRegistry,
  probeCommandOnPath,
  resolveKernel,
  validateKernel,
  type KernelConfig,
  type KernelInfo,
} from "./kernels.js";
export { assertPathInScope, ScopeViolation } from "./scope.js";
export {
  WorktreeManager,
  type MemberWorktree,
  type MergePlan,
} from "./worktree.js";
