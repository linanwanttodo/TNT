import { useContext, useEffect, useState } from "react";
import { KernelIcon } from "../../../components/icons/kernelIcons";
import {
  listKernels,
  manageKernel,
} from "../../../components/modelSelection/acpClient";
import type { AcpKernelInfo } from "../../../components/modelSelection/acpTypes";
import { IdeMessengerContext } from "../../../context/IdeMessenger";
import { translate } from "../../../i18n";
import { useAppDispatch, useAppSelector } from "../../../redux/hooks";
import { setKernels } from "../../../redux/slices/sessionSlice";
import { SettingsRow } from "../components/SettingsRow";
import { SettingsSwitch } from "../components/SettingsControls";

/**
 * ACP kernel management, mounted at the end of the Models settings tab
 * (the default, most reachable settings surface). Lists native + external
 * kernels, toggles enablement, adds custom kernels, removes non-builtin
 * ones. All changes go through acp/manageKernel and re-render from the
 * returned list; failures are shown, not swallowed.
 */
export function AcpKernelsSection() {
  const dispatch = useAppDispatch();
  const ideMessenger = useContext(IdeMessengerContext);
  const kernels = useAppSelector((state) => state.session.kernels);
  const [error, setError] = useState<string | null>(null);
  const [name, setName] = useState("");
  const [command, setCommand] = useState("");
  const [args, setArgs] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    listKernels(ideMessenger)
      .then(({ kernels: fresh }) => dispatch(setKernels(fresh)))
      .catch((e) =>
        setError(
          translate("acp.manageError", {
            error: e instanceof Error ? e.message : String(e),
          }),
        ),
      );
  }, [ideMessenger, dispatch]);

  const run = async (input: Parameters<typeof manageKernel>[1]) => {
    setBusy(true);
    setError(null);
    try {
      const { kernels: fresh } = await manageKernel(ideMessenger, input);
      dispatch(setKernels(fresh));
      return true;
    } catch (e) {
      setError(
        translate("acp.manageError", {
          error: e instanceof Error ? e.message : String(e),
        }),
      );
      return false;
    } finally {
      setBusy(false);
    }
  };

  const addKernel = async () => {
    if (!name.trim() || !command.trim()) {
      return;
    }
    const ok = await run({
      action: "add",
      kernel: {
        id: name
          .trim()
          .toLowerCase()
          .replace(/[^a-z0-9]+/g, "-")
          .replace(/^-+|-+$/g, ""),
        name: name.trim(),
        command: command.trim(),
        args: args.trim() ? args.trim().split(/\s+/) : undefined,
      },
    });
    if (ok) {
      setName("");
      setCommand("");
      setArgs("");
    }
  };

  const kernelDescription = (kernel: AcpKernelInfo) => {
    const parts: string[] = [];
    if (kernel.kind === "native" || kernel.kind === "bundled") {
      parts.push(translate("model.kernelNativeDesc"));
    } else if (kernel.command) {
      parts.push([kernel.command, ...(kernel.args ?? [])].join(" "));
    }
    if (kernel.builtin) {
      parts.push(translate("acp.builtin"));
    }
    if (kernel.source) {
      parts.push(translate("acp.fromSource", { source: kernel.source }));
    }
    if (!kernel.installed) {
      parts.push(kernel.installHint ?? translate("model.kernelNotInstalled"));
    }
    return parts.join(" · ");
  };

  const inputClass = "agent-search-row !m-0 flex-1 [&>input]:w-full";

  return (
    <>
      <h2 className="agent-settings-heading">{translate("acp.kernels")}</h2>
      <div className="agent-settings-group">
        <div className="agent-selector-note">
          {translate("acp.kernelsDesc")}
        </div>
        {kernels.map((kernel) => (
          <SettingsRow
            key={kernel.id}
            title={kernel.name}
            description={kernelDescription(kernel)}
          >
            <span className="flex items-center gap-2">
              <KernelIcon
                kernelId={kernel.id}
                name={kernel.name}
                command={kernel.command}
                args={kernel.args}
                size={18}
              />
              {!kernel.builtin && !kernel.source && (
                <button
                  type="button"
                  className="agent-selector-back"
                  disabled={busy}
                  onClick={() =>
                    void run({ action: "remove", kernelId: kernel.id })
                  }
                >
                  {translate("acp.remove")}
                </button>
              )}
              <SettingsSwitch
                checked={kernel.enabled}
                label={`${translate("acp.enabled")} ${kernel.name}`}
                disabled={
                  busy || kernel.kind === "native" || kernel.kind === "bundled"
                }
                onChange={(enabled) =>
                  void run({
                    action: "setEnabled",
                    kernelId: kernel.id,
                    enabled,
                  })
                }
              />
            </span>
          </SettingsRow>
        ))}

        <div className="agent-selector-note">{translate("acp.addKernel")}</div>
        <div className="flex flex-wrap items-center gap-2 px-2 pb-2">
          <label className={inputClass}>
            <input
              aria-label={translate("acp.kernelName")}
              placeholder={translate("acp.kernelName")}
              value={name}
              onChange={(e) => setName(e.target.value)}
            />
          </label>
          <label className={inputClass}>
            <input
              aria-label={translate("acp.kernelCommand")}
              placeholder={translate("acp.kernelCommand")}
              value={command}
              onChange={(e) => setCommand(e.target.value)}
            />
          </label>
          <label className={inputClass}>
            <input
              aria-label={translate("acp.kernelArgs")}
              placeholder={translate("acp.kernelArgs")}
              value={args}
              onChange={(e) => setArgs(e.target.value)}
            />
          </label>
          <button
            type="button"
            className="agent-pill"
            disabled={busy || !name.trim() || !command.trim()}
            onClick={() => void addKernel()}
          >
            {translate("acp.add")}
          </button>
        </div>
        {error && <div className="agent-selector-error">{error}</div>}
      </div>
    </>
  );
}
