package com.barezen.tnt.ui

import com.barezen.tnt.model.ToolCall

enum class ToolKind { Command, Edit, Read, Search, Other }

fun toolKind(tool: ToolCall): ToolKind {
    val name = (tool.toolName + " " + tool.displayName).lowercase()
    return when {
        name.contains("terminal") || name.contains("command") || name.contains("shell") ||
            name.contains("bash") || name.contains("exec") || name.contains("run") ||
            name.contains("process") -> ToolKind.Command
        name.contains("edit") || name.contains("write") || name.contains("patch") ||
            name.contains("apply") || name.contains("replace") || name.contains("create") -> ToolKind.Edit
        name.contains("read") || name.contains("view") || name.contains("open") ||
            name.contains("inspect") || name.contains("cat") || name.contains("get_file") -> ToolKind.Read
        name.contains("search") || name.contains("grep") || name.contains("find") ||
            name.contains("glob") || name.contains("locate") || name.contains("query") -> ToolKind.Search
        else -> ToolKind.Other
    }
}

fun toolFileName(tool: ToolCall): String? {
    tool.edits.firstOrNull()?.name?.takeIf { it.isNotBlank() }?.let { return it }
    val raw = tool.invocationMessage.trim()
    if (raw.isBlank()) return null
    val withoutVerb = raw.replaceFirst(
        Regex("^(read|view|open|inspect|edit|write|patch|apply|create|delete|remove|cat)\\s+", RegexOption.IGNORE_CASE),
        "",
    )
    val path = withoutVerb.substringBefore('"').substringBefore('\'').trim()
    if (path.isBlank()) return null
    val name = path.substringAfterLast('/')
    return name.ifBlank { path }
}

fun toolTitle(tool: ToolCall): String {
    val intention = tool.intention?.trim().orEmpty()
    return when (toolKind(tool)) {
        ToolKind.Command -> intention.ifBlank { tool.invocationMessage.lineSequence().firstOrNull().orEmpty().ifBlank { tool.displayName } }
        ToolKind.Edit, ToolKind.Read -> toolFileName(tool) ?: intention.ifBlank { tool.invocationMessage }
        ToolKind.Search -> intention.ifBlank { tool.invocationMessage }
        ToolKind.Other -> intention.ifBlank { tool.invocationMessage.ifBlank { tool.displayName } }
    }
}

fun toolRowLabel(tool: ToolCall): String = when (toolKind(tool)) {
    ToolKind.Command -> "Ran ${toolTitle(tool)}"
    ToolKind.Edit -> "Edited ${toolTitle(tool)}"
    ToolKind.Read -> "Read ${toolTitle(tool)}"
    ToolKind.Search -> "Searched ${toolTitle(tool)}"
    ToolKind.Other -> toolTitle(tool)
}

fun toolSummary(tools: List<ToolCall>): String {
    val commands = tools.count { toolKind(it) == ToolKind.Command }
    val editedFiles = tools.filter { toolKind(it) == ToolKind.Edit }.sumOf { maxOf(1, it.edits.size) }
    val reads = tools.count { toolKind(it) == ToolKind.Read }
    val searches = tools.count { toolKind(it) == ToolKind.Search }
    val other = tools.count { toolKind(it) == ToolKind.Other }
    val parts = mutableListOf<String>()
    if (commands > 0) parts += "Ran $commands ${if (commands == 1) "command" else "commands"}"
    if (editedFiles > 0) parts += "edited $editedFiles ${if (editedFiles == 1) "file" else "files"}"
    if (reads > 0) parts += "read $reads ${if (reads == 1) "file" else "files"}"
    if (searches > 0) parts += "searched $searches ${if (searches == 1) "time" else "times"}"
    if (other > 0) parts += "used $other ${if (other == 1) "tool" else "tools"}"
    if (parts.isEmpty()) return "Show details"
    val joined = parts.joinToString(", ")
    return joined.replaceFirstChar { it.uppercase() }
}

fun toolCommandText(tool: ToolCall): String {
    val input = tool.input?.trim().orEmpty()
    return when (toolKind(tool)) {
        ToolKind.Command -> input.ifBlank { tool.invocationMessage }
        ToolKind.Edit, ToolKind.Read -> {
            val invocation = tool.invocationMessage.trim()
            val stripped = invocation.replaceFirst(
                Regex("^(read|view|open|inspect|edit|write|patch|apply|create|delete|remove|cat)\\s+", RegexOption.IGNORE_CASE),
                "",
            ).trim()
            stripped.ifBlank { input.ifBlank { invocation } }
        }
        else -> input.ifBlank { tool.invocationMessage }
    }
}

fun toolOutputText(tool: ToolCall): String {
    val fromContent = tool.content.mapNotNull { it.text?.takeIf { text -> text.isNotBlank() } }.joinToString("\n")
    if (fromContent.isNotBlank()) return fromContent
    return tool.result?.takeIf { it.isNotBlank() }
        ?: tool.pastTenseMessage?.takeIf { it.isNotBlank() }
        ?: ""
}

fun toolIconName(tool: ToolCall): String = when (toolKind(tool)) {
    ToolKind.Command -> "terminal"
    ToolKind.Edit -> "edit"
    ToolKind.Read -> "eye"
    ToolKind.Search -> "search"
    ToolKind.Other -> "ai_agent"
}
