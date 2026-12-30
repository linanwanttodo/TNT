package com.barezen.tnt.ui.screens

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateContentSize
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.barezen.tnt.R
import com.barezen.tnt.model.ChangedFile
import com.barezen.tnt.model.Chat
import com.barezen.tnt.model.InputKind
import com.barezen.tnt.model.InputQuestion
import com.barezen.tnt.model.InputRequest
import com.barezen.tnt.model.PlanStatus
import com.barezen.tnt.model.ResponsePart
import com.barezen.tnt.model.Session
import com.barezen.tnt.model.ToolCall
import com.barezen.tnt.model.ToolContent
import com.barezen.tnt.model.ToolStatus
import com.barezen.tnt.model.Turn
import com.barezen.tnt.model.effortDisplay
import com.barezen.tnt.store.TntSheet
import com.barezen.tnt.store.TntStore
import com.barezen.tnt.store.ComposerTarget
import com.barezen.tnt.store.DetailTab
import com.barezen.tnt.store.TargetKind
import com.barezen.tnt.ui.TntIcon
import com.barezen.tnt.ui.components.AgentAvatar
import com.barezen.tnt.ui.components.TntButton
import com.barezen.tnt.ui.components.TntButtonStyle
import com.barezen.tnt.ui.components.TntChangedFileCard
import com.barezen.tnt.ui.components.TntChip
import com.barezen.tnt.ui.components.TntEmptyState
import com.barezen.tnt.ui.components.TntIconButton
import com.barezen.tnt.ui.components.ComposerActionSlot
import com.barezen.tnt.ui.components.SlashCommandPanel
import com.barezen.tnt.ui.components.TntMarkdown
import com.barezen.tnt.ui.components.TntSpacer
import com.barezen.tnt.ui.components.TntText
import com.barezen.tnt.ui.components.TntTextButton
import com.barezen.tnt.ui.components.TntTopBar
import com.barezen.tnt.ui.components.AttachmentChip
import com.barezen.tnt.ui.components.Spinner
import com.barezen.tnt.ui.components.StatsLabel
import com.barezen.tnt.ui.components.TypingDots
import com.barezen.tnt.ui.components.VoiceCaptureRow
import com.barezen.tnt.ui.components.linkClickable
import com.barezen.tnt.ui.fileTypeIcon
import com.barezen.tnt.ui.toolIconName
import com.barezen.tnt.ui.toolRowLabel
import com.barezen.tnt.ui.toolSummary
import kotlinx.coroutines.launch
import com.barezen.tnt.ui.theme.TntColors
import com.barezen.tnt.ui.theme.TntShapes
import com.barezen.tnt.ui.theme.TntType
import com.barezen.tnt.ui.theme.LocalTntColors

