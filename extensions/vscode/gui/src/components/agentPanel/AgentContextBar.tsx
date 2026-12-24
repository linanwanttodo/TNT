import {
  CheckIcon,
  ChevronDownIcon,
  ComputerDesktopIcon,
  FolderIcon,
  MagnifyingGlassIcon,
  PlusIcon,
} from "@heroicons/react/24/outline";
import type {
  AgentPanelBranches,
  AgentPanelContext,
} from "core/protocol/coreWebview";
import {
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { IdeMessengerContext } from "../../context/IdeMessenger";
import { useTranslation } from "../../i18n";

type MenuKind = "workspace" | "branch" | "machine" | null;

function BranchIcon({ className }: { className: string }) {
  return (
    <svg
      className={className}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.5}
      aria-hidden="true"
    >
      <path
        strokeLinecap="round"
        strokeLinejoin="round"
        d="M6 3v12m0 0a3 3 0 100 6 3 3 0 000-6zm0-6a3 3 0 100-6 3 3 0 000 6zm12 0a3 3 0 100-6 3 3 0 000 6zm0 0v3a3 3 0 01-3 3h-3"
      />
    </svg>
  );
}

function baseName(path: string): string {
  const trimmed = path.replace(/[\\/]+$/, "");
  const segments = trimmed.split(/[\\/]/);
  return segments[segments.length - 1] || trimmed;
}

