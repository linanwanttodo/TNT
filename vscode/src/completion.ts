import * as vscode from "vscode"
import type { CompletionSettings, CompletionStatus, Locale } from "../shared/protocol"
import { translate } from "./i18n"

export const COMPLETION_SECRET_KEY = "tnt.completion.apiKey"

interface CompletionContext {
  prefix: string
  suffix: string
  languageId: string
  fileName: string
}

const INSTRUCTIONS =
  "You are a code completion engine embedded in an editor. Continue the code at the cursor. " +
  "Return ONLY the text to insert at the cursor, with no markdown fences, no explanations, and no repeated prefix. " +
  "Keep the completion short and syntactically valid. If no useful completion is possible, return an empty string."

function buildPrompt(context: CompletionContext, useFimTokens: boolean): string {
  if (useFimTokens) {
    return `<fim_prefix>${context.prefix}<fim_suffix>${context.suffix}<fim_middle>`
  }
  return [
    `File: ${context.fileName} (${context.languageId})`,
    "<prefix>",
    context.prefix,
    "</prefix>",
    "<suffix>",
    context.suffix,
    "</suffix>",
    "Complete the code between <prefix> and <suffix>.",
  ].join("\n")
}

export function cleanCompletion(raw: string, prefix: string, suffix: string): string {
  let text = raw.replace(/\r\n/g, "\n")
  text = text.replace(/^```[\w-]*\n/, "").replace(/\n```\s*$/, "")
  if (text.startsWith(prefix.slice(-Math.min(prefix.length, 80)))) {
    const overlap = text.slice(0, 80)
    const tail = prefix.slice(-overlap.length)
    if (overlap === tail) text = text.slice(overlap.length)
  }
  // Models sometimes echo the following suffix; drop anything that starts the suffix.
  const suffixStart = suffix.trim().length >= 8 ? suffix.trim().slice(0, 24) : ""
  if (suffixStart) {
    const index = text.indexOf(suffixStart)
    if (index > 0) text = text.slice(0, index)
  }
  if (text.startsWith("\n") && !prefix.endsWith("\n")) text = text.slice(1)
  return text.replace(/\s+$/, "")
}

async function withAbort<T>(
  pending: PromiseLike<T>,
  token: vscode.CancellationToken,
  locale: Locale,
  timeoutMs = 8000,
): Promise<T> {
  const promise = Promise.resolve(pending)
  let timer: NodeJS.Timeout | undefined
  let cancellation: vscode.Disposable | undefined
  try {
    return await Promise.race([
      promise,
      new Promise<never>((_, reject) => {
        timer = setTimeout(() => reject(new Error(translate(locale, "completion.timeout"))), timeoutMs)
        cancellation = token.onCancellationRequested(() => reject(new Error(translate(locale, "completion.cancelled"))))
      }),
    ])
  } finally {
    if (timer) clearTimeout(timer)
    cancellation?.dispose()
  }
}

/**
 * Inline ghost-text completion (the "tab completion" feature).
 * Providers: GitHub Copilot via the VS Code Language Model API, or a custom
 * OpenAI-compatible chat completions endpoint configured in Settings.
 */
export class CompletionManager implements vscode.Disposable {
  private readonly disposable: vscode.Disposable
  private currentStatus: CompletionStatus = { state: "off", detail: "" }
  private lastCopilotCheck = 0
  private cachedCopilotModel: vscode.LanguageModelChat | undefined
  private lastError: string | undefined
  private lastRequestStarted = 0

  constructor(
    private readonly context: vscode.ExtensionContext,
    private readonly getSettings: () => CompletionSettings,
    private readonly onStatusChange: () => void,
    private readonly output: vscode.OutputChannel,
    private readonly getLocale: () => Locale,
  ) {
    this.currentStatus = { state: "off", detail: translate(this.getLocale(), "completion.off") }
    this.disposable = vscode.languages.registerInlineCompletionItemProvider(
      { pattern: "**" },
      {
        provideInlineCompletionItems: (document, position, inlineContext, token) =>
          this.provideInlineCompletionItems(document, position, inlineContext, token),
      },
    )
  }

