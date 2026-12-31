import type { LanguageSetting, Locale } from "../shared/protocol"

const en = {
  "thread.new": "New Agent Thread",
  "workspace.none": "No workspace",
  "error.agentCommandNotFound": "Agent command not found ({message}). Check the agent command in acp.json or Settings.",
  "error.agentNotConfigured": 'Agent "{id}" is not configured. Add it in acp.json or enable it in Settings.',
  "error.didNotReturnSessionId": "Agent did not return a sessionId",
  "error.couldNotOpenAcp": "Could not open acp.json: {error}",
  "error.couldNotUpdateSetting": "Could not update setting: {error}",
  "error.couldNotReadAcp": "Could not read acp.json: {error}",
  "error.parseAcp": "Failed to parse acp.json: {error}",
  "config.customAgentDescription": "Custom ACP agent",
  "error.acpShape": 'acp.json must contain an "agents" array.',
  "permission.required": "Permission required",
  "tool.call": "Tool call",
  "selection.addToChat": "Add to Chat",
  "selection.hover": '[Add to Chat](command:tnt.addToChat "{shortcut}")\n\nSends the selection to the TNT Agent input.',
  "selection.inline": "  Add to Chat ({shortcut})",
  "selection.noSelection": "Select some code first, then press {shortcut} to add it to chat.",
  "selection.hintText": "Sends the selection to the TNT Agent input.",
  "completion.off": "Tab completion is turned off.",
  "completion.offDetail": "Turn on the switch to get inline suggestions while typing.",
  "completion.copilotReady": "Using GitHub Copilot · {model}{version} through the VS Code Language Model API.",
  "completion.copilotUnavailable":
    "No Copilot model found. Install the GitHub Copilot extension and sign in with GitHub (Accounts menu → Sign in with GitHub), or switch to a custom model.",
  "completion.needBaseUrl": "Set the base URL of your OpenAI-compatible endpoint.",
  "completion.needModel": "Set the model name for your custom endpoint.",
  "completion.needApiKey": "Add an API key for your custom endpoint.",
  "completion.customReady": "Custom model {model} at {url}/chat/completions.",
  "completion.timeout": "Completion request timed out",
  "completion.cancelled": "Cancelled",
  "completion.noCopilotModel": "No Copilot model available",
  "completion.noApiKey": "No API key saved for the custom completion model",
  "completion.endpointError": "Completion endpoint returned {status}{detail}",
} as const

export type HostKey = keyof typeof en

const zh: Record<HostKey, string> = {
  "thread.new": "新建智能体会话",
  "workspace.none": "未打开工作区",
  "error.agentCommandNotFound": "找不到智能体命令（{message}）。请检查 acp.json 或设置中的智能体命令。",
  "error.agentNotConfigured": "智能体“{id}”尚未配置。请在 acp.json 中添加，或在设置中启用。",
  "error.didNotReturnSessionId": "智能体未返回 sessionId",
  "error.couldNotOpenAcp": "无法打开 acp.json：{error}",
  "error.couldNotUpdateSetting": "无法更新设置：{error}",
  "error.couldNotReadAcp": "无法读取 acp.json：{error}",
  "error.parseAcp": "无法解析 acp.json：{error}",
  "config.customAgentDescription": "自定义 ACP 智能体",
  "error.acpShape": 'acp.json 必须包含 "agents" 数组。',
  "permission.required": "需要授权",
  "tool.call": "工具调用",
  "selection.addToChat": "添加到对话",
  "selection.hover": '[添加到对话](command:tnt.addToChat "{shortcut}")\n\n将所选内容发送到 TNT 智能体输入框。',
  "selection.inline": "  添加到对话（{shortcut}）",
  "selection.noSelection": "请先选中代码，然后按 {shortcut} 将其添加到对话。",
  "selection.hintText": "将所选内容发送到 TNT 智能体输入框。",
  "completion.off": "Tab 补全已关闭。",
  "completion.offDetail": "打开开关后，输入时即可获得内联补全建议。",
  "completion.copilotReady": "正在通过 VS Code Language Model API 使用 GitHub Copilot · {model}{version}。",
  "completion.copilotUnavailable":
    "未找到 Copilot 模型。请安装 GitHub Copilot 扩展并登录 GitHub（账户菜单 → 使用 GitHub 登录），或切换到自定义模型。",
  "completion.needBaseUrl": "请设置 OpenAI 兼容端点的 Base URL。",
  "completion.needModel": "请为自定义端点设置模型名称。",
  "completion.needApiKey": "请为自定义端点添加 API Key。",
  "completion.customReady": "自定义模型 {model}，地址 {url}/chat/completions。",
  "completion.timeout": "补全请求超时",
  "completion.cancelled": "已取消",
  "completion.noCopilotModel": "没有可用的 Copilot 模型",
  "completion.noApiKey": "尚未保存自定义补全模型的 API Key",
  "completion.endpointError": "补全端点返回 {status}{detail}",
}

export function resolveLocale(setting: LanguageSetting | undefined, vscodeLanguage: string): Locale {
  if (setting === "en" || setting === "zh") return setting
  return (vscodeLanguage || "").toLowerCase().startsWith("zh") ? "zh" : "en"
}

export function translate(locale: Locale, key: HostKey, params?: Record<string, string | number>): string {
  const template = (locale === "zh" ? zh : en)[key]
  if (!params) return template
  return template.replace(/\{(\w+)\}/g, (match, name: string) =>
    Object.prototype.hasOwnProperty.call(params, name) ? String(params[name]) : match,
  )
}