@Composable
fun ChatScreen(store: TntStore, sessionId: String) {
    val state = store.state
    val colors = LocalTntColors.current
    val session = state.sessions.firstOrNull { it.id == sessionId }
    if (session == null) {
        Column(Modifier.fillMaxSize()) {
            TntTopBar(title = "", onBack = { store.back() })
            TntEmptyState(
                icon = "error_outline",
                title = stringResource(R.string.session_missing_unavailable_title),
                message = stringResource(R.string.session_missing_opening),
                actionLabel = stringResource(R.string.session_missing_try_again),
                onAction = { store.goHome() },
            )
        }
        return
    }
    val chat = session.activeChat
    val agent = state.agents.firstOrNull { it.id == session.agentId }
    val scrollState = rememberScrollState()
    val scope = rememberCoroutineScope()
    val lastContentLength = chat?.turns?.lastOrNull()?.parts?.sumOf { part ->
        when (part) {
            is ResponsePart.Markdown -> part.content.length
            is ResponsePart.Reasoning -> part.content.length
            else -> 1
        }
    } ?: 0

    LaunchedEffect(chat?.turns?.size, lastContentLength, chat?.queued?.size) {
        if (scrollState.maxValue > 0) {
            scrollState.animateScrollTo(scrollState.maxValue)
        }
    }

    Column(Modifier.fillMaxSize()) {
        val dotColor = when (session.status) {
            com.barezen.tnt.model.SessionStatus.Running,
            com.barezen.tnt.model.SessionStatus.Done -> colors.success
            com.barezen.tnt.model.SessionStatus.WaitingForInput,
            com.barezen.tnt.model.SessionStatus.NeedsApproval -> colors.warning
            com.barezen.tnt.model.SessionStatus.Failed -> colors.danger
            else -> colors.textTertiary
        }
        TntTopBar(
            title = session.title,
            onBack = { store.back() },
            backIcon = "arrow_left",
            backContentDescription = stringResource(R.string.session_top_bar_back_to_tasks),
            titleContent = {
                Row(
                    Modifier
                        .fillMaxWidth()
                        .linkClickable { store.openSheet(TntSheet.TaskDetails(session.id, DetailTab.Outline)) }
                        .padding(vertical = 6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Box(Modifier.size(8.dp).clip(CircleShape).background(dotColor))
                    TntSpacer(width = 8.dp)
                    TntText(
                        text = session.title,
                        style = TntType.topBarTitle,
                        color = colors.textPrimary,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                }
            },
            actions = {
                ContextUsageRing(
                    percent = sessionContextPercent(session),
                    onClick = { store.openSheet(TntSheet.SessionUsage(session.id)) },
                )
            },
        )
        if (chat == null) {
            Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.Center) {
                TntEmptyState(
                    icon = "ai_chat",
                    title = stringResource(R.string.session_history_empty_title),
                    message = stringResource(R.string.session_history_error),
                    actionLabel = stringResource(R.string.task_list_try_again),
                    onAction = { store.refresh() },
                )
            }
        } else {
            Box(Modifier.weight(1f).fillMaxWidth()) {
                Column(
                    modifier = Modifier
                        .fillMaxSize()
                        .verticalScroll(scrollState)
                        .padding(horizontal = 22.dp),
                ) {
                    chat.turns.forEach { turn ->
                        ChatTurn(store, session, chat, turn)
                    }
                    Spacer(Modifier.height(10.dp))
                }
                if (scrollState.canScrollForward) {
                    TntIconButton(
                        icon = "arrow_down",
                        onClick = { scope.launch { scrollState.animateScrollTo(scrollState.maxValue) } },
                        modifier = Modifier.align(Alignment.BottomCenter).padding(bottom = 8.dp),
                        size = 44.dp,
                        iconSize = 20.dp,
                        background = colors.surfaceRaised,
                        tint = colors.textPrimary,
                        contentDescription = "Scroll to bottom",
                    )
                }
            }
        }
        if (chat != null) {
            ChatComposer(store, session, chat)
        }
    }
}

@Composable
private fun ChatTurn(store: TntStore, session: Session, chat: Chat, turn: Turn) {
    val colors = LocalTntColors.current
    if (turn.userMessage != null) {
        BoxWithConstraints(Modifier.fillMaxWidth()) {
            val maxBubbleWidth = maxWidth * 0.82f
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End) {
                Column(
                    Modifier
                        .widthIn(max = maxBubbleWidth)
                        .clip(RoundedCornerShape(12.dp))
                        .background(colors.userBubble)
                        .padding(horizontal = 12.dp, vertical = 10.dp),
                ) {
                    TntText(text = turn.userMessage, style = TntType.body, color = colors.textPrimary)
                    if (turn.userAttachments.isNotEmpty()) {
                        TntSpacer(height = 6.dp)
                        turn.userAttachments.forEach { attachment ->
                            Row(
                                Modifier.linkClickable { store.downloadAttachment(attachment) },
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                TntIcon(if (attachment.isImage) "file_types_image" else "ai_file", size = 14.dp)
                                TntSpacer(width = 6.dp)
                                TntText(text = attachment.name, style = TntType.labelSmall, color = colors.textSecondary, maxLines = 1)
                            }
                        }
                    }
                }
            }
        }
        Spacer(Modifier.height(12.dp))
    }
    // 思考、工具调用与子代理统一聚合进 Work 分组（对齐 Air）。
    val workParts = turn.parts.filter { it is ResponsePart.Reasoning || it is ResponsePart.Tool }
    val turnSubagents = chat.subagents.filter { it.turnId == turn.id || (it.turnId.isBlank() && turn === chat.turns.lastOrNull()) }
    if (workParts.isNotEmpty() || turnSubagents.isNotEmpty()) {
        TurnWorkGroup(store, session, workParts, turn, turnSubagents = turnSubagents)
        Spacer(Modifier.height(8.dp))
    }

    val outputs = turn.parts
        .filterNot { it is ResponsePart.Tool || it is ResponsePart.Reasoning }
        .sortedBy { if (it is ResponsePart.Markdown) 0 else 1 }
    outputs.forEach { part ->
        when (part) {
            is ResponsePart.Markdown -> {
                if (part.content.isBlank()) {
                    TypingDots()
                } else {
                    TntMarkdown(part.content, onOpenLink = { store.openMarkdownTarget(it) })
                }
                Spacer(Modifier.height(8.dp))
            }
            is ResponsePart.Plan -> {
                PlanCard(part.entries)
                Spacer(Modifier.height(8.dp))
            }
            is ResponsePart.Changes -> {
                TurnChangesCard(part, onClick = {
                    store.openSheet(TntSheet.TaskDetails(session.id, DetailTab.Changes))
                })
                Spacer(Modifier.height(8.dp))
            }
            is ResponsePart.Error -> {
                Row(
                    Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(10.dp))
                        .background(colors.dangerSoft)
                        .padding(12.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    TntIcon("error", size = 16.dp)
                    TntSpacer(width = 8.dp)
                    TntText(text = part.message, style = TntType.bodySmall, color = colors.dangerText, modifier = Modifier.weight(1f))
                }
                Spacer(Modifier.height(8.dp))
            }
            is ResponsePart.Notice -> {
                TntText(
                    text = part.text,
                    modifier = Modifier.fillMaxWidth(),
                    style = TntType.labelSmall,
                    color = colors.textTertiary,
                    textAlign = TextAlign.Center,
                )
                Spacer(Modifier.height(6.dp))
            }
            is ResponsePart.Ask -> {
                if (part.request.resolved) {
                    TntText(
                        text = stringResource(R.string.elicitation_card_submitted),
                        style = TntType.labelSmall,
                        color = colors.textTertiary,
                        modifier = Modifier.padding(vertical = 4.dp),
                    )
                    Spacer(Modifier.height(4.dp))
                }
            }
            is ResponsePart.Files -> {
                part.files.forEach { attachment ->
                    Row(
                        Modifier
                            .fillMaxWidth()
                            .clip(TntShapes.card)
                            .background(colors.surface)
                            .linkClickable { store.downloadAttachment(attachment) }
                            .padding(10.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        TntIcon(if (attachment.isImage) "file_types_image" else "ai_file", size = 20.dp)
                        TntSpacer(width = 8.dp)
                        TntText(text = attachment.name, style = TntType.bodySmall, color = colors.textPrimary, modifier = Modifier.weight(1f), maxLines = 1)
                    }
                    Spacer(Modifier.height(6.dp))
                }
            }
            is ResponsePart.Reasoning, is ResponsePart.Tool -> Unit
        }
    }
    Spacer(Modifier.height(10.dp))
}

@Composable
private fun TurnWorkGroup(
    store: TntStore,
    session: Session,
    parts: List<ResponsePart>,
    turn: Turn,
    turnSubagents: List<com.barezen.tnt.model.Subagent> = emptyList(),
) {
    val colors = LocalTntColors.current
    var expanded by remember { mutableStateOf(true) }
    val running = turn.isActive
    // 运行中显示 Work + 已用时间，完成后显示 Work finished（对齐 Air）。
    var elapsed by remember(turn.id) { mutableStateOf(0L) }
    LaunchedEffect(turn.id, running) {
        if (running) {
            while (true) {
                elapsed = ((System.currentTimeMillis() - turn.startedAt) / 1000L).coerceAtLeast(0L)
                kotlinx.coroutines.delay(500)
            }
        } else {
            elapsed = (((turn.durationMs ?: (System.currentTimeMillis() - turn.startedAt))) / 1000L).coerceAtLeast(0L)
        }
    }
    val headerText = if (running) {
        "Work " + "%d:%02d".format(elapsed / 60, elapsed % 60)
    } else {
        "Work finished"
    }
    Column(Modifier.fillMaxWidth().padding(top = 4.dp)) {
        Row(
            Modifier
                .fillMaxWidth()
                .linkClickable { expanded = !expanded }
                .padding(vertical = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            TntText(
                text = headerText,
                style = TntType.body,
                color = colors.textSecondary,
                maxLines = 1,
            )
            TntSpacer(width = 6.dp)
            TntIcon(if (expanded) "chevron_down" else "chevron_right", size = 16.dp, tint = colors.textSecondary)
        }
        Box(Modifier.fillMaxWidth().height(0.5.dp).background(colors.divider))
        if (expanded) {
            Spacer(Modifier.height(6.dp))
            parts.forEach { part ->
                when (part) {
                    is ResponsePart.Reasoning -> {
                        ReasoningRow(part)
                        Spacer(Modifier.height(2.dp))
                    }
                    is ResponsePart.Tool -> {
                        val tool = part.toolCall
                        Row(
                            Modifier
                                .fillMaxWidth()
                                .linkClickable { store.openSheet(TntSheet.ToolDetail(session.id, tool.id)) }
                                .padding(start = 0.dp, end = 2.dp, top = 8.dp, bottom = 8.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            TntIcon(toolIconName(tool), size = 16.dp, tint = colors.textSecondary)
                            TntSpacer(width = 10.dp)
                            TntText(
                                text = toolRowLabel(tool),
                                style = TntType.body,
                                color = colors.textSecondary,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f),
                            )
                            TntIcon("chevron_right", size = 16.dp, tint = colors.textTertiary)
                        }
                    }
                    else -> Unit
                }
            }
            if (turnSubagents.isNotEmpty()) {
                Spacer(Modifier.height(4.dp))
                turnSubagents.forEach { item ->
                    Row(
                        Modifier
                            .fillMaxWidth()
                            .linkClickable { store.openSubagent(session.id, item.id) }
                            .padding(vertical = 8.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        TntIcon("ai_agent", size = 16.dp, tint = colors.textSecondary)
                        TntSpacer(width = 10.dp)
                        TntText(
                            text = item.title.ifBlank { "Subagent" },
                            style = TntType.body,
                            color = colors.textSecondary,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f),
                        )
                        if (item.status == "running") {
                            Spinner(size = 12.dp, color = colors.textSecondary)
                            TntSpacer(width = 6.dp)
                        }
                        TntIcon("chevron_right", size = 16.dp, tint = colors.textTertiary)
                    }
                }
            }
            Spacer(Modifier.height(6.dp))
        }
    }
}

@Composable
private fun ReasoningRow(part: ResponsePart.Reasoning) {
    val colors = LocalTntColors.current
    var expanded by remember(part.id) { mutableStateOf(!part.complete) }
    Column(
        Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(8.dp))
            .linkClickable { expanded = !expanded }
            .padding(vertical = 4.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            TntIcon("ai_thinking", size = 14.dp, tint = colors.textSecondary)
            TntSpacer(width = 6.dp)
            TntText(
                text = stringResource(R.string.thought_row_thinking),
                style = TntType.bodySmall,
                color = colors.textSecondary,
                maxLines = 1,
                modifier = Modifier.weight(1f),
            )
            if (!part.complete) {
                Spinner(size = 12.dp, color = colors.textSecondary)
                TntSpacer(width = 6.dp)
            }
            TntIcon(if (expanded) "chevron_down" else "chevron_right", size = 12.dp, tint = colors.textTertiary)
        }
        AnimatedVisibility(visible = expanded) {
            TntText(
                text = part.content.ifBlank { "Working…" },
                modifier = Modifier.padding(start = 20.dp, top = 4.dp, end = 4.dp),
                style = TntType.bodySmall.copy(lineHeight = 19.sp),
                color = colors.textSecondary,
            )
        }
    }
}

@Composable
private fun ToolCallRow(store: TntStore, session: Session, toolCall: ToolCall) {
    val colors = LocalTntColors.current
    val clipboard = LocalClipboardManager.current
    val copyActionLabel = if (toolCall.toolName.contains("terminal", ignoreCase = true) || toolCall.displayName.contains("terminal", ignoreCase = true)) {
        stringResource(R.string.copyable_invocation_copy_command)
    } else {
        stringResource(R.string.copyable_invocation_copy_arguments)
    }
    val copiedLabel = stringResource(R.string.task_details_copied_description, copyActionLabel)
    var expanded by remember(toolCall.id) { mutableStateOf(toolCall.status == ToolStatus.PendingConfirmation) }
    val icon = toolIcon(toolCall)

    Column(
        Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(8.dp))
            .linkClickable { expanded = !expanded }
            .padding(vertical = 4.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            TntIcon(icon, size = 16.dp, tint = colors.textSecondary)
            TntSpacer(width = 8.dp)
            TntText(
                text = toolCall.invocationMessage,
                style = TntType.monoSmall,
                color = colors.textPrimary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            TntSpacer(width = 6.dp)
            ToolStatusIcon(toolCall)
            TntSpacer(width = 4.dp)
            TntIcon(if (expanded) "chevron_down" else "chevron_right", size = 12.dp, tint = colors.textTertiary)
        }
        AnimatedVisibility(visible = expanded) {
            Column(
                Modifier
                    .fillMaxWidth()
                    .padding(start = 24.dp, top = 6.dp)
                    .clip(RoundedCornerShape(8.dp))
                    .background(colors.snippetBackground)
                    .border(1.dp, colors.divider, RoundedCornerShape(8.dp))
                    .padding(10.dp),
            ) {
                if (!toolCall.intention.isNullOrBlank()) {
                    TntText(text = toolCall.intention, style = TntType.labelSmall, color = colors.textSecondary)
                    TntSpacer(height = 6.dp)
                }
                if (!toolCall.input.isNullOrBlank()) {
                    TntText(text = toolCall.input, style = TntType.monoCode, color = colors.codeText, softWrap = true)
                    TntSpacer(height = 6.dp)
                }
                toolCall.content.forEach { content ->
                    when (content.kind) {
                        "code", "terminal", "text" -> {
                            TntText(
                                text = content.text.orEmpty(),
                                style = TntType.monoCode,
                                color = colors.codeText,
                                softWrap = true,
                            )
                            TntSpacer(height = 6.dp)
                        }
                        else -> if (content.text != null) {
                            TntText(text = content.text, style = TntType.bodySmall, color = colors.textSecondary)
                            TntSpacer(height = 6.dp)
                        }
                    }
                }
                val resultText = toolCall.pastTenseMessage ?: toolCall.result
                if (!resultText.isNullOrBlank()) {
                    TntText(text = resultText, style = TntType.labelSmall, color = colors.textSecondary)
                }
                if (toolCall.edits.isNotEmpty()) {
                    TntSpacer(height = 6.dp)
                    toolCall.edits.forEach { file ->
                        TntChangedFileCard(file = file, onClick = {
                            store.openSheet(TntSheet.TaskDetails(session.id, DetailTab.Changes))
                        })
                        TntSpacer(height = 6.dp)
                    }
                }
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End) {
                    TntTextButton(
                        text = copyActionLabel,
                        onClick = {
                            clipboard.setText(AnnotatedString(toolCall.invocationMessage))
                            store.showSnackbar(copiedLabel)
                        },
                        color = colors.accent,
                    )
                }
            }
        }
    }
}


