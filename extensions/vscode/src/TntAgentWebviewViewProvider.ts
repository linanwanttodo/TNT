import * as vscode from "vscode";

import { getActiveSurface } from "./agentWindow/agentWindowState";
import { getTheme } from "./util/getTheme";
import { getExtensionVersion, getvsCodeUriScheme } from "./util/util";
import { getExtensionUri, getNonce, getUniqueId } from "./util/vscode";
import { VsCodeWebviewProtocol } from "./webviewProtocol";

import type { FileEdit } from "core";

export class TntAgentWebviewViewProvider implements vscode.WebviewViewProvider {
  public static readonly viewType = "tnt.tntAgentView";
  public webviewProtocol: VsCodeWebviewProtocol;

  public get isReady(): boolean {
    return !!this.webview;
  }

  resolveWebviewView(
    webviewView: vscode.WebviewView,
    _context: vscode.WebviewViewResolveContext,
    _token: vscode.CancellationToken,
  ): void | Thenable<void> {
    this._webviewView = webviewView;
    this._webview = webviewView.webview;
    // While the Agent window is open it owns the shared protocol;
    // re-resolving the sidebar view must not steal it back (that would
    // leave the Agent panel dead and let the sidebar write sessions the
    // panel is displaying). The sidebar webview is remembered and
    // reattached when the panel closes.
    const agentWindowOwnsProtocol = getActiveSurface() === "agentWindow";
    if (!agentWindowOwnsProtocol) {
      this.webviewProtocol.attach(webviewView.webview, "primary", "sidebar");
    }
    webviewView.webview.html = this.getSidebarContent(
      this.extensionContext,
      webviewView,
      undefined,
      undefined,
      false,
      "sidebar",
      !agentWindowOwnsProtocol,
    );
  }

  private _webview?: vscode.Webview;
  private _webviewView?: vscode.WebviewView;

  get isVisible() {
    return this._webviewView?.visible;
  }

  get webview() {
    return this._webview;
  }

  public resetWebviewProtocolWebview(): void {
    if (!this._webview) {
      console.warn("no webview found during reset");
      return;
    }
    this.webviewProtocol.attach(this._webview, "primary", "sidebar");
  }

  sendMainUserInput(input: string) {
    this.webview?.postMessage({
      type: "userInput",
      input,
    });
  }

  constructor(
    private readonly windowId: string,
    private readonly extensionContext: vscode.ExtensionContext,
  ) {
    this.webviewProtocol = new VsCodeWebviewProtocol();
    // One theme listener for the provider's lifetime; broadcast so the
    // editor settings panel follows theme changes too.
    extensionContext.subscriptions.push(
      vscode.workspace.onDidChangeConfiguration((e) => {
        if (
          e.affectsConfiguration("workbench.colorTheme") ||
          e.affectsConfiguration("window.autoDetectColorScheme") ||
          e.affectsConfiguration("window.autoDetectHighContrast") ||
          e.affectsConfiguration("workbench.preferredDarkColorTheme") ||
          e.affectsConfiguration("workbench.preferredLightColorTheme") ||
          e.affectsConfiguration("workbench.preferredHighContrastColorTheme") ||
          e.affectsConfiguration(
            "workbench.preferredHighContrastLightColorTheme",
          )
        ) {
          this.webviewProtocol.broadcast("setTheme", { theme: getTheme() });
        }
      }),
    );
  }

