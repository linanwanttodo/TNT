import * as vscode from "vscode"
import { randomUUID } from "node:crypto"
import { existsSync, readFileSync } from "node:fs"
import { basename, join } from "node:path"
import { AgentController } from "./acp/controller"
import { translate } from "./i18n"
import type { ContextAttachment, Locale, WebviewMessage } from "../shared/protocol"

class AgentViewProvider implements vscode.WebviewViewProvider {
  constructor(
    private readonly extensionUri: vscode.Uri,
    private readonly controller: AgentController,
    private readonly output: vscode.OutputChannel,
  ) {}

  resolveWebviewView(view: vscode.WebviewView): void {
    this.output.appendLine("Resolving TNT Agent webview")
    view.webview.options = {
      enableScripts: true,
      localResourceRoots: [
        vscode.Uri.joinPath(this.extensionUri, "dist", "webview"),
        vscode.Uri.joinPath(this.extensionUri, "media"),
      ],
    }
    view.webview.html = this.renderHtml(view.webview)
    view.webview.onDidReceiveMessage((message: WebviewMessage) => {
      try {
        this.controller.handleMessage(message)
      } catch (error) {
        this.output.appendLine(`Failed to handle webview message ${message?.type}: ${(error as Error).message}`)
      }
    })
    this.controller.attachWebview(view.webview)
    view.onDidDispose(() => this.controller.attachWebview(undefined))
  }

  private renderHtml(webview: vscode.Webview): string {
    const webviewDir = vscode.Uri.joinPath(this.extensionUri, "dist", "webview")
    const indexPath = join(webviewDir.fsPath, "index.html")
    if (!existsSync(indexPath)) {
      return `<!doctype html><html><body style="font-family: sans-serif; padding: 16px;">TNT Agent webview is not built yet. Run <code>npm run build</code> in the extension folder.</body></html>`
    }
    let html = readFileSync(indexPath, "utf8")
    html = html.replace(/(src|href)="\.\/([^"]+)"/g, (_match, attr: string, file: string) => {
      const resource = webview.asWebviewUri(vscode.Uri.joinPath(webviewDir, ...file.split("/")))
      return `${attr}="${resource.toString()}"`
    })
    const csp = [
      "default-src 'none'",
      `img-src ${webview.cspSource} data: https:`,
      `style-src ${webview.cspSource} 'unsafe-inline'`,
      `font-src ${webview.cspSource} data:`,
      `script-src ${webview.cspSource}`,
    ].join("; ")
    html = html.replace(
      "<head>",
      `<head>\n    <meta http-equiv="Content-Security-Policy" content="${csp}" />\n    <meta name="tnt-build" content="${randomUUID()}" />`,
    )
    return html
  }
}

/**
 * Shows a small "Add to Chat" hint at the end of the selection (VS Code has no
 * floating editor action API; right-click menu and Ctrl+L do the actual adding).
 */
class SelectionHint implements vscode.Disposable {
  private readonly decoration = vscode.window.createTextEditorDecorationType({
    rangeBehavior: vscode.DecorationRangeBehavior.ClosedClosed,
  })
  private readonly subscriptions: vscode.Disposable[] = []
  private lastEditor: vscode.TextEditor | undefined

  constructor(private readonly getLocale: () => Locale) {
    this.subscriptions.push(
      vscode.window.onDidChangeTextEditorSelection(() => this.update()),
      vscode.window.onDidChangeActiveTextEditor(() => this.update()),
    )
  }

  private update(): void {
    const editor = vscode.window.activeTextEditor
    if (this.lastEditor && this.lastEditor !== editor) {
      this.lastEditor.setDecorations(this.decoration, [])
    }
    this.lastEditor = editor
    if (!editor) return
    const selection = editor.selection
    if (selection.isEmpty) {
      editor.setDecorations(this.decoration, [])
      return
    }
    const cursor = selection.end
    const range = new vscode.Range(cursor.line, cursor.character, cursor.line, cursor.character)
    const locale = this.getLocale()
    const shortcut = process.platform === "darwin" ? "⌘L" : "Ctrl+L"
    const hover = new vscode.MarkdownString(translate(locale, "selection.hover", { shortcut }))
    hover.isTrusted = { enabledCommands: ["tnt.addToChat"] }
    editor.setDecorations(this.decoration, [
      {
        range,
        hoverMessage: hover,
        renderOptions: {
          after: {
            contentText: translate(locale, "selection.inline", { shortcut }),
            margin: "0 0 0 0.9em",
            fontStyle: "normal",
            textDecoration: "none",
            color: new vscode.ThemeColor("button.secondaryForeground"),
            backgroundColor: new vscode.ThemeColor("button.secondaryBackground"),
          },
        },
      },
    ])
  }

  dispose(): void {
    for (const subscription of this.subscriptions) subscription.dispose()
    this.decoration.dispose()
  }
}

export function activate(context: vscode.ExtensionContext): void {
  const output = vscode.window.createOutputChannel("TNT Agent")
  context.subscriptions.push(output)

  const controller = new AgentController(context, output)
  context.subscriptions.push(controller)

  const provider = new AgentViewProvider(context.extensionUri, controller, output)
  context.subscriptions.push(
    vscode.window.registerWebviewViewProvider("tnt.agentPanel", provider, {
      webviewOptions: { retainContextWhenHidden: true },
    }),
  )

  const revealPanel = async () => {
    await vscode.commands.executeCommand("tnt.agentPanel.focus")
  }

  context.subscriptions.push(
    vscode.commands.registerCommand("tnt.openPanel", revealPanel),
    vscode.commands.registerCommand("tnt.newThread", async () => {
      controller.newThread()
      await revealPanel()
    }),
    vscode.commands.registerCommand("tnt.openSettings", async () => {
      await revealPanel()
      controller.requestOpenSettings()
    }),
    vscode.commands.registerCommand("tnt.openAcpConfig", () => controller.openAcpConfig()),
    vscode.commands.registerCommand("tnt.addToChat", async () => {
      const editor = vscode.window.activeTextEditor
      const selection = editor?.selection
      if (!editor || !selection || selection.isEmpty) {
        const shortcut = process.platform === "darwin" ? "⌘L" : "Ctrl+L"
        void vscode.window.showInformationMessage(
          translate(controller.locale(), "selection.noSelection", { shortcut }),
        )
        return
      }
      const document = editor.document
      const startLine = selection.start.line + 1
      const endLine = selection.end.line + 1
      const relativePath = vscode.workspace.asRelativePath(document.uri, false).replace(/\\/g, "/")
      const attachment: ContextAttachment = {
        id: `${document.uri.fsPath}:${startLine}-${endLine}`,
        kind: "selection",
        path: relativePath,
        name: basename(document.uri.fsPath),
        startLine,
        endLine,
        text: document.getText(selection),
        token: `@${relativePath}#L${startLine}-${endLine}`,
      }
      await revealPanel()
      controller.addContextAttachment(attachment)
    }),
  )

  context.subscriptions.push(new SelectionHint(() => controller.locale()))
  context.subscriptions.push(vscode.window.onDidChangeActiveColorTheme(() => controller.notifyThemeChanged()))
}

export function deactivate(): void {
  // Disposables registered on the extension context are cleaned up by VS Code.
}