private fun toolIcon(toolCall: ToolCall): String {
    val name = (toolCall.toolName + " " + toolCall.displayName).lowercase()
    return when {
        name.contains("terminal") || name.contains("command") -> "terminal"
        name.contains("read") -> "file_types_text"
        name.contains("edit") || name.contains("write") -> "edit"
        name.contains("search") -> "search"
        name.contains("fetch") || name.contains("web") -> "external_link"
        name.contains("think") -> "ai_thinking"
        name.contains("mcp") -> "ai_mcp_server"
        toolCall.edits.isNotEmpty() -> "edit"
        else -> "ai_agent"
    }
}

@Composable
private fun ToolStatusIcon(toolCall: ToolCall) {
    val colors = LocalTntColors.current
    when (toolCall.status) {
        ToolStatus.Running, ToolStatus.Streaming -> Spinner(size = 12.dp, color = colors.textSecondary)
        ToolStatus.PendingConfirmation, ToolStatus.AuthRequired, ToolStatus.PendingResultConfirmation ->
            TntIcon("warning", size = 14.dp)
        ToolStatus.Completed -> TntIcon(
            if (toolCall.success == false) "error" else "checkmark",
            size = 14.dp,
            tint = if (toolCall.success == false) colors.danger else colors.success,
        )
        ToolStatus.Denied, ToolStatus.Cancelled -> TntIcon("deny", size = 14.dp, tint = colors.danger)
    }
}

