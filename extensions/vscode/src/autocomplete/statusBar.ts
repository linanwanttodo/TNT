import { ILLM } from "core";
import { EXTENSION_NAME } from "core/util/constants";
import * as vscode from "vscode";

import { Battery } from "../util/battery";
import { getMetaKeyLabel } from "../util/util";
import {
  TNT_WORKSPACE_KEY,
  getTntWorkspaceConfig,
} from "../util/workspaceConfig";

export enum StatusBarStatus {
  Disabled,
  Enabled,
  Paused,
}

export const quickPickStatusText = (status: StatusBarStatus | undefined) => {
  switch (status) {
    case undefined:
    case StatusBarStatus.Disabled:
      return "$(circle-slash) Disable autocomplete";
    case StatusBarStatus.Enabled:
      return "$(check) Enable autocomplete";
    case StatusBarStatus.Paused:
      return "$(debug-pause) Pause autocomplete";
  }
};

export const getStatusBarStatusFromQuickPickItemLabel = (
  label: string,
): StatusBarStatus | undefined => {
  switch (label) {
    case "$(circle-slash) Disable autocomplete":
      return StatusBarStatus.Disabled;
    case "$(check) Enable autocomplete":
      return StatusBarStatus.Enabled;
    case "$(debug-pause) Pause autocomplete":
      return StatusBarStatus.Paused;
    default:
      return undefined;
  }
};

/**
 * 补全模型可用状态：undefined 表示尚未判定（不显示警告），
 * available=false 时状态栏明确提示无补全模型，而不是假装已启用。
 */
export interface FimModelStatus {
  available: boolean;
  /** 不可用原因，如指定的 models.fim title 未找到。 */
  reason?: string;
  modelTitle?: string;
}

let fimModelStatus: FimModelStatus | undefined = undefined;

function fimModelUnavailable(status: StatusBarStatus | undefined): boolean {
  return (
    fimModelStatus !== undefined &&
    !fimModelStatus.available &&
    status !== StatusBarStatus.Disabled
  );
}

const statusBarItemText = (
  status: StatusBarStatus | undefined,
  loading?: boolean,
  error?: boolean,
) => {
  if (error) {
    return "$(alert) TNT (config error)";
  }

  if (fimModelUnavailable(status) && !loading) {
    return "$(warning) TNT 无补全模型";
  }

  let text: string;
  switch (status) {
    case undefined:
      if (loading) {
        text = "$(loading~spin) TNT";
      } else {
        text = "TNT";
      }
      break;
    case StatusBarStatus.Disabled:
      text = "$(circle-slash) TNT";
      break;
    case StatusBarStatus.Enabled:
      text = "$(check) TNT";
      break;
    case StatusBarStatus.Paused:
      text = "$(debug-pause) TNT";
      break;
    default:
      text = "TNT";
  }

  // Append Next Edit indicator if enabled.
  const config = vscode.workspace.getConfiguration(EXTENSION_NAME);
  const nextEditEnabled = config.get<boolean>("enableNextEdit") ?? false;
  if (nextEditEnabled) {
    text += " (NE)";
  }

  return text;
};

const statusBarItemTooltip = (status: StatusBarStatus | undefined) => {
  if (fimModelUnavailable(status)) {
    const reason = fimModelStatus?.reason
      ? `${fimModelStatus.reason}\n`
      : "尚未配置行内补全模型。\n";
    return `${reason}点击打开模型配置页，为 autocomplete 角色选择模型，或检查 tnt.models.fim 设置。`;
  }
  switch (status) {
    case undefined:
    case StatusBarStatus.Disabled:
      return "Click to enable tab autocomplete";
    case StatusBarStatus.Enabled:
      const config = vscode.workspace.getConfiguration(EXTENSION_NAME);
      const nextEditEnabled = config.get<boolean>("enableNextEdit") ?? false;
      return nextEditEnabled
        ? "Next Edit is enabled"
        : "Tab autocomplete is enabled";
    case StatusBarStatus.Paused:
      return "Tab autocomplete is paused";
  }
};

let statusBarStatus: StatusBarStatus | undefined = undefined;
let statusBarItem: vscode.StatusBarItem | undefined = undefined;
let statusBarFalseTimeout: NodeJS.Timeout | undefined = undefined;
let statusBarError: boolean = false;
let configListenerRegistered = false;

export function stopStatusBarLoading() {
  statusBarFalseTimeout = setTimeout(() => {
    // 保留当前启用/禁用/暂停状态，只结束 loading 展示。
    setupStatusBar(undefined, false);
  }, 100);
}

/**
 * 更新补全模型可用状态并立即刷新状态栏。
 * 配置变化（模型列表、models.fim、启用开关）后由宿主调用。
 */
export function setFimModelStatus(status: FimModelStatus | undefined) {
  fimModelStatus = status;
  if (statusBarItem) {
    setupStatusBar(undefined, false);
  }
}

export function getFimModelStatus(): FimModelStatus | undefined {
  return fimModelStatus;
}