export function AgentContextBar(props: { compact?: boolean }) {
  const { t } = useTranslation();
  const ideMessenger = useContext(IdeMessengerContext);
  const rootRef = useRef<HTMLDivElement>(null);
  const [context, setContext] = useState<AgentPanelContext | undefined>();
  const [open, setOpen] = useState<MenuKind>(null);
  const [branches, setBranches] = useState<AgentPanelBranches>({
    branches: [],
  });
  const [branchQuery, setBranchQuery] = useState("");
  const [creating, setCreating] = useState(false);
  const [newBranchName, setNewBranchName] = useState("");
  const [error, setError] = useState<string | undefined>();

  useEffect(() => {
    let cancelled = false;
    ideMessenger
      .request("agentPanel/context", undefined)
      .then((result) => {
        if (!cancelled && result.status === "success" && result.content) {
          setContext(result.content);
        }
      })
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
  }, [ideMessenger]);

  useEffect(() => {
    if (!open) {
      return;
    }
    const onPointerDown = (event: PointerEvent) => {
      if (!rootRef.current?.contains(event.target as Node)) {
        setOpen(null);
      }
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        setOpen(null);
      }
    };
    document.addEventListener("pointerdown", onPointerDown);
    document.addEventListener("keydown", onKeyDown);
    return () => {
      document.removeEventListener("pointerdown", onPointerDown);
      document.removeEventListener("keydown", onKeyDown);
    };
  }, [open]);

  const applyBranches = useCallback((next: AgentPanelBranches) => {
    setBranches(next);
    setContext((previous) =>
      previous
        ? { ...previous, branch: next.current ?? previous.branch }
        : previous,
    );
  }, []);

  const openMenu = useCallback(
    async (kind: Exclude<MenuKind, null>) => {
      setError(undefined);
      if (open === kind) {
        setOpen(null);
        return;
      }
      setOpen(kind);
      if (kind === "branch") {
        setBranchQuery("");
        setCreating(false);
        setNewBranchName("");
        const result = await ideMessenger.request(
          "agentPanel/branches",
          undefined,
        );
        if (result.status === "success" && result.content) {
          applyBranches(result.content);
        }
      }
    },
    [applyBranches, ideMessenger, open],
  );

  const checkoutBranch = useCallback(
    async (name: string) => {
      setError(undefined);
      const result = await ideMessenger.request("agentPanel/checkoutBranch", {
        name,
      });
      if (result.status === "success" && result.content) {
        applyBranches(result.content);
        setOpen(null);
      } else {
        setError(
          result.status === "error"
            ? (result.error ?? t("agentPanel.branchCheckoutFailed"))
            : t("agentPanel.branchCheckoutFailed"),
        );
      }
    },
    [applyBranches, ideMessenger, t],
  );

  const createBranch = useCallback(async () => {
    const name = newBranchName.trim();
    if (!name) {
      return;
    }
    setError(undefined);
    const result = await ideMessenger.request("agentPanel/createBranch", {
      name,
    });
    if (result.status === "success" && result.content) {
      applyBranches(result.content);
      setOpen(null);
      setCreating(false);
      setNewBranchName("");
    } else {
      setError(
        result.status === "error"
          ? (result.error ?? t("agentPanel.branchCreateFailed"))
          : t("agentPanel.branchCreateFailed"),
      );
    }
  }, [applyBranches, ideMessenger, newBranchName, t]);

  const filteredBranches = useMemo(() => {
    const query = branchQuery.trim().toLowerCase();
    const list = branches.branches.filter(
      (branch) => !query || branch.toLowerCase().includes(query),
    );
    // Keep the current branch on top even when the list is long.
    return list.sort((a, b) =>
      a === branches.current ? -1 : b === branches.current ? 1 : 0,
    );
  }, [branchQuery, branches]);

  const machineLabel =
    context?.machine === "remote"
      ? t("agentPanel.remoteMachine")
      : t("agentPanel.localMachine");
  const workspaceLabel = context?.workspaceName || t("agentPanel.noWorkspace");
  const branchLabel = context?.branch || t("agentPanel.noBranch");

  return (
    <div className="agent-editor-meta" ref={rootRef}>
      {!props.compact && (
        <div className="agent-editor-meta-wrap">
          <button
            type="button"
            className="agent-editor-meta-item"
            data-open={open === "workspace"}
            onClick={() => void openMenu("workspace")}
          >
            <FolderIcon className="h-3.5 w-3.5" aria-hidden="true" />
            <span className="agent-editor-meta-label">{workspaceLabel}</span>
            <ChevronDownIcon className="h-2.5 w-2.5" aria-hidden="true" />
          </button>
          {open === "workspace" && (
            <div className="agent-popover agent-editor-meta-popover">
              <div className="agent-menu-heading">
                {t("agentPanel.workspace")}
              </div>
              {(context?.workspaces ?? []).map((path) => (
                <div
                  key={path}
                  className="agent-menu-item agent-editor-meta-row"
                >
                  <span className="agent-editor-meta-row-main">
                    {path === context?.workspacePath && (
                      <CheckIcon
                        className="agent-editor-meta-check"
                        aria-hidden="true"
                      />
                    )}
                    <span className="agent-editor-meta-row-text" title={path}>
                      {baseName(path)}
                    </span>
                  </span>
                </div>
              ))}
            </div>
          )}
        </div>
      )}
      <div className="agent-editor-meta-wrap">
        <button
          type="button"
          className="agent-editor-meta-item"
          data-open={open === "branch"}
          onClick={() => void openMenu("branch")}
        >
          <BranchIcon className="h-3.5 w-3.5" />
          <span className="agent-editor-meta-label">{branchLabel}</span>
          <ChevronDownIcon className="h-2.5 w-2.5" aria-hidden="true" />
        </button>
        {open === "branch" && (
          <div className="agent-popover agent-editor-meta-popover agent-editor-branch-popover">
            <label className="agent-search-row">
              <MagnifyingGlassIcon className="h-3.5 w-3.5" />
              <input
                autoFocus
                placeholder={t("agentPanel.searchBranches")}
                value={branchQuery}
                onChange={(event) => setBranchQuery(event.target.value)}
                onKeyDown={(event) => event.stopPropagation()}
              />
            </label>
            <div className="agent-editor-branch-list">
              {filteredBranches.map((branch) => {
                const current = branch === branches.current;
                return (
                  <button
                    key={branch}
                    type="button"
                    className="agent-menu-item agent-editor-branch-row"
                    onClick={() => void checkoutBranch(branch)}
                  >
                    <span className="agent-editor-meta-row-main">
                      {current && (
                        <CheckIcon
                          className="agent-editor-meta-check"
                          aria-hidden="true"
                        />
                      )}
                      <span className="agent-editor-meta-row-text">
                        {branch}
                      </span>
                    </span>
                  </button>
                );
              })}
            </div>
            {error && (
              <div className="agent-editor-branch-error" role="alert">
                {error}
              </div>
            )}
            <div className="agent-menu-sep" />
            {creating ? (
              <div className="agent-editor-branch-create">
                <input
                  autoFocus
                  className="agent-editor-branch-input"
                  placeholder={t("agentPanel.newBranchName")}
                  value={newBranchName}
                  onChange={(event) => setNewBranchName(event.target.value)}
                  onKeyDown={(event) => {
                    event.stopPropagation();
                    if (event.key === "Enter") {
                      void createBranch();
                    } else if (event.key === "Escape") {
                      setCreating(false);
                      setOpen(null);
                    }
                  }}
                />
                <button
                  type="button"
                  className="agent-editor-branch-submit"
                  onClick={() => void createBranch()}
                  disabled={!newBranchName.trim()}
                >
                  {t("agentPanel.createBranch")}
                </button>
              </div>
            ) : (
              <button
                type="button"
                className="agent-menu-item agent-editor-branch-create-row"
                onClick={() => setCreating(true)}
              >
                <span className="agent-editor-meta-row-main">
                  <PlusIcon className="h-3.5 w-3.5" aria-hidden="true" />
                  <span className="agent-editor-meta-row-text">
                    {t("agentPanel.createBranch")}
                  </span>
                </span>
              </button>
            )}
          </div>
        )}
      </div>

      <div className="agent-editor-meta-wrap">
        <button
          type="button"
          className="agent-editor-meta-item"
          data-open={open === "machine"}
          onClick={() => void openMenu("machine")}
        >
          <ComputerDesktopIcon className="h-3.5 w-3.5" aria-hidden="true" />
          <span className="agent-editor-meta-label">{machineLabel}</span>
          <ChevronDownIcon className="h-2.5 w-2.5" aria-hidden="true" />
        </button>
        {open === "machine" && (
          <div className="agent-popover agent-editor-meta-popover">
            <div className="agent-menu-heading">{t("agentPanel.machine")}</div>
            <div
              className="agent-menu-item agent-editor-meta-row"
              data-active="true"
            >
              <span className="agent-editor-meta-row-main">
                <CheckIcon
                  className="agent-editor-meta-check"
                  aria-hidden="true"
                />
                <span className="agent-editor-meta-row-text">
                  {machineLabel}
                </span>
              </span>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