@Composable
private fun PlanCard(entries: List<com.barezen.tnt.model.PlanEntry>) {
    val colors = LocalTntColors.current
    var expanded by remember(entries) { mutableStateOf(true) }
    Column(
        Modifier
            .fillMaxWidth()
            .clip(TntShapes.card)
            .background(colors.surface)
            .padding(12.dp),
    ) {
        Row(
            Modifier.fillMaxWidth().linkClickable { expanded = !expanded },
            verticalAlignment = Alignment.CenterVertically,
        ) {
            TntIcon("checkmark_outline", size = 16.dp, tint = colors.textSecondary)
            TntSpacer(width = 8.dp)
            TntText(
                text = stringResource(R.string.plan_row_title),
                style = TntType.bodyMedium,
                color = colors.textPrimary,
                modifier = Modifier.weight(1f),
            )
            TntText(
                text = "${entries.count { it.status == PlanStatus.Completed }}/${entries.size}",
                style = TntType.labelSmall,
                color = colors.textTertiary,
            )
            TntSpacer(width = 6.dp)
            TntIcon(if (expanded) "chevron_down" else "chevron_right", size = 12.dp, tint = colors.textTertiary)
        }
        AnimatedVisibility(visible = expanded) {
            Column(Modifier.padding(top = 8.dp)) {
                entries.forEach { entry ->
                    Row(Modifier.padding(vertical = 3.dp), verticalAlignment = Alignment.CenterVertically) {
                        when (entry.status) {
                            PlanStatus.Completed -> TntIcon("checkmark", size = 12.dp, tint = colors.success)
                            PlanStatus.InProgress -> Spinner(size = 12.dp, color = colors.accent)
                            PlanStatus.Pending -> TntIcon("dash_outline", size = 12.dp, tint = colors.textTertiary)
                        }
                        TntSpacer(width = 8.dp)
                        TntText(
                            text = entry.content,
                            style = TntType.bodySmall,
                            color = if (entry.status == PlanStatus.Completed) colors.textSecondary else colors.textPrimary,
                            modifier = Modifier.weight(1f),
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun TurnChangesCard(part: ResponsePart.Changes, onClick: () -> Unit) {
    val colors = LocalTntColors.current
    val added = part.files.sumOf { it.added ?: 0 }
    val removed = part.files.sumOf { it.removed ?: 0 }
    Column(
        Modifier
            .fillMaxWidth()
            .clip(TntShapes.card)
            .background(colors.surface)
            .linkClickable(onClick = onClick)
            .padding(12.dp),
    ) {
        if (part.counting) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Spinner(size = 14.dp, color = colors.accent)
                TntSpacer(width = 8.dp)
                TntText(text = stringResource(R.string.turn_changes_card_counting_lines), style = TntType.bodySmall, color = colors.textSecondary)
            }
        } else {
            val filesTitle = pluralStringResource(R.plurals.turn_changes_card_title, part.files.size, part.files.size)
            val header = filesTitle + " \u00b7 " + stringResource(R.string.turn_changes_card_since_last_turn)
            Row(verticalAlignment = Alignment.CenterVertically) {
                TntText(text = header, style = TntType.bodyMedium, color = colors.textPrimary, modifier = Modifier.weight(1f), maxLines = 1)
                StatsLabel(added = added, removed = removed)
                TntSpacer(width = 6.dp)
                TntIcon("chevron_right", size = 14.dp, tint = colors.textTertiary)
            }
            TntSpacer(height = 6.dp)
            part.files.take(3).forEach { file ->
                Row(Modifier.padding(vertical = 3.dp), verticalAlignment = Alignment.CenterVertically) {
                    TntIcon(fileTypeIcon(file.path), size = 14.dp)
                    TntSpacer(width = 8.dp)
                    TntText(
                        text = if (file.deleted) "${file.name} · ${stringResource(R.string.turn_changes_card_deleted)}" else file.name,
                        style = TntType.bodySmall,
                        color = colors.textPrimary,
                        maxLines = 1,
                        modifier = Modifier.weight(1f),
                    )
                    StatsLabel(added = file.added, removed = file.removed)
                }
            }
            TntSpacer(height = 4.dp)
            TntText(text = stringResource(R.string.turn_changes_card_show_changes), style = TntType.label, color = colors.accent)
        }
    }
}

@Composable
private fun ChatComposer(store: TntStore, session: Session, chat: Chat) {
    val state = store.state
    val colors = LocalTntColors.current
    val target = ComposerTarget(TargetKind.Chat, session.id)
    val attachments = state.chatAttachments[session.id] ?: emptyList()
    val draft = chat.draft
    val voiceHere = state.voice.target == target && (state.voice.recording || state.voice.transcribing)
    val running = chat.isRunning
    val focusManager = LocalFocusManager.current
    val focusRequester = remember { FocusRequester() }
    var focusExpanded by remember { mutableStateOf(false) }
    var expandedHadFocus by remember { mutableStateOf(false) }
    val hasContent = draft.isNotBlank() || attachments.isNotEmpty()
    // 未聚焦时显示药丸，点击后放大并弹出键盘。
    val expanded = focusExpanded || voiceHere
    var wasVoiceHere by remember { mutableStateOf(false) }
    LaunchedEffect(voiceHere) {
        if (voiceHere) {
            focusExpanded = true
        } else if (wasVoiceHere) {
            focusExpanded = true
        }
        wasVoiceHere = voiceHere
    }
    LaunchedEffect(expanded, focusExpanded) {
        if (expanded && focusExpanded && !voiceHere) {
            runCatching { focusRequester.requestFocus() }
        }
    }
    val imeVisible = WindowInsets.ime.getBottom(LocalDensity.current) > 0
    var wasImeVisible by remember { mutableStateOf(false) }
    LaunchedEffect(imeVisible) {
        if (wasImeVisible && !imeVisible && focusExpanded) {
            focusExpanded = false
        }
        wasImeVisible = imeVisible
    }
    val agent = state.agents.firstOrNull { it.id == session.agentId } ?: state.agents.firstOrNull()
    val model = agent?.models?.firstOrNull { it.id == (session.modelId ?: agent.defaultModel.id) } ?: agent?.defaultModel
    val effort = session.effort ?: model?.defaultEffort ?: ""
    val language = LocalConfiguration.current.locales[0].language
    val modelLabel = listOfNotNull(model?.name, effort.takeIf { it.isNotBlank() }?.let { effortDisplay(it, language) }).joinToString(" ")

    Column(Modifier.fillMaxWidth().padding(horizontal = 12.dp).padding(bottom = 10.dp)) {
        val runningSubagents = chat.subagents.filter { it.status == "running" }
        if (runningSubagents.isNotEmpty()) {
            Row(
                Modifier
                    .fillMaxWidth()
                    .linkClickable { store.openSheet(TntSheet.Subagents(session.id)) }
                    .padding(horizontal = 4.dp, vertical = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Spinner(size = 12.dp, color = colors.textSecondary)
                TntSpacer(width = 8.dp)
                TntIcon("ai_agent", size = 16.dp, tint = colors.textSecondary)
                TntSpacer(width = 6.dp)
                TntText(
                    text = if (runningSubagents.size == 1) {
                        (runningSubagents.first().title.ifBlank { "Subagent" }) + " running"
                    } else {
                        runningSubagents.size.toString() + " subagents running"
                    },
                    style = TntType.labelSmall,
                    color = colors.textSecondary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                TntIcon("chevron_right", size = 14.dp, tint = colors.textTertiary)
            }
        }
        if (chat.pendingInput != null) {
            PendingInputCard(store, session, chat, chat.pendingInput)
            Spacer(Modifier.height(8.dp))
        }
        if (chat.queued.isNotEmpty()) {
            QueueBar(store, session, chat)
            Spacer(Modifier.height(8.dp))
        }
        if (session.archived) {
            Row(
                Modifier
                    .fillMaxWidth()
                    .clip(TntShapes.pill)
                    .background(colors.surface)
                    .padding(horizontal = 14.dp, vertical = 12.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                TntIcon("ai_archive", size = 16.dp, tint = colors.textSecondary)
                TntSpacer(width = 8.dp)
                TntText(
                    text = stringResource(R.string.session_status_pill_archived_read_only),
                    style = TntType.bodySmall,
                    color = colors.textSecondary,
                )
            }
            return
        }
        if (attachments.isNotEmpty()) {
            LazyRow(Modifier.padding(bottom = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                items(attachments, key = { it.id }) { attachment ->
                    AttachmentChip(attachment = attachment, onRemove = { store.removeAttachment(target, attachment.id) })
                }
            }
        }
        val expansion by androidx.compose.animation.core.animateFloatAsState(
            targetValue = if (expanded) 1f else 0f,
            animationSpec = androidx.compose.animation.core.tween(durationMillis = 220),
            label = "chatComposerExpansion",
        )
        val controlsAlpha by androidx.compose.animation.core.animateFloatAsState(
            targetValue = if (expanded) 1f else 0f,
            animationSpec = androidx.compose.animation.core.spring(
                dampingRatio = 0.9f,
                stiffness = 360f,
            ),
            label = "chatComposerControls",
        )
        val cardRadius = (28f + (20f - 28f) * expansion).dp
        val composerShape = RoundedCornerShape(cardRadius)
        val cardHeight = (56f + (132f - 56f) * expansion).dp
        if (expanded) {
            SlashCommandPanel(
                draft = draft,
                onPick = { store.updateChatDraft(session.id, it) },
                modifier = Modifier.padding(bottom = 8.dp),
            )
        }
        Box(
            Modifier
                .fillMaxWidth()
                .heightIn(min = cardHeight)
                .clip(composerShape)
                .background(colors.surface)
                .border(0.5.dp, colors.inputBorder, composerShape),
            contentAlignment = Alignment.CenterStart,
        ) {
            if (expanded) {
                Column(
                        Modifier
                            .fillMaxWidth()
                            .heightIn(min = 132.dp)
                            .padding(start = 4.dp, end = 4.dp, top = 10.dp, bottom = 4.dp),
                        verticalArrangement = Arrangement.SpaceBetween,
                    ) {
                    BasicTextField(
                        value = draft,
                        onValueChange = { store.updateChatDraft(session.id, it) },
                        textStyle = TntType.body.copy(color = colors.textPrimary),
                        cursorBrush = SolidColor(colors.accent),
                        maxLines = 8,
                        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
                        keyboardActions = KeyboardActions(onSend = {
                            if (hasContent) {
                                store.sendChatMessage(session.id, draft, attachments)
                                focusExpanded = false; focusManager.clearFocus()
                            }
                        }),
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 10.dp)
                            .heightIn(min = 64.dp)
                            .focusRequester(focusRequester)
                            .onFocusChanged { focus ->
                                if (focus.isFocused) {
                                    expandedHadFocus = true
                                } else if (expandedHadFocus) {
                                    expandedHadFocus = false
                                    focusExpanded = false
                                }
                            }
                            .padding(vertical = 4.dp),
                        decorationBox = { inner ->
                            Box {
                                if (draft.isEmpty()) {
                                    TntText(
                                        text = if (running) {
                                            stringResource(R.string.ij_air_session_message_hint_working)
                                        } else {
                                            stringResource(R.string.session_message_hint)
                                        },
                                        style = TntType.body,
                                        color = colors.textTertiary,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                }
                                inner()
                            }
                        },
                    )
                    if (voiceHere) {
                        VoiceCaptureRow(store)
                    } else Row(
                        Modifier
                            .fillMaxWidth()
                            .height(48.dp)
                            .graphicsLayer { alpha = controlsAlpha },
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        com.barezen.tnt.ui.components.AttachActionButton(store = store, target = target, iconSize = 18.dp)
                        if (agent != null) {
                            TntSpacer(width = 2.dp)
                            // 配置完成后显示 Agent 图标 + 模型名称，点击可重新配置。
                            Row(
                                Modifier
                                    .widthIn(max = 220.dp)
                                    .height(36.dp)
                                    .clip(RoundedCornerShape(50))
                                    .background(colors.surfaceRaised)
                                    .linkClickable {
                                        focusExpanded = false
                                        focusManager.clearFocus()
                                        store.openConfigure(session.id)
                                    }
                                    .padding(horizontal = 10.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                TntIcon(agent.icon, size = 18.dp)
                                TntSpacer(width = 6.dp)
                                TntText(
                                    text = modelLabel,
                                    style = TntType.bodyMedium,
                                    color = colors.textPrimary,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                        }
                        Spacer(Modifier.weight(1f))
                        when {
                            running && draft.isBlank() && attachments.isEmpty() -> {
                                ComposerActionSlot(
                                    icon = "ai_stop",
                                    onClick = { store.stopTurn(session.id) },
                                    background = colors.accent,
                                    tint = colors.onAccent,
                                    iconSize = 18.dp,
                                    contentDescription = stringResource(R.string.chat_input_buttons_stop),
                                )
                            }
                            hasContent -> {
                                ComposerActionSlot(
                                    icon = if (running) "ai_add_to_queue" else "arrow_up",
                                    onClick = {
                                        store.sendChatMessage(session.id, draft, attachments)
                                        focusExpanded = false; focusManager.clearFocus()
                                    },
                                    background = colors.accent,
                                    tint = colors.onAccent,
                                    iconSize = 18.dp,
                                    contentDescription = if (running) stringResource(R.string.chat_input_buttons_add_to_queue) else stringResource(R.string.chat_input_buttons_send),
                                )
                                if (!running) {
                                    ComposerActionSlot(
                                        icon = "ai_voice_command",
                                        onClick = { store.startVoice(target) },
                                        background = colors.accent,
                                        tint = colors.onAccent,
                                        iconSize = 20.dp,
                                        contentDescription = stringResource(R.string.chat_input_buttons_record_voice),
                                    )
                                }
                            }
                            else -> {
                                ComposerActionSlot(
                                    icon = "ai_voice_command",
                                    onClick = { store.startVoice(target) },
                                    background = colors.accent,
                                    tint = colors.onAccent,
                                    iconSize = 20.dp,
                                    contentDescription = stringResource(R.string.chat_input_buttons_record_voice),
                                )
                            }
                        }
                    }
                }
            } else {
                Row(
                    Modifier.fillMaxWidth().height(56.dp).padding(horizontal = 4.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    com.barezen.tnt.ui.components.AttachActionButton(store = store, target = target, iconSize = 18.dp)
                    Box(Modifier.weight(1f).padding(horizontal = 2.dp)) {
                        BasicTextField(
                            value = draft,
                            onValueChange = { store.updateChatDraft(session.id, it) },
                            textStyle = TntType.body.copy(color = colors.textPrimary),
                            cursorBrush = SolidColor(colors.accent),
                            maxLines = 1,
                            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
                            keyboardActions = KeyboardActions(onSend = {
                                if (hasContent) {
                                    store.sendChatMessage(session.id, draft, attachments)
                                    focusExpanded = false; focusManager.clearFocus()
                                }
                            }),
                            modifier = Modifier
                                .fillMaxWidth()
                                .onFocusChanged { if (it.isFocused) focusExpanded = true }
                                .padding(vertical = 10.dp),
                            decorationBox = { inner ->
                                Box {
                                    if (draft.isEmpty()) {
                                        TntText(
                                            text = stringResource(R.string.session_message_hint),
                                            style = TntType.body,
                                            color = colors.textTertiary,
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                    }
                                    inner()
                                }
                            },
                        )
                    }
                    ComposerActionSlot(
                        icon = "ai_voice_command",
                        onClick = { store.startVoice(target) },
                        background = colors.accent,
                        tint = colors.onAccent,
                        iconSize = 20.dp,
                        contentDescription = stringResource(R.string.chat_input_buttons_record_voice),
                    )
                }
            }
        }
    }
}

@Composable
private fun QueueBar(store: TntStore, session: Session, chat: Chat) {
    val colors = LocalTntColors.current
    val n = chat.queued.size
    val caption = if (session.queuePaused) {
        pluralStringResource(R.plurals.session_queue_sheet_paused_caption, n, n)
    } else {
        pluralStringResource(R.plurals.session_queue_sheet_caption, n, n)
    }
    Column(
        Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(12.dp))
            .background(colors.surface)
            .linkClickable { store.openSheet(TntSheet.Queue(session.id)) }
            .padding(horizontal = 12.dp, vertical = 8.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            TntIcon("queue", size = 16.dp, tint = colors.textSecondary)
            TntSpacer(width = 8.dp)
            TntText(text = caption, style = TntType.labelSmall, color = colors.textSecondary, modifier = Modifier.weight(1f), maxLines = 2)
            if (session.queuePaused) {
                TntTextButton(text = stringResource(R.string.session_queue_hold_resume), onClick = { store.setQueuePaused(session.id, false) })
            } else {
                TntTextButton(
                    text = stringResource(R.string.session_send_now),
                    onClick = { chat.queued.firstOrNull()?.let { store.sendQueuedNow(session.id, it.id) } },
                )
            }
            TntIcon("chevron_right", size = 14.dp, tint = colors.textTertiary)
        }
        chat.queued.take(2).forEachIndexed { index, message ->
            Row(Modifier.padding(top = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                Box(
                    Modifier.size(18.dp).clip(CircleShape).background(colors.surfaceRaised),
                    contentAlignment = Alignment.Center,
                ) {
                    TntText(text = "${index + 1}", style = TntType.labelSmall, color = colors.textPrimary, maxLines = 1)
                }
                TntSpacer(width = 8.dp)
                TntText(
                    text = message.text,
                    style = TntType.bodySmall,
                    color = colors.textSecondary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
            }
        }
    }
}

@Composable
private fun PendingInputCard(store: TntStore, session: Session, chat: Chat, request: InputRequest) {
    val colors = LocalTntColors.current
    Column(
        Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(14.dp))
            .background(colors.surface)
            .border(1.dp, colors.warning.copy(alpha = 0.35f), RoundedCornerShape(14.dp))
            .padding(12.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            TntIcon("warning", size = 16.dp)
            TntSpacer(width = 8.dp)
            TntText(
                text = request.title,
                style = TntType.bodyMedium,
                color = colors.textPrimary,
                modifier = Modifier.weight(1f),
                maxLines = 2,
            )
        }
        if (request.message.isNotBlank()) {
            TntSpacer(height = 6.dp)
            TntText(text = request.message, style = TntType.bodySmall, color = colors.textSecondary)
        }
        if (request.kind == InputKind.ToolConfirmation) {
            val tool = chat.turns.flatMap { it.parts }.filterIsInstance<ResponsePart.Tool>()
                .firstOrNull { it.toolCall.id == request.toolCallId }?.toolCall
            // 工具入参：优先使用服务端给出的 toolInput，回退到 invocationMessage。
            val initialInput = request.toolInput ?: tool?.invocationMessage.orEmpty()
            var edited by remember(request.id) { mutableStateOf(initialInput) }
            if (request.edits.isNotEmpty()) {
                TntSpacer(height = 8.dp)
                request.edits.take(4).forEach { path ->
                    TntText(
                        text = stringResource(R.string.permission_card_edit_file, path),
                        style = TntType.bodySmall,
                        color = colors.textSecondary,
                        maxLines = 1,
                    )
                }
                if (request.edits.size > 4) {
                    TntText(
                        text = stringResource(R.string.permission_card_show_all_changes),
                        style = TntType.bodySmall,
                        color = colors.accent,
                    )
                }
            }
            if (initialInput.isNotBlank()) {
                TntSpacer(height = 8.dp)
                TntText(
                    text = stringResource(R.string.remote_permission_tool_input),
                    style = TntType.labelSmall,
                    color = colors.textTertiary,
                )
                TntSpacer(height = 4.dp)
                if (request.editable) {
                    // 可编辑模式：放行前允许修改工具入参（对齐 Air 的 editable）。
                    BasicTextField(
                        value = edited,
                        onValueChange = { edited = it },
                        textStyle = TntType.monoSmall.copy(color = colors.codeText),
                        cursorBrush = SolidColor(colors.accent),
                        maxLines = 4,
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(8.dp))
                            .background(colors.snippetBackground)
                            .padding(10.dp),
                    )
                } else {
                    Box(
                        Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(8.dp))
                            .background(colors.snippetBackground)
                            .padding(10.dp),
                    ) {
                        TntText(text = initialInput, style = TntType.monoSmall, color = colors.codeText, maxLines = 3)
                    }
                }
            }
            TntSpacer(height = 10.dp)
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                request.options.forEachIndexed { index, option ->
                    val isDeny = option.kind == "deny" || option.label.contains("Deny", ignoreCase = true)
                    if (isDeny) {
                        TntTextButton(
                            text = option.label,
                            onClick = { store.respondInput(session.id, option.id) },
                            color = colors.danger,
                        )
                    } else {
                        TntButton(
                            text = option.label,
                            onClick = {
                                // 仅在可编辑且内容有变化时上报 editedToolInput。
                                val editedValue = edited.takeIf { request.editable && it != initialInput }
                                store.respondInput(session.id, option.id, editedValue)
                            },
                            style = if (index == 0) TntButtonStyle.Primary else TntButtonStyle.Secondary,
                            height = 36.dp,
                        )
                    }
                }
            }
        } else {
            ChatInputQuestions(store, session, request)
        }
    }
}

@Composable
private fun ChatInputQuestions(store: TntStore, session: Session, request: InputRequest) {
    val colors = LocalTntColors.current
    val answers = remember(request.id) { mutableStateMapOf<String, String>() }
    // 每题的可选备注（对应 Air 的 note）。
    val notes = remember(request.id) { mutableStateMapOf<String, String>() }
    var step by remember(request.id) { mutableStateOf(0) }
    val total = request.questions.size
    val question = request.questions.getOrNull(step)
    // 首次显示时填入默认值（Air 的 defaultValue）。
    LaunchedEffect(request.id) {
        request.questions.forEach { q ->
            q.defaultValue?.takeIf { it.isNotBlank() }?.let { answers[q.id] = it }
        }
    }
    if (question == null) return
    val answer = answers[question.id].orEmpty()
    // 多选题把已选项以分隔符拼接存放。
    val selectedIds = answer.split(QUESTION_SEP).filter { it.isNotEmpty() }
    TntSpacer(height = 8.dp)
    // 多个问题时展示步骤计数与上一题/下一题导航。
    if (total > 1) {
        TntText(
            text = stringResource(R.string.elicitation_card_step_counter, step + 1, total),
            style = TntType.labelSmall,
            color = colors.textTertiary,
        )
        TntSpacer(height = 4.dp)
    }
    TntText(text = question.message, style = TntType.bodySmall, color = colors.textPrimary)
    if (question.required) {
        TntSpacer(height = 4.dp)
        TntText(text = stringResource(R.string.elicitation_card_required), style = TntType.labelSmall, color = colors.warning)
    }
    TntSpacer(height = 6.dp)
    val kind = question.kind.lowercase()
    when {
        // 单选 / 多选：渲染带说明与推荐标记的选项列表。
        question.optionItems.isNotEmpty() -> {
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                question.optionItems.forEach { opt ->
                    val selected = if (question.multiple) opt.id in selectedIds else answer == opt.id
                    Column(
                        Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(10.dp))
                            .background(if (selected) colors.accentSoft else colors.surfaceRaised)
                            .clickable {
                                if (question.multiple) {
                                    val next = if (selected) selectedIds - opt.id else selectedIds + opt.id
                                    answers[question.id] = next.joinToString(QUESTION_SEP)
                                } else {
                                    answers[question.id] = if (selected) "" else opt.id
                                }
                            }
                            .padding(10.dp),
                    ) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            TntText(
                                text = opt.label + if (opt.recommended) " ★" else "",
                                style = TntType.bodySmall,
                                color = colors.textPrimary,
                                modifier = Modifier.weight(1f),
                            )
                            if (selected) TntIcon("check", size = 16.dp)
                        }
                        if (!opt.description.isNullOrBlank()) {
                            TntText(text = opt.description, style = TntType.labelSmall, color = colors.textSecondary)
                        }
                    }
                }
            }
            if (question.allowFreeformInput) {
                TntSpacer(height = 6.dp)
                QuestionField(
                    value = answer,
                    onChange = { answers[question.id] = it },
                    placeholder = stringResource(R.string.remote_question_answer_hint),
                    colors = colors,
                )
            }
        }
        // 布尔题：两个互斥选项。
        kind.contains("bool") -> {
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                listOf("true" to "True", "false" to "False").forEach { (value, label) ->
                    TntChip(
                        text = label,
                        selected = answer == value,
                        onClick = { answers[question.id] = value },
                        background = colors.surfaceRaised,
                        selectedBackground = colors.accentSoft,
                    )
                }
            }
        }
        // 多选题但无选项：退化为文本输入。
        questionsTextFallback(question) -> {
            QuestionField(
                value = answer,
                onChange = { answers[question.id] = it },
                placeholder = stringResource(R.string.remote_question_answer_hint),
                colors = colors,
            )
        }
    }
    TntSpacer(height = 8.dp)
    // 可选备注输入框：提示文案使用 Air 的 remote_question_note_hint。
    BasicTextField(
        value = notes[question.id].orEmpty(),
        onValueChange = { notes[question.id] = it },
        textStyle = TntType.bodySmall.copy(color = colors.textSecondary),
        cursorBrush = SolidColor(colors.accent),
        maxLines = 2,
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(8.dp))
            .background(colors.surfaceRaised)
            .padding(8.dp),
        decorationBox = { inner ->
            Box {
                if (notes[question.id].isNullOrEmpty()) {
                    TntText(text = stringResource(R.string.remote_question_note_hint), style = TntType.bodySmall, color = colors.textTertiary)
                }
                inner()
            }
        },
    )
    TntSpacer(height = 10.dp)
    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        if (step > 0) {
            TntTextButton(
                text = stringResource(R.string.remote_question_previous),
                onClick = { step-- },
                color = colors.textSecondary,
            )
        }
        if (!question.required) {
            TntTextButton(
                text = stringResource(R.string.elicitation_card_skip),
                onClick = {
                    answers[question.id] = ""
                    if (step < total - 1) {
                        step++
                    } else {
                        val payload = buildMap {
                            request.questions.forEach { q ->
                                val v = answers[q.id].orEmpty()
                                put(q.id, if (q.multiple) v.split(QUESTION_SEP).filter { it.isNotEmpty() }.joinToString(",") else v)
                            }
                        }
                        store.submitChatInput(session.id, payload, notes.toMap())
                    }
                },
                color = colors.textSecondary,
            )
        }
        Box(Modifier.weight(1f))
        // 当前题必填时禁用下一题/提交。
        val currentAnswered = !question.required || answer.isNotBlank()
        if (step < total - 1) {
            TntButton(
                text = stringResource(R.string.remote_question_next),
                onClick = { step++ },
                style = TntButtonStyle.Primary,
                height = 36.dp,
                enabled = currentAnswered,
            )
        } else {
            TntButton(
                text = stringResource(R.string.elicitation_card_submit),
                onClick = {
                    val payload = buildMap {
                        request.questions.forEach { q ->
                            val v = answers[q.id].orEmpty()
                            put(q.id, if (q.multiple) v.split(QUESTION_SEP).filter { it.isNotEmpty() }.joinToString(",") else v)
                        }
                    }
                    store.submitChatInput(session.id, payload, notes.toMap())
                },
                style = TntButtonStyle.Primary,
                height = 36.dp,
                enabled = request.questions.all { q -> !q.required || answers[q.id].orEmpty().isNotBlank() },
            )
        }
    }
}

/** 多选题分隔符：多个已选 ID 以该字符拼接存放在 answers 映射里。 */
private const val QUESTION_SEP = "\u0001"

// 无选项的单/多选或文本题使用输入框；此处只判断是否为纯文本输入场景。
private fun questionsTextFallback(question: InputQuestion): Boolean = question.optionItems.isEmpty()

/** 问题输入框：统一使用带占位提示的等宽文本框。 */
@Composable
private fun QuestionField(
    value: String,
    onChange: (String) -> Unit,
    placeholder: String,
    colors: TntColors,
) {
    BasicTextField(
        value = value,
        onValueChange = onChange,
        textStyle = TntType.bodySmall.copy(color = colors.textPrimary),
        cursorBrush = SolidColor(colors.accent),
        maxLines = 3,
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(8.dp))
            .background(colors.surfaceRaised)
            .padding(10.dp),
        decorationBox = { inner ->
            Box {
                if (value.isEmpty()) {
                    TntText(text = placeholder, style = TntType.bodySmall, color = colors.textTertiary)
                }
                inner()
            }
        },
    )
}

internal fun sessionContextPercent(session: Session): Int {
    val h = (session.id.hashCode() and 0x7fffffff) % 61
    return 18 + h
}

@Composable
private fun ContextUsageRing(percent: Int, onClick: () -> Unit) {
    val colors = LocalTntColors.current
    val ringColor = if (percent >= 80) colors.warning else colors.accent
    val used = (percent / 100f).coerceIn(0f, 1f)
    Box(
        Modifier
            .size(32.dp)
            .clip(CircleShape)
            .linkClickable(onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        Canvas(Modifier.size(17.dp)) {
            val stroke = 2.dp.toPx()
            val inset = stroke / 2f
            drawArc(
                color = colors.surfaceRaised,
                startAngle = -90f,
                sweepAngle = 360f,
                useCenter = false,
                topLeft = Offset(inset, inset),
                size = androidx.compose.ui.geometry.Size(size.width - stroke, size.height - stroke),
                style = androidx.compose.ui.graphics.drawscope.Stroke(width = stroke, cap = androidx.compose.ui.graphics.StrokeCap.Round),
            )
            drawArc(
                color = ringColor,
                startAngle = -90f,
                sweepAngle = 360f * used,
                useCenter = false,
                topLeft = Offset(inset, inset),
                size = androidx.compose.ui.geometry.Size(size.width - stroke, size.height - stroke),
                style = androidx.compose.ui.graphics.drawscope.Stroke(width = stroke, cap = androidx.compose.ui.graphics.StrokeCap.Round),
            )
        }
    }
}


/** 子代理只读对话页：展示子会话的消息、思考与工具调用，不提供输入。 */
@Composable
fun SubagentChatScreen(store: TntStore, sessionId: String, subagentId: String) {
    val state = store.state
    val colors = LocalTntColors.current
    val session = state.sessions.firstOrNull { it.id == sessionId }
    val chat = session?.activeChat ?: session?.chats?.firstOrNull()
    val sub = chat?.subagents?.firstOrNull { it.id == subagentId }
    Column(Modifier.fillMaxSize()) {
        TntTopBar(
            title = sub?.title?.ifBlank { null } ?: "Subagent",
            onBack = { store.back() },
            backIcon = "arrow_left",
            backContentDescription = stringResource(R.string.page_header_back),
        )
        if (sub == null) {
            TntEmptyState(
                icon = "ai_agent",
                title = "Subagent unavailable",
                message = "This subagent is no longer available",
            )
            return@Column
        }
        val owner = session ?: return@Column
        // 只读提示：标明所属父会话，与 Air 一致。
        TntText(
            text = "Subagent of " + (session?.title ?: "") + " · read-only",
            style = TntType.labelSmall,
            color = colors.textTertiary,
            modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 6.dp),
        )
        Column(
            Modifier
                .weight(1f)
                .fillMaxWidth()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 16.dp)
                .padding(bottom = 16.dp),
        ) {
            sub.turns.forEach { turn ->
                if (turn.userMessage != null) {
                    TntText(
                        text = turn.userMessage,
                        style = TntType.body,
                        color = colors.textSecondary,
                        modifier = Modifier.padding(vertical = 6.dp),
                    )
                }
                // 子代理对话同样把思考与工具调用聚合进 Work 分组。
                val workParts = turn.parts.filter { it is ResponsePart.Reasoning || it is ResponsePart.Tool }
                if (workParts.isNotEmpty()) {
                    TurnWorkGroup(store, owner, workParts, turn)
                    Spacer(Modifier.height(8.dp))
                }
                turn.parts.filterIsInstance<ResponsePart.Markdown>().forEach { part ->
                    TntMarkdown(part.content, onOpenLink = { store.openMarkdownTarget(it) })
                    Spacer(Modifier.height(8.dp))
                }
            }
        }
    }
}
