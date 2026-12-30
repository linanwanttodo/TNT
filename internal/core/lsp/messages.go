// 文件用途：找不到语言服务器时给用户的引导文案。TNT 自身不内置服务器，
// 由捆绑插件声明常用预设，同一份插件机制也接受用户自己的声明。
// 来源：core/lsp/messages.ts
package lsp

// NoLanguageServerGuidance 是语言功能没有可用服务器时的提示。
const NoLanguageServerGuidance = "No language server is configured. Install the bundled LSP plugin with /plugins install lsp@tnt --yes, or declare a server under lspServers in a plugin manifest."