  status(): CompletionStatus {
    return this.currentStatus
  }

  private setStatus(status: CompletionStatus): void {
    const changed = status.state !== this.currentStatus.state || status.detail !== this.currentStatus.detail
    this.currentStatus = status
    if (changed) this.onStatusChange()
  }

  private async apiKey(): Promise<string> {
    return (await this.context.secrets.get(COMPLETION_SECRET_KEY)) ?? ""
  }

  private async resolveCopilotModel(force = false): Promise<vscode.LanguageModelChat | undefined> {
    const now = Date.now()
    if (!force && now - this.lastCopilotCheck < 5000) return this.cachedCopilotModel
    this.lastCopilotCheck = now
    try {
      const models = await vscode.lm.selectChatModels({ vendor: "copilot" })
      this.cachedCopilotModel = models.find((model) => /mini|codex|flash/i.test(model.id)) ?? models[0]
    } catch (error) {
      this.cachedCopilotModel = undefined
      this.lastError = error instanceof Error ? error.message : String(error)
    }
    return this.cachedCopilotModel
  }

  async refreshStatus(): Promise<void> {
    const settings = this.getSettings()
    const t = (key: Parameters<typeof translate>[1], params?: Record<string, string | number>) =>
      translate(this.getLocale(), key, params)
    if (!settings.enabled || settings.provider === "off") {
      this.setStatus({ state: "off", detail: t("completion.offDetail") })
      return
    }
    const merged = { ...settings }
    let provider = merged.provider
    if (provider === "auto") {
      provider = (await this.resolveCopilotModel(true)) ? "copilot" : "custom"
    }
    if (provider === "copilot") {
      const model = await this.resolveCopilotModel(true)
      if (model) {
        this.setStatus({
          state: "ready",
          detail: t("completion.copilotReady", {
            model: model.name,
            version: model.version ? ` (${model.version})` : "",
          }),
        })
      } else {
        this.setStatus({ state: "unavailable", detail: t("completion.copilotUnavailable") })
      }
      return
    }
    if (!merged.baseUrl.trim()) {
      this.setStatus({ state: "error", detail: t("completion.needBaseUrl") })
      return
    }
    if (!merged.model.trim()) {
      this.setStatus({ state: "error", detail: t("completion.needModel") })
      return
    }
    if (!(await this.apiKey())) {
      this.setStatus({ state: "error", detail: t("completion.needApiKey") })
      return
    }
    if (this.lastError) {
      this.setStatus({ state: "error", detail: this.lastError })
      return
    }
    this.setStatus({
      state: "ready",
      detail: t("completion.customReady", {
        model: merged.model,
        url: merged.baseUrl.trim().replace(/\/+$/, ""),
      }),
    })
  }