/**
 * TODO: We should clean up how status bar is handled.
 * Ideally, there should be a single 'status' value without
 * 'loading' and 'error' booleans.
 */
export function setupStatusBar(
  status: StatusBarStatus | undefined,
  loading?: boolean,
  error?: boolean,
) {
  if (loading !== false) {
    clearTimeout(statusBarFalseTimeout);
    statusBarFalseTimeout = undefined;
  }

  // If statusBarItem hasn't been defined yet, create it
  if (!statusBarItem) {
    statusBarItem = vscode.window.createStatusBarItem(
      vscode.StatusBarAlignment.Right,
    );
  }

  if (error !== undefined) {
    statusBarError = error;

    if (status === undefined) {
      status = statusBarStatus;
    }

    if (loading === undefined) {
      loading = loading;
    }
  }

  const effectiveStatus = status ?? statusBarStatus;
  statusBarItem.text = statusBarItemText(
    effectiveStatus,
    loading,
    statusBarError,
  );
  statusBarItem.tooltip = statusBarItemTooltip(effectiveStatus);
  // 无补全模型时点击直接去模型配置页，其余情况打开补全菜单。
  statusBarItem.command =
    !statusBarError && fimModelUnavailable(effectiveStatus)
      ? "tnt.openConfigPage"
      : "tnt.openTabAutocompleteConfigMenu";

  statusBarItem.show();
  if (status !== undefined) {
    statusBarStatus = status;
  }

  // Guard: only register this listener once. Previously it was registered on
  // every setupStatusBar() call, causing unbounded listener accumulation.
  if (!configListenerRegistered) {
    configListenerRegistered = true;
    vscode.workspace.onDidChangeConfiguration((event) => {
      if (event.affectsConfiguration(TNT_WORKSPACE_KEY)) {
        const enabled = getTntWorkspaceConfig().get<boolean>(
          "enableTabAutocomplete",
        );
        if (enabled && statusBarStatus === StatusBarStatus.Paused) {
          return;
        }
        setupStatusBar(
          enabled ? StatusBarStatus.Enabled : StatusBarStatus.Disabled,
        );
      }
    });
  }
}

export function getStatusBarStatus(): StatusBarStatus | undefined {
  return statusBarStatus;
}

export function monitorBatteryChanges(battery: Battery): vscode.Disposable {
  return battery.onChangeAC((acConnected: boolean) => {
    const config = vscode.workspace.getConfiguration(EXTENSION_NAME);
    const enabled = config.get<boolean>("enableTabAutocomplete");
    if (!!enabled) {
      const pauseOnBattery = config.get<boolean>(
        "pauseTabAutocompleteOnBattery",
      );
      setupStatusBar(
        acConnected || !pauseOnBattery
          ? StatusBarStatus.Enabled
          : StatusBarStatus.Paused,
      );
    }
  });
}

export function getAutocompleteStatusBarDescription(
  selected: string | undefined,
  { title, apiKey, providerName }: ILLM,
): string | undefined {
  if (title !== selected) {
    return undefined;
  }

  let description = "Current autocomplete model";

  // Only set for Mistral since our default config includes Codestral without
  // an API key
  if ((apiKey === undefined || apiKey === "") && providerName === "mistral") {
    description += " (Missing API key)";
  }

  return description;
}

export function getAutocompleteStatusBarTitle(
  selected: string | undefined,
  { title }: ILLM,
): string {
  if (!title) {
    return "Unnamed Model";
  }

  if (title === selected) {
    return `$(check) ${title}`;
  }

  return title;
}

const USE_FIM_MENU_ITEM_LABEL = "$(export) Use FIM autocomplete over Next Edit";
const USE_NEXT_EDIT_MENU_ITEM_LABEL =
  "$(sparkle) Use Next Edit over FIM autocomplete";

// Shows what items get rendered in the autocomplete menu.
export function getNextEditMenuItems(
  currentStatus: StatusBarStatus | undefined,
  nextEditEnabled: boolean,
): vscode.QuickPickItem[] {
  if (currentStatus !== StatusBarStatus.Enabled) return [];

  return [
    {
      label: nextEditEnabled
        ? USE_FIM_MENU_ITEM_LABEL
        : USE_NEXT_EDIT_MENU_ITEM_LABEL,
      description: getMetaKeyLabel() + " + K, " + getMetaKeyLabel() + " + N",
    },
  ];
}

// Checks if the current selected option is a Next Edit toggle label.
export function isNextEditToggleLabel(label: string): boolean {
  return (
    label === USE_FIM_MENU_ITEM_LABEL || label === USE_NEXT_EDIT_MENU_ITEM_LABEL
  );
}

// Updates the config once Next Edit is toggled.
export function handleNextEditToggle(
  label: string,
  config: vscode.WorkspaceConfiguration,
) {
  const isEnabling = label === USE_NEXT_EDIT_MENU_ITEM_LABEL;

  config.update(
    "enableNextEdit",
    isEnabling,
    vscode.ConfigurationTarget.Global,
  );
}