  getSidebarContent(
    context: vscode.ExtensionContext | undefined,
    panel: vscode.WebviewPanel | vscode.WebviewView,
    page: string | undefined = undefined,
    edits: FileEdit[] | undefined = undefined,
    isFullScreen = false,
    surface: "sidebar" | "agentWindow" = "sidebar",
    assignProtocol = true,
    initialRoute: string | undefined = undefined,
  ): string {
    const extensionUri = getExtensionUri();
    let scriptUri: string;
    let styleMainUri: string;
    const vscMediaUrl: string = panel.webview
      .asWebviewUri(vscode.Uri.joinPath(extensionUri, "gui"))
      .toString();

    const inDevelopmentMode =
      context?.extensionMode === vscode.ExtensionMode.Development;
    // VS Code caches webview resources by URI. The packaged paths are stable
    // across reinstalls of the same version, so an old stylesheet or bundle can
    // be served after an upgrade. A per-load key forces the current files.
    const cacheKey = Date.now().toString(36);
    if (inDevelopmentMode) {
      scriptUri = `http://localhost:5173/src/main.tsx?t=${cacheKey}`;
      styleMainUri = `http://localhost:5173/src/index.css?t=${cacheKey}`;
    } else {
      scriptUri =
        panel.webview
          .asWebviewUri(
            vscode.Uri.joinPath(extensionUri, "gui/assets/index.js"),
          )
          .toString() + `?v=${cacheKey}`;
      styleMainUri =
        panel.webview
          .asWebviewUri(
            vscode.Uri.joinPath(extensionUri, "gui/assets/index.css"),
          )
          .toString() + `?v=${cacheKey}`;
    }

    panel.webview.options = {
      enableScripts: true,
      localResourceRoots: [
        vscode.Uri.joinPath(extensionUri, "gui"),
        vscode.Uri.joinPath(extensionUri, "assets"),
      ],
      enableCommandUris: true,
      portMapping: [
        {
          webviewPort: 65433,
          extensionHostPort: 65433,
        },
      ],
    };

    const nonce = getNonce();

    const currentTheme = getTheme();
    if (assignProtocol) {
      this.webviewProtocol.attach(panel.webview, "primary", surface);
    }

    return `<!DOCTYPE html>
    <html lang="en">
      <head>
        <meta charset="UTF-8">
        <meta name="viewport" content="width=device-width, initial-scale=1.0">
        <script>const vscode = acquireVsCodeApi();</script>
        <link href="${styleMainUri}" rel="stylesheet">

        <title>TNT</title>
      </head>
      <body>
        <div id="root"></div>

        ${
          inDevelopmentMode
            ? `<script type="module">
          import RefreshRuntime from "http://localhost:5173/@react-refresh"
          RefreshRuntime.injectIntoGlobalHook(window)
          window.$RefreshReg$ = () => {}
          window.$RefreshSig$ = () => (type) => type
          window.__vite_plugin_react_preamble_installed__ = true
          </script>`
            : ""
        }

        <script type="module" nonce="${nonce}" src="${scriptUri}"></script>

        <script>localStorage.setItem("ide", '"vscode"')</script>
        <script>localStorage.setItem("vsCodeUriScheme", '"${getvsCodeUriScheme()}"')</script>
        <script>localStorage.setItem("extensionVersion", '"${getExtensionVersion()}"')</script>
        <script>window.windowId = "${this.windowId}"</script>
        <script>window.vscMachineId = "${getUniqueId()}"</script>
        <script>window.vscMediaUrl = "${vscMediaUrl}"</script>
        <script>window.ide = "vscode"</script>
        <script>window.fullColorTheme = ${JSON.stringify(currentTheme)}</script>
        <script>window.colorThemeName = "dark-plus"</script>
        <script>window.workspacePaths = ${JSON.stringify(
          vscode.workspace.workspaceFolders?.map((folder) =>
            folder.uri.toString(),
          ) || [],
        )}</script>
        <script>window.isFullScreen = ${isFullScreen}</script>
        <script>window.tntSurface = "${surface}"</script>
        ${
          initialRoute
            ? `<script>window.tntInitialRoute = ${JSON.stringify(initialRoute)}</script>`
            : ""
        }

        ${
          edits
            ? `<script>window.edits = ${JSON.stringify(edits)}</script>`
            : ""
        }
        ${page ? `<script>window.location.pathname = "${page}"</script>` : ""}
      </body>
    </html>`;
  }
}