  private async provideInlineCompletionItems(
    document: vscode.TextDocument,
    position: vscode.Position,
    inlineContext: vscode.InlineCompletionContext,
    token: vscode.CancellationToken,
  ): Promise<vscode.InlineCompletionItem[]> {
    const settings = this.getSettings()
    if (!settings.enabled || settings.provider === "off") return []

    if (inlineContext.triggerKind === vscode.InlineCompletionTriggerKind.Automatic) {
      const now = Date.now()
      if (now - this.lastRequestStarted < 350) return []
      this.lastRequestStarted = now
      await new Promise((resolve) => setTimeout(resolve, 300))
      if (token.isCancellationRequested) return []
      // Skip when the user just deleted a character or is inside a word boundary with no context.
      if (inlineContext.selectedCompletionInfo) return []
    }

    const text = document.getText()
    const offset = document.offsetAt(position)
    if (offset < 0) return []
    const prefix = text.slice(Math.max(0, offset - 4000), offset)
    const suffix = text.slice(offset, Math.min(text.length, offset + 1200))
    const context: CompletionContext = {
      prefix,
      suffix,
      languageId: document.languageId,
      fileName: vscode.workspace.asRelativePath(document.uri, false),
    }

    const provider = settings.provider === "auto" ? ((await this.resolveCopilotModel()) ? "copilot" : "custom") : settings.provider
    let completion = ""
    try {
      completion =
        provider === "copilot"
          ? await this.requestCopilot(context, token)
          : await this.requestCustom(settings, context, token)
    } catch (error) {
      if (!token.isCancellationRequested) {
        const message = error instanceof Error ? error.message : String(error)
        this.lastError = message
        this.output.appendLine(`[completion] ${message}`)
        void this.refreshStatus()
      }
      return []
    }
    if (token.isCancellationRequested) return []
    if (provider === "custom" && this.lastError) {
      this.lastError = undefined
      void this.refreshStatus()
    }
    const cleaned = cleanCompletion(completion, prefix, suffix)
    if (!cleaned.trim()) return []
    return [new vscode.InlineCompletionItem(cleaned, new vscode.Range(position, position))]
  }

  private async requestCopilot(context: CompletionContext, token: vscode.CancellationToken): Promise<string> {
    const model = await this.resolveCopilotModel()
    if (!model) throw new Error(translate(this.getLocale(), "completion.noCopilotModel"))
    const prompt = `${INSTRUCTIONS}\n\n${buildPrompt(context, false)}`
    const response = await withAbort(
      model.sendRequest([vscode.LanguageModelChatMessage.User(prompt)], {}, token),
      token,
      this.getLocale(),
    )
    let text = ""
    for await (const chunk of response.text) {
      text += chunk
      if (token.isCancellationRequested) break
    }
    return text
  }

  private async requestCustom(
    settings: CompletionSettings,
    context: CompletionContext,
    token: vscode.CancellationToken,
  ): Promise<string> {
    const key = await this.apiKey()
    if (!key) throw new Error(translate(this.getLocale(), "completion.noApiKey"))
    const endpoint = `${settings.baseUrl.trim().replace(/\/+$/, "")}/chat/completions`
    // FIM-capable endpoints (e.g. Codestral, DeepSeek, Qwen FIM) understand the raw FIM tokens;
    // everything else gets the tagged prefix/suffix prompt.
    const useFimTokens = /codestral|deepseek|qwen|starcoder|fim/i.test(settings.model) && !/instruct/i.test(settings.model)
    const body = {
      model: settings.model.trim(),
      messages: [
        ...(useFimTokens ? [] : [{ role: "system", content: INSTRUCTIONS }]),
        { role: "user", content: buildPrompt(context, useFimTokens) },
      ],
      max_tokens: 192,
      temperature: 0.1,
      stream: false,
    }
    const controller = new AbortController()
    const cancellation = token.onCancellationRequested(() => controller.abort())
    try {
      const response = await withAbort(
        fetch(endpoint, {
          method: "POST",
          headers: {
            "Content-Type": "application/json",
            Authorization: `Bearer ${key}`,
          },
          body: JSON.stringify(body),
          signal: controller.signal,
        }),
        token,
        this.getLocale(),
        9000,
      )
      if (!response.ok) {
        const detail = (await response.text().catch(() => "")).slice(0, 200)
        throw new Error(
          translate(this.getLocale(), "completion.endpointError", {
            status: response.status,
            detail: detail ? `: ${detail}` : "",
          }),
        )
      }
      const payload = (await response.json()) as {
        choices?: { message?: { content?: string | { text?: string }[] }; text?: string }[]
      }
      const content = payload.choices?.[0]?.message?.content ?? payload.choices?.[0]?.text ?? ""
      if (typeof content === "string") return content
      if (Array.isArray(content)) return content.map((part) => part.text ?? "").join("")
      return ""
    } finally {
      cancellation.dispose()
    }
  }

  dispose(): void {
    this.disposable.dispose()
  }
}
