package com.barezen.tnt.ui

import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.detectDragGestures
import androidx.compose.foundation.gestures.drag
import androidx.compose.foundation.gestures.detectTapGestures
import com.barezen.tnt.R
import com.barezen.tnt.model.AgentInfo
import com.barezen.tnt.model.Appearance
import com.barezen.tnt.model.GroupBy
import com.barezen.tnt.model.ListOptions
import com.barezen.tnt.model.PermissionModes
import com.barezen.tnt.model.ResponsePart
import com.barezen.tnt.model.Session
import com.barezen.tnt.model.SessionStatus
import com.barezen.tnt.model.effortDisplay
import com.barezen.tnt.store.TntDialog
import com.barezen.tnt.store.TntSheet
import com.barezen.tnt.store.TntStore
import com.barezen.tnt.store.DemoData
import com.barezen.tnt.store.ComposerTarget
import com.barezen.tnt.store.ConfigurePage
import com.barezen.tnt.store.ConfirmAction
import com.barezen.tnt.store.DetailTab
import com.barezen.tnt.ui.components.TntButton
import com.barezen.tnt.ui.components.TntButtonStyle
import com.barezen.tnt.ui.components.TntChip
import com.barezen.tnt.ui.components.TntDialogCard
import com.barezen.tnt.ui.components.TntDiffView
import com.barezen.tnt.ui.components.TntDivider
import com.barezen.tnt.ui.components.TntEmptyState
import com.barezen.tnt.ui.components.TntIconButton
import com.barezen.tnt.ui.components.TntSegmented
import com.barezen.tnt.ui.components.TntSheetLayout
import com.barezen.tnt.ui.components.TntSpacer
import com.barezen.tnt.ui.components.TntText
import com.barezen.tnt.ui.components.TntTextButton
import com.barezen.tnt.ui.components.TntToggle
import com.barezen.tnt.ui.components.Spinner
import com.barezen.tnt.ui.components.StatsLabel
import com.barezen.tnt.ui.components.linkClickable
import com.barezen.tnt.ui.components.relativeTime
import com.barezen.tnt.ui.theme.TntShapes
import com.barezen.tnt.ui.theme.TntType
import com.barezen.tnt.ui.theme.LocalTntColors
import kotlin.math.roundToInt

@Composable
fun TntSheetHost(store: TntStore) {
    val sheet = store.state.sheet ?: return
    when (sheet) {
        is TntSheet.Configure -> ConfigureSheet(store, sheet)
        is TntSheet.Subagents -> SubagentsSheet(store, sheet)
        is TntSheet.ListOptionsSheet -> ListOptionsSheet(store, sheet.projectId)
        is TntSheet.AttachmentSource -> AttachmentSourceSheet(store, sheet.target)
        is TntSheet.TaskMenu -> TaskMenuSheet(store, sheet.sessionId)
        is TntSheet.RemoteAdd -> RemoteAddSheet(store, sheet)
        is TntSheet.BalanceSettings -> BalanceSettingsSheet(store)
        is TntSheet.TaskDetails -> TaskDetailsSheet(store, sheet.sessionId, sheet.tab)
        is TntSheet.ToolDetail -> ToolDetailSheet(store, sheet)
        is TntSheet.Queue -> QueueSheet(store, sheet.sessionId)
        is TntSheet.QueueMessageActions -> QueueMessageActionsSheet(store, sheet.sessionId, sheet.messageId)
        is TntSheet.Pairing -> PairingSheet(store, sheet)
        is TntSheet.EnvironmentPicker -> EnvironmentPickerSheet(store, sheet.fromSettings)
        is TntSheet.Projects -> ProjectsSheet(store, sheet.selected)
        is TntSheet.ReviewDetail -> ReviewDetailSheet(store, sheet.reviewId)
        is TntSheet.SessionUsage -> SessionUsageSheet(store, sheet.sessionId)
        is TntSheet.HomeMenu -> HomeMenuSheet(store)
        is TntSheet.ModelDetails -> {
            val agent = store.state.agents.firstOrNull { it.id == sheet.agentId }
            val model = agent?.models?.firstOrNull { it.id == sheet.modelId }
            TntSheetLayout(title = stringResource(R.string.agent_selector_model), onDismiss = { store.closeSheet() }) {
                Column(Modifier.padding(16.dp)) {
                    TntText(text = model?.name ?: "", style = TntType.bodyMedium, color = LocalTntColors.current.textPrimary)
                    TntText(text = model?.details ?: "", style = TntType.bodySmall, color = LocalTntColors.current.textSecondary)
                }
            }
        }
    }
}

@Composable
private fun ToolDetailSheet(store: TntStore, sheet: TntSheet.ToolDetail) {
    val colors = LocalTntColors.current
    val session = store.state.sessions.firstOrNull { it.id == sheet.sessionId }
    val tool = session?.chats.orEmpty()
        .flatMap { it.turns }
        .flatMap { it.parts }
        .filterIsInstance<ResponsePart.Tool>()
        .firstOrNull { it.toolCall.id == sheet.toolCallId }
        ?.toolCall
    if (tool == null) {
        LaunchedEffect(sheet) { store.closeSheet() }
        return
    }
    val clipboard = LocalClipboardManager.current
    val kind = toolKind(tool)
    val title = toolTitle(tool)
    val primaryText = toolCommandText(tool)
    val outputText = toolOutputText(tool)
    val primaryLabel = when (kind) {
        ToolKind.Command -> "Command"
        ToolKind.Edit, ToolKind.Read -> "File"
        else -> "Arguments"
    }
    val copyLabel = if (kind == ToolKind.Command) {
        stringResource(R.string.copyable_invocation_copy_command)
    } else {
        stringResource(R.string.copyable_invocation_copy_arguments)
    }
    val copiedMessage = stringResource(R.string.task_details_copied_description, copyLabel)

    Box(Modifier.fillMaxSize()) {
        Box(
            Modifier
                .fillMaxSize()
                .background(colors.scrim)
                .clickable(interactionSource = remember { MutableInteractionSource() }, indication = null) {
                    store.closeSheet()
                },
        )
        Column(
            Modifier
                .fillMaxWidth()
                .align(Alignment.BottomCenter)
                .clip(TntShapes.sheet)
                .background(colors.background)
                .clickable(interactionSource = remember { MutableInteractionSource() }, indication = null) {},
        ) {
            Box(Modifier.fillMaxWidth().padding(top = 8.dp), contentAlignment = Alignment.Center) {
                Box(Modifier.size(width = 32.dp, height = 4.dp).clip(CircleShape).background(colors.divider))
            }
            Row(
                Modifier.fillMaxWidth().padding(start = 8.dp, end = 16.dp, top = 4.dp, bottom = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                TntIconButton(
                    icon = "chevron_left",
                    onClick = { store.closeSheet() },
                    size = 44.dp,
                    iconSize = 22.dp,
                    tint = colors.textPrimary,
                )
                TntText(
                    text = title,
                    style = TntType.body.copy(fontSize = 18.sp, lineHeight = 24.sp, fontWeight = FontWeight.Medium),
                    color = colors.textPrimary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f).padding(start = 4.dp),
                )
            }
            Column(
                Modifier
                    .fillMaxWidth()
                    .heightIn(max = 620.dp)
                    .verticalScroll(rememberScrollState())
                    .padding(horizontal = 16.dp)
                    .padding(top = 8.dp, bottom = 28.dp),
            ) {
                if (primaryText.isNotBlank()) {
                    TntText(
                        text = primaryLabel,
                        style = TntType.bodyMedium,
                        color = colors.textSecondary,
                        modifier = Modifier.padding(start = 2.dp, bottom = 8.dp),
                    )
                    Box(
                        Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(12.dp))
                            .background(colors.surface),
                    ) {
                        TntText(
                            text = primaryText,
                            style = TntType.mono.copy(fontSize = 15.sp, lineHeight = 23.sp),
                            color = colors.textPrimary,
                            softWrap = true,
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(start = 14.dp, top = 14.dp, bottom = 14.dp, end = 48.dp),
                        )
                        TntIconButton(
                            icon = "copy",
                            onClick = {
                                clipboard.setText(AnnotatedString(primaryText))
                                store.showSnackbar(copiedMessage)
                            },
                            modifier = Modifier.align(Alignment.TopEnd).padding(6.dp),
                            size = 32.dp,
                            iconSize = 16.dp,
                            tint = colors.textSecondary,
                            contentDescription = copyLabel,
                        )
                    }
                }
                if (outputText.isNotBlank()) {
                    Spacer(Modifier.height(18.dp))
                    TntText(
                        text = "Result",
                        style = TntType.bodyMedium,
                        color = colors.textSecondary,
                        modifier = Modifier.padding(start = 2.dp, bottom = 8.dp),
                    )
                    Box(
                        Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(12.dp))
                            .background(colors.surface)
                            .padding(14.dp),
                    ) {
                        TntText(
                            text = outputText,
                            style = TntType.mono.copy(fontSize = 15.sp, lineHeight = 24.sp),
                            color = colors.textPrimary,
                            softWrap = true,
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun SubagentsSheet(store: TntStore, sheet: TntSheet.Subagents) {
    val colors = LocalTntColors.current
    val session = store.state.sessions.firstOrNull { it.id == sheet.sessionId }
    val chat = session?.activeChat ?: session?.chats?.firstOrNull()
    val subagents = chat?.subagents.orEmpty()
    val running = subagents.filter { it.status == "running" }
    val finished = subagents.filter { it.status != "running" }
    TntSheetLayout(title = "Subagents", onDismiss = { store.closeSheet() }) {
        Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp).padding(bottom = 20.dp)) {
            if (subagents.isEmpty()) {
                TntText(text = "No subagents", style = TntType.bodySmall, color = colors.textSecondary)
            }
            @Composable fun row(item: com.barezen.tnt.model.Subagent) {
                Row(
                    Modifier
                        .fillMaxWidth()
                        .linkClickable { store.openSubagent(sheet.sessionId, item.id) }
                        .padding(vertical = 10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    TntIcon("ai_agent", size = 18.dp, tint = colors.textSecondary)
                    TntSpacer(width = 10.dp)
                    Column(Modifier.weight(1f)) {
                        TntText(
                            text = item.title.ifBlank { "Subagent" },
                            style = TntType.body,
                            color = colors.textPrimary,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                        if (item.description.isNotBlank()) {
                            TntText(
                                text = item.description,
                                style = TntType.labelSmall,
                                color = colors.textSecondary,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                    TntIcon("chevron_right", size = 16.dp, tint = colors.textTertiary)
                }
            }
            if (running.isNotEmpty()) {
                TntText(text = "Running", style = TntType.labelSmall, color = colors.textTertiary)
                TntSpacer(height = 4.dp)
                running.forEach { row(it) }
            }
            if (finished.isNotEmpty()) {
                TntSpacer(height = 8.dp)
                TntText(text = "Finished (" + finished.size + ")", style = TntType.labelSmall, color = colors.textTertiary)
                TntSpacer(height = 4.dp)
                finished.forEach { row(it) }
            }
        }
    }
}

@Composable
private fun ConfigureSheet(store: TntStore, sheet: TntSheet.Configure) {
    val state = store.state
    val colors = LocalTntColors.current
    val session = sheet.sessionId?.let { id -> state.sessions.firstOrNull { it.id == id } }
    val agentId = session?.agentId ?: state.draftAgentId
    val agent = state.agents.firstOrNull { it.id == agentId } ?: state.agents.first()
    val model = agent.models.firstOrNull { it.id == (session?.modelId ?: state.draftModelId) } ?: agent.defaultModel
    val effort = session?.effort ?: state.draftEffort
    val levels = model.effortLevels
    val language = androidx.compose.ui.platform.LocalConfiguration.current.locales[0].language
    // ACP 实时配置项优先，未连接时回退到 Agent 预设。
    val acpOptions = session?.configOptions.orEmpty()
    val acpModeOption = acpOptions.firstOrNull { it.id == "mode" || it.id == "modeId" }
    val acpBooleanOptions = acpOptions.filter { it.type == "boolean" }
    val modeValues = acpModeOption?.options.orEmpty()
    val modeOptions = if (modeValues.isNotEmpty()) modeValues.map { it.id } else agent.modes.ifEmpty { PermissionModes }
    fun modeLabel(id: String): String = modeValues.firstOrNull { it.id == id }?.name ?: id
    val currentMode = (acpModeOption?.currentValue?.takeIf { it.isNotBlank() }
        ?: session?.mode?.takeIf { it.isNotBlank() }
        ?: state.draftMode.takeIf { it.isNotBlank() })
        ?.takeIf { it in modeOptions } ?: modeOptions.firstOrNull().orEmpty()
    val ultracode = session?.ultracode ?: state.draftUltracode
    // 会话发出第一条消息后，不同存储格式的 Agent 不可再切换。
    val sessionStarted = store.sessionStarted(sheet.sessionId)

    when (sheet.page) {
        ConfigurePage.Main -> TntSheetLayout(
            title = stringResource(R.string.agent_selector_title),
            onDismiss = { store.closeSheet() },
        ) {
            Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp).padding(bottom = 20.dp)) {
                Column(Modifier.fillMaxWidth().clip(TntShapes.card).background(colors.surface)) {
                    ConfigureRow(
                        label = stringResource(R.string.agent_selector_agent),
                        value = agent.name,
                        onClick = { store.setConfigurePage(ConfigurePage.Agent) },
                    )
                    TntDivider()
                    ConfigureRow(
                        label = stringResource(R.string.mode_label),
                        value = modeLabel(currentMode),
                        onClick = { store.setConfigurePage(ConfigurePage.Mode) },
                    )
                    TntDivider()
                    ConfigureRow(
                        label = stringResource(R.string.agent_selector_model),
                        value = model.name,
                        onClick = { store.setConfigurePage(ConfigurePage.Model) },
                    )
                    // ACP 下发的其他选择项（例如 Claude 插件提供的 Subagent / 人设）。
                    acpOptions
                        .filter { it.type != "boolean" && it.id != "mode" && it.id != "modeId" && it.id != "model" && it.id != "modelId" }
                        .forEach { opt ->
                            TntDivider()
                            val current = opt.options.firstOrNull { it.id == opt.currentValue }?.name ?: opt.currentValue
                            ConfigureRow(
                                label = opt.name,
                                value = current,
                                onClick = { store.setConfigureOptionPage(opt.id) },
                            )
                        }
                }
                TntSpacer(height = 22.dp)
                Row(verticalAlignment = Alignment.CenterVertically) {
                    TntText(
                        text = stringResource(R.string.effort_selector_title) + ": ",
                        style = TntType.body,
                        color = colors.textSecondary,
                    )
                    TntText(text = effortDisplay(effort, language), style = TntType.body, color = colors.textPrimary)
                }
                TntSpacer(height = 10.dp)
                StepSlider(
                    levels = levels.map { effortDisplay(it, language) },
                    selected = levels.indexOf(effort).coerceAtLeast(0),
                    onSelect = { index ->
                        store.selectEffort(sheet.sessionId, levels[index])
                    },
                )
            }
        }

        ConfigurePage.Agent -> TntSheetLayout(
            title = stringResource(R.string.agent_selector_select_agent),
            onDismiss = { store.closeSheet() },
            onBack = { store.setConfigurePage(ConfigurePage.Main) },
        ) {
            Column(
                Modifier.fillMaxWidth().heightIn(max = 520.dp).verticalScroll(rememberScrollState()).padding(bottom = 16.dp),
            ) {
                if (sessionStarted) {
                    TntText(
                        text = "会话已开始，仅可切换到同存储格式的 Agent",
                        style = TntType.labelSmall,
                        color = colors.textSecondary,
                        modifier = Modifier.padding(horizontal = 16.dp).padding(bottom = 8.dp),
                    )
                }
                state.agents.forEach { item ->
                    val allowed = !sessionStarted || item.format == agent.format
                    AgentPickerRow(
                        agent = item,
                        selected = item.id == agent.id,
                        enabled = allowed,
                        onClick = { store.selectAgent(sheet.sessionId, item.id) },
                    )
                }
            }
        }

        ConfigurePage.Model -> TntSheetLayout(
            title = stringResource(R.string.agent_selector_model),
            onDismiss = { store.closeSheet() },
            onBack = { store.setConfigurePage(ConfigurePage.Main) },
        ) {
            Column(
                Modifier.fillMaxWidth().heightIn(max = 520.dp).verticalScroll(rememberScrollState()).padding(bottom = 16.dp),
            ) {
                agent.models.forEach { item ->
                    ModelPickerRow(
                        agent = agent,
                        name = item.name,
                        details = if (item.vendor != null) stringResource(R.string.agent_selector_model_details, item.vendor, item.details ?: "") else item.details ?: "",
                        selected = item.id == model.id,
                        onClick = { store.selectModel(sheet.sessionId, item.id) },
                    )
                }
            }
        }

        ConfigurePage.Option -> {
            val option = acpOptions.firstOrNull { it.id == sheet.optionId }
            TntSheetLayout(
                title = option?.name ?: "Option",
                onDismiss = { store.closeSheet() },
                onBack = { store.setConfigurePage(ConfigurePage.Main) },
            ) {
                Column(Modifier.fillMaxWidth().padding(bottom = 16.dp)) {
                    option?.options.orEmpty().forEach { value ->
                        Row(
                            Modifier
                                .fillMaxWidth()
                                .linkClickable { store.selectAcpSelectOption(sheet.sessionId, option?.id ?: "", value.id) }
                                .padding(horizontal = 16.dp, vertical = 14.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Column(Modifier.weight(1f)) {
                                TntText(text = value.name, style = TntType.body, color = colors.textPrimary)
                                if (!value.description.isNullOrBlank()) {
                                    TntText(text = value.description, style = TntType.labelSmall, color = colors.textSecondary)
                                }
                            }
                            if (value.id == option?.currentValue) {
                                TntIcon("mobile_checkmark", size = 16.dp, tint = colors.accent)
                            }
                        }
                    }
                }
            }
        }

        ConfigurePage.Mode -> TntSheetLayout(
            title = stringResource(R.string.mode_label),
            onDismiss = { store.closeSheet() },
            onBack = { store.setConfigurePage(ConfigurePage.Main) },
        ) {
            Column(Modifier.fillMaxWidth().padding(bottom = 16.dp)) {
                modeOptions.forEach { mode ->
                    Row(
                        Modifier.fillMaxWidth().linkClickable { store.selectMode(sheet.sessionId, mode) }.padding(horizontal = 16.dp, vertical = 14.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        TntText(text = modeLabel(mode), style = TntType.body, color = colors.textPrimary, modifier = Modifier.weight(1f))
                        if (mode == currentMode) {
                            TntIcon("mobile_checkmark", size = 16.dp, tint = colors.accent)
                        }
                    }
                }
                // ACP 下发的布尔开关选项（如 Ultracode）同样放在模式列表下方。
                acpBooleanOptions.forEach { option ->
                    TntDivider(Modifier.padding(horizontal = 16.dp))
                    val enabled = option.currentValue == "true" || option.currentValue == "1"
                    Row(
                        Modifier
                            .fillMaxWidth()
                            .linkClickable { store.setAcpConfigOption(sheet.sessionId, option.id, (!enabled).toString()) }
                            .padding(horizontal = 16.dp, vertical = 12.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Column(Modifier.weight(1f)) {
                            TntText(text = option.name, style = TntType.body, color = colors.textPrimary)
                            if (!option.description.isNullOrBlank()) {
                                TntText(text = option.description, style = TntType.labelSmall, color = colors.textSecondary)
                            }
                        }
                        com.barezen.tnt.ui.components.TntToggle(
                            checked = enabled,
                            onCheckedChange = { store.setAcpConfigOption(sheet.sessionId, option.id, it.toString()) },
                        )
                    }
                }
                // Ultracode 是开关而不是模式（对应 Air 在模式列表下方的按钮）。
                if (agent.id == "claude-code" && acpBooleanOptions.none { it.name.contains("ultra", true) }) {
                    TntDivider(Modifier.padding(horizontal = 16.dp))
                    Row(
                        Modifier
                            .fillMaxWidth()
                            .linkClickable { store.setUltracode(sheet.sessionId, !ultracode) }
                            .padding(horizontal = 16.dp, vertical = 12.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Column(Modifier.weight(1f)) {
                            TntText(text = "Ultracode", style = TntType.body, color = colors.textPrimary)
                            TntText(
                                text = "使用更高推理强度进行深度分析",
                                style = TntType.labelSmall,
                                color = colors.textSecondary,
                            )
                        }
                        com.barezen.tnt.ui.components.TntToggle(
                            checked = ultracode,
                            onCheckedChange = { store.setUltracode(sheet.sessionId, it) },
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun ConfigureRow(label: String, value: String, onClick: () -> Unit) {
    val colors = LocalTntColors.current
    Row(
        Modifier.fillMaxWidth().height(48.dp).linkClickable(onClick = onClick).padding(horizontal = 16.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        TntText(text = label, style = TntType.body, color = colors.textPrimary, modifier = Modifier.weight(1f))
        TntText(text = value, style = TntType.body, color = colors.textSecondary, maxLines = 1)
        TntSpacer(width = 6.dp)
        TntIcon("chevron_right", size = 14.dp, tint = colors.textTertiary)
    }
}

@Composable
private fun AgentPickerRow(agent: AgentInfo, selected: Boolean, enabled: Boolean = true, onClick: () -> Unit) {
    val colors = LocalTntColors.current
    Row(
        Modifier
            .fillMaxWidth()
            .linkClickable { if (enabled) onClick() }
            .padding(horizontal = 16.dp, vertical = 10.dp)
            .then(if (enabled) Modifier else Modifier.alpha(0.38f)),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.size(32.dp).clip(CircleShape).background(colors.surface), contentAlignment = Alignment.Center) {
            TntIcon(agent.icon, size = 20.dp)
        }
        TntSpacer(width = 12.dp)
        Column(Modifier.weight(1f)) {
            TntText(text = agent.name, style = TntType.bodyMedium, color = colors.textPrimary, maxLines = 1)
            TntText(text = agent.description, style = TntType.labelSmall, color = colors.textSecondary, maxLines = 1)
        }
        if (selected) TntIcon("mobile_checkmark", size = 16.dp, tint = colors.accent)
    }
}

@Composable
private fun ModelPickerRow(agent: AgentInfo, name: String, details: String, selected: Boolean, onClick: () -> Unit) {
    val colors = LocalTntColors.current
    Row(
        Modifier.fillMaxWidth().linkClickable(onClick = onClick).padding(horizontal = 16.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        TntIcon(agent.icon, size = 18.dp)
        TntSpacer(width = 12.dp)
        Column(Modifier.weight(1f)) {
            TntText(text = name, style = TntType.bodyMedium, color = colors.textPrimary, maxLines = 1)
            if (details.isNotBlank()) {
                TntText(text = details, style = TntType.labelSmall, color = colors.textSecondary, maxLines = 1)
            }
        }
        if (selected) TntIcon("mobile_checkmark", size = 16.dp, tint = colors.accent)
    }
}

@Composable
private fun StepSlider(levels: List<String>, selected: Int, onSelect: (Int) -> Unit) {
    val count = levels.size.coerceAtLeast(2)
    val selectedIndex = selected.coerceIn(0, count - 1)
    val accent = LocalTntColors.current.accent
    var thumbIndex by remember { mutableFloatStateOf(selectedIndex.toFloat()) }
    LaunchedEffect(selectedIndex) { thumbIndex = selectedIndex.toFloat() }
    BoxWithConstraints(
        Modifier
            .fillMaxWidth()
            .height(48.dp)
            .clip(RoundedCornerShape(24.dp))
            .background(Color(0xFF222325)),
    ) {
        val widthPx = constraints.maxWidth.toFloat().coerceAtLeast(1f)
        val density = androidx.compose.ui.platform.LocalDensity.current
        val insetPx = with(density) { 24.dp.toPx() }
        val usable = (widthPx - insetPx * 2f).coerceAtLeast(1f)
        fun indexAt(x: Float): Float = (((x - insetPx) / usable).coerceIn(0f, 1f) * (count - 1))
        Box(
            Modifier
                .fillMaxSize()
                .pointerInput(count, widthPx) {
                    awaitEachGesture {
                        val down = awaitFirstDown(requireUnconsumed = false)
                        thumbIndex = indexAt(down.position.x)
                        drag(down.id) { change ->
                            thumbIndex = indexAt(change.position.x)
                            change.consume()
                        }
                        val finalIndex = thumbIndex.roundToInt().coerceIn(0, count - 1)
                        thumbIndex = finalIndex.toFloat()
                        if (finalIndex != selectedIndex) onSelect(finalIndex)
                    }
                },
        ) {
            Canvas(Modifier.fillMaxSize()) {
                val step = usable / (count - 1)
                val thumbCenterX = insetPx + step * thumbIndex
                val thumbRadius = 18.dp.toPx()
                val fillWidth = (thumbCenterX + thumbRadius + 6.dp.toPx()).coerceAtMost(size.width)
                drawRoundRect(
                    color = accent,
                    topLeft = Offset(0f, 0f),
                    size = Size(fillWidth, size.height),
                    cornerRadius = CornerRadius(size.height / 2f),
                )
                repeat(count) { index ->
                    val x = insetPx + step * index
                    val onSelected = x <= thumbCenterX + 1f
                    drawCircle(
                        color = if (onSelected) Color(0xFF5CA1ED) else Color(0xFF3E3F40),
                        radius = 2.dp.toPx(),
                        center = Offset(x, size.height / 2f),
                    )
                }
                drawCircle(
                    color = Color.White,
                    radius = thumbRadius,
                    center = Offset(thumbCenterX, size.height / 2f),
                )
            }
        }
    }
}

@Composable
private fun ListOptionsSheet(store: TntStore, projectId: String?) {
    val state = store.state
    val colors = LocalTntColors.current
    val options = state.listOptions
    val mainTitle = stringResource(R.string.ij_air_session_list_options_title)
    val filterTitle = stringResource(R.string.ij_air_session_list_options_filter_sessions)
    val showTitle = stringResource(R.string.ij_air_session_list_options_show)
    val statusesTitle = stringResource(R.string.ij_air_session_list_options_statuses)
    val visibleTitle = stringResource(R.string.ij_air_session_list_options_sessions_visible)
    val groupTitle = stringResource(R.string.ij_air_session_list_options_group_by)
    var page by remember { mutableStateOf(0) }
    val title = when (page) {
        1 -> filterTitle
        2 -> showTitle
        3 -> statusesTitle
        4 -> visibleTitle
        5 -> groupTitle
        else -> mainTitle
    }
    val timeLabel = stringResource(R.string.ij_air_session_list_options_time)
    val costLabel = stringResource(R.string.ij_air_session_list_options_cost)
    val changesLabel = stringResource(R.string.ij_air_session_list_options_changes)
    val activeLabel = stringResource(R.string.session_list_filter_active)
    val archivedLabel = stringResource(R.string.task_list_options_archived)
    val allLabel = stringResource(R.string.session_list_all)
    val inProgressLabel = stringResource(R.string.session_list_in_progress)
    val inputRequiredLabel = stringResource(R.string.session_list_input_required)
    val unreadLabel = stringResource(R.string.task_list_item_unread)
    val dateLabel = stringResource(R.string.task_list_options_date)
    val statusLabel = stringResource(R.string.task_list_options_status)
    val projectLabel = stringResource(R.string.factory_inbox_filter_project)
    val noGroupingLabel = stringResource(R.string.task_list_options_no_grouping)
    val allSessionsLabel = stringResource(R.string.session_list_all_sessions)

    val filterValue = when (options.archiveMode) {
        "archived" -> archivedLabel
        "all" -> allLabel
        else -> activeLabel
    }
    val showValue = listOfNotNull(
        timeLabel.takeIf { options.showTime },
        costLabel.takeIf { options.showCost },
        changesLabel.takeIf { options.showChanges },
    ).joinToString(", ").ifEmpty { "—" }
    val runningOn = SessionStatus.Running in options.visibleStatuses
    val inputOn = SessionStatus.WaitingForInput in options.visibleStatuses
    val statusValue = if (runningOn && inputOn && options.showUnread) allLabel else listOfNotNull(
        inProgressLabel.takeIf { runningOn },
        inputRequiredLabel.takeIf { inputOn },
        unreadLabel.takeIf { options.showUnread },
    ).joinToString(", ").ifEmpty { "—" }
    val visibleValue = if (options.sessionsVisible <= 0) allSessionsLabel else stringResource(R.string.session_list_sessions_count, options.sessionsVisible)
    val groupValue = when (options.groupBy) {
        GroupBy.Date -> dateLabel
        GroupBy.Status -> statusLabel
        GroupBy.Unread -> unreadLabel
        GroupBy.Repository -> projectLabel
        GroupBy.None -> noGroupingLabel
    }

    TntSheetLayout(
        title = title,
        onDismiss = { store.closeSheet() },
        onBack = if (page != 0) {
            { page = 0 }
        } else {
            null
        },
    ) {
        Column(
            Modifier
                .fillMaxWidth()
                .heightIn(max = 560.dp)
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 12.dp)
                .padding(bottom = 24.dp),
        ) {
            when (page) {
                0 -> {
                    ListOptionsLinkRow(title = filterTitle, value = filterValue, onClick = { page = 1 })
                    TntSpacer(height = 20.dp)
                    ListOptionsLinkRow(title = showTitle, value = showValue, onClick = { page = 2 })
                    TntSpacer(height = 2.dp)
                    ListOptionsLinkRow(title = statusesTitle, value = statusValue, onClick = { page = 3 })
                    TntSpacer(height = 2.dp)
                    ListOptionsLinkRow(title = visibleTitle, value = visibleValue, onClick = { page = 4 })
                    TntSpacer(height = 20.dp)
                    ListOptionsLinkRow(title = groupTitle, value = groupValue, onClick = { page = 5 })
                }
                1 -> {
                    listOf(
                        "active" to activeLabel,
                        "archived" to archivedLabel,
                        "all" to allLabel,
                    ).forEachIndexed { index, (value, label) ->
                        if (index > 0) TntSpacer(height = 2.dp)
                        ListOptionsChoiceRow(
                            title = label,
                            selected = options.archiveMode == value,
                            leadingCheckbox = false,
                            onClick = {
                                store.updateListOptions { it.copy(archiveMode = value, showArchived = value != "active") }
                                page = 0
                            },
                        )
                    }
                }
                2 -> {
                    // 「显示」页：图标 + 名称一行，右侧对勾表示已开启（与原版 Air 一致）
                    val rows = listOf(
                        Triple("clock", timeLabel, options.showTime) to { on: Boolean -> store.updateListOptions { it.copy(showTime = on) } },
                        Triple("cost", costLabel, options.showCost) to { on: Boolean -> store.updateListOptions { it.copy(showCost = on) } },
                        Triple("recent_changes", changesLabel, options.showChanges) to { on: Boolean -> store.updateListOptions { it.copy(showChanges = on) } },
                    )
                    rows.forEachIndexed { index, (spec, toggle) ->
                        val (icon, label, checked) = spec
                        if (index > 0) TntSpacer(height = 2.dp)
                        Row(
                            Modifier
                                .fillMaxWidth()
                                .height(52.dp)
                                .clip(RoundedCornerShape(12.dp))
                                .background(colors.surface)
                                .linkClickable { toggle(!checked) }
                                .padding(horizontal = 16.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            TntIcon(name = icon, size = 22.dp, tint = colors.textPrimary)
                            TntSpacer(width = 12.dp)
                            TntText(text = label, style = TntType.body, color = colors.textPrimary, modifier = Modifier.weight(1f))
                            if (checked) {
                                TntIcon(name = "checkmark", size = 20.dp, tint = colors.textPrimary)
                            }
                        }
                    }
                }
                3 -> {
                    val rows = listOf(
                        ChoiceSpec(inProgressLabel, runningOn) { on ->
                            store.updateListOptions { o ->
                                o.copy(visibleStatuses = if (on) o.visibleStatuses + SessionStatus.Running else o.visibleStatuses - SessionStatus.Running)
                            }
                        },
                        ChoiceSpec(inputRequiredLabel, inputOn) { on ->
                            store.updateListOptions { o ->
                                val set = if (on) o.visibleStatuses + setOf(SessionStatus.WaitingForInput, SessionStatus.NeedsApproval)
                                else o.visibleStatuses - setOf(SessionStatus.WaitingForInput, SessionStatus.NeedsApproval)
                                o.copy(visibleStatuses = set)
                            }
                        },
                        ChoiceSpec(unreadLabel, options.showUnread) { on -> store.updateListOptions { it.copy(showUnread = on) } },
                    )
                    rows.forEachIndexed { index, row ->
                        if (index > 0) TntSpacer(height = 2.dp)
                        ListOptionsChoiceRow(
                            title = row.label,
                            selected = row.checked,
                            leadingCheckbox = true,
                            onClick = { row.onToggle(!row.checked) },
                        )
                    }
                }
                4 -> {
                    val rows = listOf(
                        5 to stringResource(R.string.session_list_sessions_count, 5),
                        10 to stringResource(R.string.session_list_sessions_count, 10),
                        15 to stringResource(R.string.session_list_sessions_count, 15),
                        0 to allSessionsLabel,
                    )
                    rows.forEachIndexed { index, (count, label) ->
                        if (index > 0) TntSpacer(height = 2.dp)
                        ListOptionsChoiceRow(
                            title = label,
                            selected = options.sessionsVisible == count,
                            leadingCheckbox = false,
                            onClick = {
                                store.updateListOptions { it.copy(sessionsVisible = count) }
                                page = 0
                            },
                        )
                    }
                }
                5 -> {
                    val rows = listOf(
                        Triple(dateLabel, GroupBy.Date, "calendar"),
                        Triple(statusLabel, GroupBy.Status, "progress"),
                        Triple(unreadLabel, GroupBy.Unread, "thread_status_unread"),
                        Triple(projectLabel, GroupBy.Repository, "project"),
                    )
                    rows.forEachIndexed { index, (label, group, icon) ->
                        if (index > 0) TntSpacer(height = 2.dp)
                        ListOptionsChoiceRow(
                            title = label,
                            selected = options.groupBy == group,
                            leadingCheckbox = false,
                            leadingIcon = icon,
                            onClick = {
                                store.updateListOptions { it.copy(groupBy = group) }
                                page = 0
                            },
                        )
                    }
                    TntSpacer(height = 8.dp)
                    TntDivider()
                    TntSpacer(height = 4.dp)
                    ListOptionsChoiceRow(
                        title = noGroupingLabel,
                        selected = options.groupBy == GroupBy.None,
                        leadingCheckbox = false,
                        leadingIcon = "collapse_all",
                        onClick = {
                            store.updateListOptions { it.copy(groupBy = GroupBy.None) }
                            page = 0
                        },
                    )
                }
            }
        }
    }
}

private data class ChoiceSpec(val label: String, val checked: Boolean, val onToggle: (Boolean) -> Unit)

@Composable
private fun ListOptionsLinkRow(title: String, value: String, onClick: () -> Unit) {
    val colors = LocalTntColors.current
    Row(
        Modifier
            .fillMaxWidth()
            .height(48.dp)
            .clip(RoundedCornerShape(12.dp))
            .background(colors.surface)
            .linkClickable(onClick = onClick)
            .padding(horizontal = 16.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        TntText(text = title, style = TntType.body, color = colors.textPrimary, modifier = Modifier.weight(1f), maxLines = 1)
        TntText(text = value, style = TntType.body, color = colors.textSecondary, maxLines = 1)
        TntSpacer(width = 8.dp)
        TntIcon("chevron_right", size = 16.dp, tint = colors.textTertiary)
    }
}

@Composable
private fun ListOptionsChoiceRow(
    title: String,
    selected: Boolean,
    leadingCheckbox: Boolean,
    onClick: () -> Unit,
    leadingIcon: String? = null,
) {
    val colors = LocalTntColors.current
    Row(
        Modifier
            .fillMaxWidth()
            .height(48.dp)
            .clip(RoundedCornerShape(12.dp))
            .background(colors.surface)
            .linkClickable(onClick = onClick)
            .padding(horizontal = 16.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (leadingIcon != null) {
            TntIcon(name = leadingIcon, size = 22.dp, tint = colors.textPrimary)
            TntSpacer(width = 12.dp)
        } else if (leadingCheckbox) {
            if (selected) {
                TntIcon("checkbox_checked", size = 22.dp, tint = colors.accent)
            } else {
                Box(
                    Modifier
                        .size(20.dp)
                        .clip(RoundedCornerShape(4.dp))
                        .border(1.5.dp, colors.textSecondary, RoundedCornerShape(4.dp)),
                )
            }
            TntSpacer(width = 12.dp)
        }
        TntText(text = title, style = TntType.body, color = colors.textPrimary, modifier = Modifier.weight(1f), maxLines = 1)
        if (selected) {
            TntIcon("checkmark", size = 18.dp, tint = colors.textSecondary)
        }
    }
}

@Composable
private fun AttachmentSourceSheet(store: TntStore, target: ComposerTarget) {
    val colors = LocalTntColors.current
    TntSheetLayout(title = "", onDismiss = { store.closeSheet() }) {
        Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp).padding(bottom = 20.dp)) {
            SourceRow(icon = "ai_snapshot", title = stringResource(R.string.chat_input_image_sources_camera), onClick = { store.pickAttachment("camera") })
            SourceRow(icon = "image_outline", title = stringResource(R.string.chat_input_image_sources_photos), onClick = { store.pickAttachment("photos") })
            SourceRow(icon = "ai_file_attachment", title = stringResource(R.string.chat_input_image_sources_files), onClick = { store.pickAttachment("files") })
        }
    }
}

@Composable
private fun SourceRow(icon: String, title: String, onClick: () -> Unit) {
    val colors = LocalTntColors.current
    Row(
        Modifier.fillMaxWidth().linkClickable(onClick = onClick).padding(vertical = 14.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.size(36.dp).clip(CircleShape).background(colors.surface), contentAlignment = Alignment.Center) {
            TntIcon(icon, size = 18.dp)
        }
        TntSpacer(width = 12.dp)
        TntText(text = title, style = TntType.bodyMedium, color = colors.textPrimary, modifier = Modifier.weight(1f))
        TntIcon("chevron_right", size = 14.dp, tint = colors.textTertiary)
    }
}

@Composable
private fun TaskMenuSheet(store: TntStore, sessionId: String) {
    val session = store.state.sessions.firstOrNull { it.id == sessionId } ?: return
    val colors = LocalTntColors.current
    val deleteTitle = stringResource(R.string.delete_task_dialog_title, session.title)
    val deleteMessage = stringResource(
        R.string.delete_task_dialog_message,
        stringResource(R.string.delete_task_dialog_task_noun),
        session.title,
    )
    val deleteConfirm = stringResource(R.string.delete_task_dialog_delete)
    val unavailableShare = stringResource(R.string.share_task_unavailable)

    TntSheetLayout(title = session.title, onDismiss = { store.closeSheet() }) {
        Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp).padding(bottom = 20.dp)) {
            MenuAction(icon = "edit", title = stringResource(R.string.task_context_menu_rename)) {
                store.closeSheet()
                store.openDialog(TntDialog.RenameTask(session.id, session.title))
            }
            MenuAction(
                icon = if (session.unread) "checkmark" else "ai_chat",
                title = if (session.unread) stringResource(R.string.task_context_menu_mark_read) else stringResource(R.string.task_context_menu_mark_unread),
            ) { store.toggleUnread(session.id) }
            MenuAction(icon = "ai_task_on_review", title = stringResource(R.string.session_top_bar_task_details)) {
                store.openSheet(TntSheet.TaskDetails(session.id, DetailTab.Outline))
            }
            MenuAction(icon = "file_types_diff", title = stringResource(R.string.session_top_bar_view_changes)) {
                store.openSheet(TntSheet.TaskDetails(session.id, DetailTab.Changes))
            }
            if (session.activeChat?.queued?.isNotEmpty() == true) {
                MenuAction(icon = "queue", title = stringResource(R.string.session_queue_sheet_title)) {
                    store.openSheet(TntSheet.Queue(session.id))
                }
            }
            MenuAction(icon = "share", title = stringResource(R.string.task_context_menu_share)) {
                store.closeSheet()
                store.showSnackbar(unavailableShare)
            }
            Row(Modifier.fillMaxWidth().padding(vertical = 10.dp), verticalAlignment = Alignment.CenterVertically) {
                TntIcon("ai_archive", size = 18.dp, tint = colors.textSecondary)
                TntSpacer(width = 12.dp)
                TntText(
                    text = stringResource(R.string.task_list_options_archived),
                    style = TntType.bodyMedium,
                    color = colors.textPrimary,
                    modifier = Modifier.weight(1f),
                )
                TntToggle(checked = session.archived, onCheckedChange = { store.setArchived(session.id, it) })
            }
            TntDivider()
            MenuAction(
                icon = "delete",
                title = stringResource(R.string.task_context_menu_delete),
                danger = true,
            ) {
                store.openDialog(
                    TntDialog.Confirm(
                        title = deleteTitle,
                        message = deleteMessage,
                        confirmLabel = deleteConfirm,
                        danger = true,
                        action = ConfirmAction.DeleteTask,
                        payload = session.id,
                    ),
                )
            }
        }
    }
}

@Composable
private fun MenuAction(icon: String, title: String, danger: Boolean = false, onClick: () -> Unit) {
    val colors = LocalTntColors.current
    Row(
        Modifier.fillMaxWidth().linkClickable(onClick = onClick).padding(vertical = 13.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        TntIcon(icon, size = 18.dp, tint = if (danger) colors.danger else colors.textSecondary)
        TntSpacer(width = 12.dp)
        TntText(
            text = title,
            style = TntType.bodyMedium,
            color = if (danger) colors.danger else colors.textPrimary,
            modifier = Modifier.weight(1f),
        )
    }
}

@Composable
private fun TaskDetailsSheet(store: TntStore, sessionId: String, tab: DetailTab) {
    val session = store.state.sessions.firstOrNull { it.id == sessionId } ?: return
    val colors = LocalTntColors.current
    val tabs = listOf(
        stringResource(R.string.session_overview_outline_tab),
        stringResource(R.string.session_overview_changes_tab),
        stringResource(R.string.session_overview_commits_tab),
    )
    val selected = when (tab) {
        DetailTab.Outline -> 0
        DetailTab.Changes -> 1
        DetailTab.Commits -> 2
    }
    TntSheetLayout(
        title = stringResource(R.string.session_top_bar_task_details),
        onDismiss = { store.closeSheet() },
        onBack = { store.closeSheet() },
        fillHeight = true,
    ) {
        TntSegmented(
            options = tabs,
            selectedIndex = selected,
            onSelect = { index ->
                store.openSheet(
                    TntSheet.TaskDetails(
                        sessionId,
                        when (index) {
                            0 -> DetailTab.Outline
                            1 -> DetailTab.Changes
                            else -> DetailTab.Commits
                        },
                    ),
                )
            },
            modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 6.dp),
        )
        Column(
            Modifier.weight(1f).fillMaxWidth().verticalScroll(rememberScrollState()).padding(16.dp),
        ) {
            when (tab) {
                DetailTab.Outline -> {
                    if (session.plan.isEmpty()) {
                        TntEmptyState(
                            icon = "plan",
                            title = stringResource(R.string.session_overview_empty_outline),
                            message = stringResource(R.string.session_overview_empty_outline_message),
                        )
                    } else {
                        Column(
                            Modifier.fillMaxWidth().clip(TntShapes.card).background(colors.surface).padding(12.dp),
                        ) {
                            session.plan.forEach { entry ->
                                Row(Modifier.padding(vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                                    val icon = when (entry.status) {
                                        com.barezen.tnt.model.PlanStatus.Completed -> "checkmark"
                                        com.barezen.tnt.model.PlanStatus.InProgress -> "ai_thinking"
                                        com.barezen.tnt.model.PlanStatus.Pending -> "dash_outline"
                                    }
                                    TntIcon(icon, size = 14.dp, tint = if (entry.status == com.barezen.tnt.model.PlanStatus.Completed) colors.success else colors.textSecondary)
                                    TntSpacer(width = 8.dp)
                                    TntText(text = entry.content, style = TntType.bodySmall, color = colors.textPrimary, modifier = Modifier.weight(1f))
                                }
                            }
                        }
                    }
                    TntSpacer(height = 16.dp)
                    TntText(
                        text = stringResource(R.string.task_details_technical_details_heading),
                        style = TntType.sectionHeader,
                        color = colors.textTertiary,
                        modifier = Modifier.padding(bottom = 6.dp),
                    )
                    val agent = store.agentFor(session)
                    val model = store.modelFor(session)
                    val durationText = if (session.durationMs != null) formatDuration(session.durationMs) else stringResource(R.string.task_details_value_unavailable)
                    Column(Modifier.fillMaxWidth().clip(TntShapes.card).background(colors.surface)) {
                        TaskDetailRow(stringResource(R.string.task_details_agent), agent?.name ?: stringResource(R.string.task_details_value_unavailable))
                        TntDivider()
                        TaskDetailRow(stringResource(R.string.task_details_model), model?.name ?: stringResource(R.string.task_details_value_unavailable))
                        TntDivider()
                        TaskDetailRow(stringResource(R.string.task_details_effort), session.effort ?: stringResource(R.string.task_details_value_unavailable))
                        TntDivider()
                        TaskDetailRow(stringResource(R.string.task_details_total_time), durationText)
                        TntDivider()
                        TaskDetailRow(stringResource(R.string.task_details_tool_calls), session.toolCallCount.toString())
                        TntDivider()
                        TaskDetailRow(stringResource(R.string.task_details_repository), session.displayRepo)
                        TntDivider()
                        TaskDetailRow(stringResource(R.string.task_details_last_updated), relativeTime(session.updatedAt))
                        TntDivider()
                        TaskDetailRow(stringResource(R.string.task_details_session_id), session.id, mono = true)
                        if (session.outcome != null) {
                            TntDivider()
                            TaskDetailRow(stringResource(R.string.task_details_outcome_heading), session.outcome)
                        }
                    }
                }
                DetailTab.Changes -> {
                    if (session.changes.isEmpty()) {
                        TntEmptyState(
                            icon = "file_types_diff",
                            title = stringResource(R.string.session_overview_no_changes),
                            message = stringResource(R.string.session_overview_no_changes_message),
                        )
                    } else {
                        session.changes.forEach { file ->
                            TntText(
                                text = file.path,
                                style = TntType.monoSmall,
                                color = colors.link,
                                maxLines = 2,
                                modifier = Modifier.fillMaxWidth().linkClickable { store.openChangedFile(file) },
                            )
                            Row(Modifier.fillMaxWidth().padding(bottom = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                                StatsLabel(added = file.added, removed = file.removed)
                            }
                            TntDiffView(
                                file = file,
                                showLineNumbers = store.state.settings.showLineNumbers,
                                softWrap = store.state.settings.softWrap,
                            )
                            TntSpacer(height = 14.dp)
                        }
                    }
                }
                DetailTab.Commits -> {
                    if (session.commits.isEmpty()) {
                        TntEmptyState(
                            icon = "vcs_commit",
                            title = stringResource(R.string.session_overview_no_commits),
                            message = stringResource(R.string.session_overview_no_commits_message),
                        )
                    } else {
                        session.commits.forEach { commit ->
                            Column(Modifier.fillMaxWidth().clip(TntShapes.card).background(colors.surface).padding(12.dp)) {
                                TntText(text = commit.message, style = TntType.bodyMedium, color = colors.textPrimary)
                                TntSpacer(height = 4.dp)
                                Row(verticalAlignment = Alignment.CenterVertically) {
                                    TntText(text = commit.hash, style = TntType.monoSmall, color = colors.textSecondary)
                                    TntSpacer(width = 8.dp)
                                    TntText(
                                        text = stringResource(R.string.commit_details_date) + ": " + relativeTime(commit.time),
                                        style = TntType.labelSmall,
                                        color = colors.textTertiary,
                                    )
                                    Spacer(Modifier.weight(1f))
                                    StatsLabel(added = commit.added, removed = commit.removed)
                                }
                                TntText(
                                    text = stringResource(R.string.commit_details_author) + ": " + commit.author,
                                    style = TntType.labelSmall,
                                    color = colors.textTertiary,
                                )
                            }
                            TntSpacer(height = 8.dp)
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun TaskDetailRow(label: String, value: String, mono: Boolean = false) {
    val colors = LocalTntColors.current
    Row(Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 10.dp), verticalAlignment = Alignment.CenterVertically) {
        TntText(text = label, style = TntType.bodySmall, color = colors.textSecondary, modifier = Modifier.weight(1f))
        TntText(
            text = value,
            style = if (mono) TntType.monoSmall else TntType.bodySmall,
            color = colors.textPrimary,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.widthIn(max = 220.dp),
        )
    }
}

@Composable
private fun formatDuration(ms: Long): String {
    val totalSeconds = (ms / 1000).coerceAtLeast(0)
    return when {
        totalSeconds < 60 -> stringResource(R.string.task_details_duration_seconds, totalSeconds.toInt())
        totalSeconds < 3600 -> stringResource(
            R.string.task_details_duration_minutes_seconds,
            (totalSeconds / 60).toInt(),
            (totalSeconds % 60).toInt(),
        )
        else -> stringResource(
            R.string.task_details_duration_hours_minutes,
            (totalSeconds / 3600).toInt(),
            ((totalSeconds % 3600) / 60).toInt(),
        )
    }
}

@Composable
private fun QueueSheet(store: TntStore, sessionId: String) {
    val session = store.state.sessions.firstOrNull { it.id == sessionId } ?: return
    val chat = session.activeChat ?: return
    val colors = LocalTntColors.current
    val n = chat.queued.size
    val caption = if (session.queuePaused) {
        pluralStringResource(R.plurals.session_queue_sheet_paused_caption, n, n)
    } else {
        pluralStringResource(R.plurals.session_queue_sheet_caption, n, n)
    }
    val clearTitle = stringResource(R.string.session_queue_clear_dialog_title)
    val clearMessage = stringResource(R.string.session_queue_clear_dialog_message)
    val clearConfirm = stringResource(R.string.session_queue_clear_dialog_clear)
    TntSheetLayout(title = stringResource(R.string.session_queue_sheet_title), onDismiss = { store.closeSheet() }) {
        Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp).padding(bottom = 20.dp)) {
            TntText(text = caption, style = TntType.bodySmall, color = colors.textSecondary)
            if (session.queuePauseReason != null) {
                TntSpacer(height = 4.dp)
                TntText(
                    text = when (session.queuePauseReason) {
                        "hold_unconfirmed" -> stringResource(R.string.session_queue_hold_unconfirmed)
                        "paused_by_user" -> stringResource(R.string.session_queue_hold_title)
                        else -> stringResource(R.string.session_queue_hold_not_sent)
                    },
                    style = TntType.labelSmall,
                    color = colors.warning,
                )
            }
            TntSpacer(height = 10.dp)
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                if (chat.queued.isNotEmpty()) {
                    TntButton(
                        text = stringResource(R.string.session_send_now),
                        onClick = { store.sendQueuedNow(session.id, chat.queued.first().id) },
                        style = TntButtonStyle.Primary,
                        height = 36.dp,
                    )
                }
                TntButton(
                    text = if (session.queuePaused) stringResource(R.string.session_queue_sheet_resume) else stringResource(R.string.session_queue_sheet_pause),
                    onClick = { store.setQueuePaused(session.id, !session.queuePaused) },
                    style = TntButtonStyle.Secondary,
                    height = 36.dp,
                )
                if (chat.queued.isNotEmpty()) {
                    TntButton(
                        text = stringResource(R.string.session_queue_sheet_clear),
                        onClick = {
                            store.openDialog(
                                TntDialog.Confirm(
                                    title = clearTitle,
                                    message = clearMessage,
                                    confirmLabel = clearConfirm,
                                    danger = true,
                                    action = ConfirmAction.ClearQueue,
                                    payload = session.id,
                                ),
                            )
                        },
                        style = TntButtonStyle.Ghost,
                        height = 36.dp,
                    )
                }
            }
            TntSpacer(height = 8.dp)
            chat.queued.forEachIndexed { index, message ->
                Row(
                    Modifier
                        .fillMaxWidth()
                        .clip(TntShapes.card)
                        .background(colors.surface)
                        .linkClickable { store.openSheet(TntSheet.QueueMessageActions(session.id, message.id)) }
                        .padding(12.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Box(Modifier.size(22.dp).clip(CircleShape).background(colors.surfaceRaised), contentAlignment = Alignment.Center) {
                        TntText(text = "${index + 1}", style = TntType.labelSmall, color = colors.textPrimary)
                    }
                    TntSpacer(width = 10.dp)
                    Column(Modifier.weight(1f)) {
                        TntText(text = message.text, style = TntType.bodySmall, color = colors.textPrimary, maxLines = 2)
                        if (message.attachments.isNotEmpty()) {
                            TntText(
                                text = stringResource(R.string.session_queue_sheet_attached_image),
                                style = TntType.labelSmall,
                                color = colors.textSecondary,
                            )
                        }
                    }
                    TntIcon("chevron_right", size = 14.dp, tint = colors.textTertiary)
                }
                TntSpacer(height = 6.dp)
            }
            if (chat.queued.isEmpty()) {
                TntText(
                    text = stringResource(R.string.session_queue_sheet_title),
                    modifier = Modifier.fillMaxWidth().padding(vertical = 24.dp),
                    style = TntType.bodySmall,
                    color = colors.textTertiary,
                    textAlign = TextAlign.Center,
                )
            }
        }
    }
}

@Composable
private fun QueueMessageActionsSheet(store: TntStore, sessionId: String, messageId: String) {
    val session = store.state.sessions.firstOrNull { it.id == sessionId } ?: return
    val message = session.activeChat?.queued?.firstOrNull { it.id == messageId } ?: return
    val colors = LocalTntColors.current
    val deleteTitle = stringResource(R.string.session_queue_delete_dialog_title)
    val deleteMessage = stringResource(R.string.session_queue_delete_dialog_message)
    val deleteLabel = stringResource(R.string.session_queue_delete_dialog_delete)
    TntSheetLayout(title = stringResource(R.string.session_queue_sheet_actions), onDismiss = { store.closeSheet() }) {
        Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp).padding(bottom = 20.dp)) {
            MenuAction(icon = "ai_send", title = stringResource(R.string.session_send_now)) { store.sendQueuedNow(session.id, message.id) }
            MenuAction(icon = "arrow_up", title = stringResource(R.string.session_queue_sheet_move_up)) { store.moveQueued(session.id, message.id, -1) }
            MenuAction(icon = "arrow_down", title = stringResource(R.string.session_queue_sheet_move_down)) { store.moveQueued(session.id, message.id, 1) }
            MenuAction(icon = "edit", title = stringResource(R.string.session_queue_sheet_edit)) {
                store.closeSheet()
                store.openDialog(TntDialog.RenameQueueMessage(session.id, message.id, message.text))
            }
            MenuAction(icon = "delete", title = stringResource(R.string.session_queue_sheet_delete), danger = true) {
                store.openDialog(
                    TntDialog.Confirm(
                        title = deleteTitle,
                        message = deleteMessage,
                        confirmLabel = deleteLabel,
                        danger = true,
                        action = ConfirmAction.DeleteQueueMessage,
                        payload = "${session.id}::${message.id}",
                    ),
                )
            }
        }
    }
}

@Composable
private fun PairingSheet(store: TntStore, sheet: TntSheet.Pairing) {
    val colors = LocalTntColors.current
    val pairing = store.state.pairing
    var now by remember { mutableStateOf(System.currentTimeMillis()) }
    LaunchedEffect(Unit) {
        while (true) {
            kotlinx.coroutines.delay(1000)
            now = System.currentTimeMillis()
        }
    }
    val remaining = ((pairing?.expiresAt ?: (now + 300_000)) - now).coerceAtLeast(0)
    val remainingSeconds = (remaining / 1000).toInt()
    val expiryText = if (remainingSeconds >= 60) {
        stringResource(R.string.ij_air_pairing_expiry_minutes_seconds, remainingSeconds / 60, remainingSeconds % 60)
    } else {
        stringResource(R.string.ij_air_pairing_expiry_seconds, remainingSeconds)
    }
    TntSheetLayout(title = stringResource(R.string.ij_air_pairing_title), onDismiss = { store.cancelPairing() }) {
        Column(
            Modifier.fillMaxWidth().padding(horizontal = 24.dp).padding(bottom = 24.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            ScannerViewfinder(onCode = { raw -> store.submitScannedPairingCode(raw) })
            TntSpacer(height = 14.dp)
            TntText(
                text = stringResource(R.string.ij_air_pairing_description),
                style = TntType.bodySmall,
                color = colors.textSecondary,
                textAlign = TextAlign.Center,
            )
            TntSpacer(height = 20.dp)
            Box(
                Modifier
                    .fillMaxWidth()
                    .clip(TntShapes.card)
                    .background(colors.surface)
                    .padding(vertical = 20.dp),
                contentAlignment = Alignment.Center,
            ) {
                TntText(
                    text = sheet.code,
                    style = TntType.mono.copy(fontSize = 34.sp, letterSpacing = 6.sp, fontWeight = FontWeight.Normal),
                    color = colors.textPrimary,
                    textAlign = TextAlign.Center,
                )
            }
            TntSpacer(height = 14.dp)
            Row(verticalAlignment = Alignment.CenterVertically) {
                Spinner(size = 14.dp, color = colors.accent)
                TntSpacer(width = 8.dp)
                TntText(
                    text = stringResource(R.string.ij_air_pairing_code_expiry, expiryText),
                    style = TntType.labelSmall,
                    color = colors.textSecondary,
                )
            }
            TntSpacer(height = 18.dp)
            TntButton(
                text = stringResource(R.string.ij_air_manage_hosts_cancel),
                onClick = { store.cancelPairing() },
                style = TntButtonStyle.Secondary,
                modifier = Modifier.fillMaxWidth(0.6f),
                height = 38.dp,
            )
        }
    }
}

@Composable
private fun EnvironmentPickerSheet(store: TntStore, fromSettings: Boolean) {
    val colors = LocalTntColors.current
    val environments = listOf("Production", "Staging", "Pre-production")
    TntSheetLayout(title = stringResource(R.string.login_select_environment), onDismiss = { store.closeSheet() }) {
        Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp).padding(bottom = 20.dp)) {
            environments.forEach { environment ->
                Row(
                    Modifier.fillMaxWidth().linkClickable { store.setEnvironment(environment) }.padding(vertical = 12.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    // 环境名按当前语言本地化显示，内部值保持不变。
                    val label = when (environment) {
                        "Production" -> stringResource(R.string.login_environment_production)
                        "Staging" -> stringResource(R.string.login_environment_staging)
                        "Pre-production" -> stringResource(R.string.login_environment_preproduction)
                        else -> environment
                    }
                    TntText(text = label, style = TntType.bodyMedium, color = colors.textPrimary, modifier = Modifier.weight(1f))
                    if (store.state.settings.environment == environment) {
                        TntIcon("checkmark", size = 16.dp, tint = colors.accent)
                    }
                }
            }
        }
    }
}

@Composable
fun TntDialogHost(store: TntStore) {
    val dialog = store.state.dialog ?: return
    when (dialog) {
        is TntDialog.Confirm -> TntDialogCard(
            title = dialog.title,
            message = dialog.message,
            confirmLabel = dialog.confirmLabel,
            cancelLabel = dialog.cancelLabel,
            danger = dialog.danger,
            onConfirm = { store.confirmDialog() },
            onDismiss = { store.closeDialog() },
        )
        is TntDialog.Alert -> TntDialogCard(
            title = dialog.title,
            message = dialog.message,
            confirmLabel = dialog.buttonLabel,
            cancelLabel = null,
            onConfirm = { store.closeDialog() },
            onDismiss = { store.closeDialog() },
        )
        is TntDialog.RenameTask -> RenameDialog(store, dialog.sessionId, null, dialog.currentTitle)
        is TntDialog.RenameQueueMessage -> RenameDialog(store, dialog.sessionId, dialog.messageId, dialog.currentText)
        TntDialog.BrowserUnavailable -> TntDialogCard(
            title = stringResource(R.string.login_browser_unavailable_title),
            message = stringResource(R.string.login_browser_unavailable_message),
            confirmLabel = stringResource(R.string.login_browser_unavailable_get_chrome),
            cancelLabel = stringResource(R.string.login_browser_unavailable_cancel),
            onConfirm = { store.closeDialog() },
            onDismiss = { store.closeDialog() },
        )
        is TntDialog.VoiceFailed -> TntDialogCard(
            title = stringResource(R.string.chat_input_voice_capture_failed_title),
            message = dialog.message,
            confirmLabel = stringResource(R.string.chat_input_voice_capture_failed_ok),
            cancelLabel = null,
            onConfirm = { store.closeDialog() },
            onDismiss = { store.closeDialog() },
        )
        is TntDialog.NewTaskError -> TntDialogCard(
            title = stringResource(R.string.task_chat_input_creation_error_title),
            message = dialog.message,
            confirmLabel = stringResource(R.string.chat_input_voice_capture_failed_ok),
            cancelLabel = null,
            onConfirm = { store.closeDialog() },
            onDismiss = { store.closeDialog() },
        )
    }
}

@Composable
private fun RenameDialog(store: TntStore, sessionId: String?, messageId: String?, initial: String) {
    var text by remember { mutableStateOf(initial) }
    val title = stringResource(if (messageId != null) R.string.session_queue_edit_mode else R.string.rename_session_dialog_title)
    val confirm = stringResource(R.string.rename_task_dialog_confirm)
    val hint = stringResource(if (messageId != null) R.string.rename_task_dialog_name_hint else R.string.rename_session_dialog_name_hint)
    TntDialogCard(
        title = title,
        confirmLabel = confirm,
        onConfirm = {
            if (sessionId != null) {
                if (messageId != null) store.editQueuedMessage(sessionId, messageId, text) else store.renameSession(sessionId, text)
            } else {
                store.closeDialog()
            }
        },
        onDismiss = { store.closeDialog() },
    ) {
        BasicTextField(
            value = text,
            onValueChange = { text = it },
            textStyle = TntType.bodySmall.copy(color = LocalTntColors.current.textPrimary),
            cursorBrush = SolidColor(LocalTntColors.current.accent),
            maxLines = 3,
            modifier = Modifier
                .fillMaxWidth()
                .clip(RoundedCornerShape(8.dp))
                .background(LocalTntColors.current.surfaceRaised)
                .border(0.5.dp, LocalTntColors.current.inputBorder, RoundedCornerShape(8.dp))
                .padding(10.dp),
            decorationBox = { inner ->
                Box {
                    if (text.isEmpty()) {
                        TntText(text = hint, style = TntType.bodySmall, color = LocalTntColors.current.textTertiary)
                    }
                    inner()
                }
            },
        )
    }
}


@Composable
private fun ProjectsSheet(store: TntStore, selected: String?) {
    val state = store.state
    val colors = LocalTntColors.current
    val current = selected ?: state.selectedRepoCard ?: state.projects.firstOrNull()?.name
    var showMore by remember { mutableStateOf(false) }
    val recents = state.projects.filter { it.name != current }
    val visibleRecents = if (showMore) recents else recents.take(5)
    TntSheetLayout(title = stringResource(R.string.ij_air_projects_title), onDismiss = { store.closeSheet() }) {
        Column(
            Modifier
                .fillMaxWidth()
                .heightIn(max = 560.dp)
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 12.dp)
                .padding(bottom = 20.dp),
        ) {
            TntText(
                text = stringResource(R.string.projects_opened),
                modifier = Modifier.padding(start = 4.dp, top = 4.dp, bottom = 8.dp),
                style = TntType.bodySmall,
                color = colors.textSecondary,
            )
            if (current != null) {
                Row(
                    Modifier
                        .fillMaxWidth()
                        .height(48.dp)
                        .clip(RoundedCornerShape(12.dp))
                        .background(colors.surface)
                        .linkClickable { store.selectProject(current) }
                        .padding(horizontal = 16.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    TntIcon("folder", size = 22.dp, tint = colors.textPrimary)
                    TntSpacer(width = 12.dp)
                    TntText(text = current, style = TntType.body, color = colors.textPrimary, modifier = Modifier.weight(1f), maxLines = 1)
                    TntIcon("checkmark", size = 18.dp, tint = colors.textPrimary)
                }
            }
            TntText(
                text = stringResource(R.string.projects_recents),
                modifier = Modifier.padding(start = 4.dp, top = 20.dp, bottom = 8.dp),
                style = TntType.bodySmall,
                color = colors.textSecondary,
            )
            visibleRecents.forEachIndexed { index, project ->
                if (index > 0) TntSpacer(height = 2.dp)
                Row(
                    Modifier
                        .fillMaxWidth()
                        .height(48.dp)
                        .clip(RoundedCornerShape(12.dp))
                        .background(colors.surface)
                        .linkClickable { store.selectProject(project.name) }
                        .padding(horizontal = 16.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    TntIcon("folder_filled", size = 22.dp, tint = colors.textPrimary)
                    TntSpacer(width = 12.dp)
                    TntText(text = project.name, style = TntType.body, color = colors.textPrimary, modifier = Modifier.weight(1f), maxLines = 1)
                }
            }
            if (recents.size > 5 && !showMore) {
                TntSpacer(height = 2.dp)
                Row(
                    Modifier
                        .fillMaxWidth()
                        .height(48.dp)
                        .clip(RoundedCornerShape(12.dp))
                        .background(colors.surface)
                        .linkClickable { showMore = true },
                    horizontalArrangement = Arrangement.Center,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    TntText(text = stringResource(R.string.projects_show_more), style = TntType.body, color = colors.accent)
                }
            }
        }
    }
}

@Composable
private fun ReviewDetailSheet(store: TntStore, reviewId: String) {
    val item = store.state.reviewPrs.firstOrNull { it.id == reviewId }
        ?: DemoData.reviewItems.firstOrNull { it.id == reviewId }
    val colors = LocalTntColors.current
    val uriHandler = androidx.compose.ui.platform.LocalUriHandler.current
    var tab by remember { mutableStateOf(0) }
    TntSheetLayout(
        title = "${item?.repo ?: ""} #${item?.number ?: ""}",
        onDismiss = { store.closeSheet() },
        fillHeight = true,
    ) {
        if (item == null) return@TntSheetLayout
        Column(
            Modifier
                .fillMaxWidth()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 16.dp)
                .padding(bottom = 24.dp),
        ) {
            Row(verticalAlignment = Alignment.Top) {
                Box(
                    Modifier
                        .size(36.dp)
                        .clip(CircleShape)
                        .background(prColor(item.prStatus).copy(alpha = 0.16f)),
                    contentAlignment = Alignment.Center,
                ) {
                    TntIcon(name = prIcon(item.prStatus), size = 20.dp, tint = prColor(item.prStatus))
                }
                TntSpacer(width = 12.dp)
                Column(Modifier.weight(1f)) {
                    TntText(
                        text = item.title,
                        style = TntType.heroTitle.copy(fontSize = 20.sp, lineHeight = 26.sp),
                        color = colors.textPrimary,
                    )
                    TntSpacer(height = 6.dp)
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Box(Modifier.size(6.dp).clip(CircleShape).background(prColor(item.prStatus)))
                        TntSpacer(width = 6.dp)
                        TntText(
                            text = stringResource(
                                R.string.review_branch_line,
                                item.author,
                                item.prStatus,
                                item.baseBranch,
                                item.branch,
                            ),
                            style = TntType.bodySmall,
                            color = colors.textSecondary,
                            maxLines = 2,
                        )
                    }
                }
            }

            TntSpacer(height = 14.dp)
            TntSegmented(
                options = listOf(
                    stringResource(R.string.review_tab_overview),
                    stringResource(R.string.review_tab_files),
                    stringResource(R.string.review_tab_checks),
                ),
                selectedIndex = tab,
                onSelect = { tab = it },
                modifier = Modifier.fillMaxWidth(),
            )
            TntSpacer(height = 14.dp)

            when (tab) {
                0 -> {
                    Column(
                        Modifier
                            .fillMaxWidth()
                            .clip(TntShapes.card)
                            .background(colors.surface)
                            .padding(14.dp),
                    ) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Box(
                                Modifier
                                    .size(32.dp)
                                    .clip(CircleShape)
                                    .background(ciColor(item.ciStatus).copy(alpha = 0.16f)),
                                contentAlignment = Alignment.Center,
                            ) {
                                TntIcon(name = ciIcon(item.ciStatus), size = 18.dp, tint = ciColor(item.ciStatus))
                            }
                            TntSpacer(width = 10.dp)
                            Column(Modifier.weight(1f)) {
                                TntText(
                                    text = stringResource(R.string.review_merge_ready_title),
                                    style = TntType.bodyMedium,
                                    color = colors.textPrimary,
                                )
                                TntText(
                                    text = stringResource(R.string.review_merge_ready_subtitle, item.checksPassed, item.checksTotal),
                                    style = TntType.labelSmall,
                                    color = colors.textSecondary,
                                )
                            }
                            TntText(
                                text = ciLabel(item.ciStatus),
                                style = TntType.label,
                                color = ciColor(item.ciStatus),
                            )
                        }
                        TntSpacer(height = 10.dp)
                        Box(
                            Modifier
                                .fillMaxWidth()
                                .height(6.dp)
                                .clip(RoundedCornerShape(3.dp))
                                .background(colors.surfaceRaised),
                        ) {
                            Box(
                                Modifier
                                    .fillMaxWidth((item.checksPassed.toFloat() / item.checksTotal.coerceAtLeast(1)).coerceIn(0f, 1f))
                                    .height(6.dp)
                                    .clip(RoundedCornerShape(3.dp))
                                    .background(ciColor(item.ciStatus)),
                            )
                        }
                        TntSpacer(height = 12.dp)
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            ReviewStatBox(
                                label = stringResource(R.string.review_files_changed),
                                value = item.filesChanged.toString(),
                                modifier = Modifier.weight(1f),
                            )
                            ReviewStatBox(
                                label = stringResource(R.string.review_additions),
                                value = "+${item.additions}",
                                valueColor = colors.successText,
                                modifier = Modifier.weight(1f),
                            )
                            ReviewStatBox(
                                label = stringResource(R.string.review_deletions),
                                value = "−${item.deletions}",
                                valueColor = colors.dangerText,
                                modifier = Modifier.weight(1f),
                            )
                        }
                    }
                    if (item.description.isNotBlank()) {
                        TntSpacer(height = 14.dp)
                        TntText(
                            text = stringResource(R.string.review_description_heading),
                            style = TntType.sectionHeader,
                            color = colors.textTertiary,
                            modifier = Modifier.padding(start = 2.dp, bottom = 6.dp),
                        )
                        Column(
                            Modifier
                                .fillMaxWidth()
                                .clip(TntShapes.card)
                                .background(colors.surface)
                                .padding(14.dp),
                        ) {
                            TntText(text = item.description, style = TntType.bodySmall, color = colors.textSecondary)
                        }
                    }
                    TntSpacer(height = 14.dp)
                    TntText(
                        text = item.checks.firstOrNull()?.let { "" } ?: "",
                        style = TntType.labelSmall,
                        color = colors.textTertiary,
                    )
                    Row(
                        Modifier
                            .fillMaxWidth()
                            .clip(TntShapes.card)
                            .background(colors.surface)
                            .linkClickable {
                                val url = item.url.ifBlank { "https://github.com/${item.repo}/${item.repo}/pull/${item.number}" }
                                uriHandler.openUri(url)
                            }
                            .padding(horizontal = 14.dp, vertical = 12.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        TntIcon(name = "pull_request_open", size = 18.dp, tint = colors.textSecondary)
                        TntSpacer(width = 10.dp)
                        TntText(
                            text = stringResource(R.string.review_open_on_github),
                            style = TntType.body,
                            color = colors.textPrimary,
                            modifier = Modifier.weight(1f),
                        )
                        TntIcon(name = "external_link", size = 16.dp, tint = colors.textTertiary)
                    }
                }
                1 -> {
                    val fileNames = listOf("src/main/kotlin/App.kt", "src/main/kotlin/Service.kt", "src/test/kotlin/AppTest.kt", "README.md", "build.gradle.kts")
                    Column(Modifier.fillMaxWidth().clip(TntShapes.card).background(colors.surface)) {
                        fileNames.take(item.filesChanged.coerceAtIn(1, fileNames.size)).forEachIndexed { index, name ->
                            if (index > 0) {
                                Box(Modifier.fillMaxWidth().padding(horizontal = 14.dp).height(0.5.dp).background(colors.divider))
                            }
                            val add = (item.additions / item.filesChanged.coerceAtLeast(1)) + index
                            val del = (item.deletions / item.filesChanged.coerceAtLeast(1))
                            Row(
                                Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 11.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                TntIcon(name = "ai_file", size = 18.dp, tint = colors.textSecondary)
                                TntSpacer(width = 10.dp)
                                TntText(
                                    text = name,
                                    style = TntType.monoSmall,
                                    color = colors.textPrimary,
                                    modifier = Modifier.weight(1f),
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                                TntText(text = "+$add", style = TntType.labelSmall, color = colors.successText)
                                TntSpacer(width = 4.dp)
                                TntText(text = "−$del", style = TntType.labelSmall, color = colors.dangerText)
                            }
                        }
                    }
                }
                else -> {
                    Column(Modifier.fillMaxWidth().clip(TntShapes.card).background(colors.surface)) {
                        item.checks.forEachIndexed { index, check ->
                            if (index > 0) {
                                Box(Modifier.fillMaxWidth().padding(horizontal = 14.dp).height(0.5.dp).background(colors.divider))
                            }
                            Row(
                                Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 11.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                TntIcon(name = ciIcon(check.status), size = 18.dp, tint = ciColor(check.status))
                                TntSpacer(width = 10.dp)
                                TntText(
                                    text = check.name,
                                    style = TntType.body,
                                    color = colors.textPrimary,
                                    modifier = Modifier.weight(1f),
                                    maxLines = 1,
                                )
                                if (check.duration.isNotBlank()) {
                                    TntText(text = check.duration, style = TntType.bodySmall, color = colors.textSecondary)
                                    TntSpacer(width = 8.dp)
                                }
                                TntText(
                                    text = checkStatusLabel(check.status),
                                    style = TntType.labelSmall,
                                    color = ciColor(check.status),
                                    maxLines = 1,
                                )
                            }
                        }
                    }
                }
            }
        }
    }
}

private fun Int.coerceAtIn(min: Int, max: Int): Int = coerceAtLeast(min).coerceAtMost(max)

@Composable
private fun prColor(status: String): androidx.compose.ui.graphics.Color {
    val colors = LocalTntColors.current
    return when (status) {
        "Merged" -> colors.success
        "Closed" -> colors.danger
        "Draft" -> colors.textSecondary
        else -> colors.success
    }
}

private fun prIcon(status: String): String = when (status) {
    "Merged" -> "pull_request_closed"
    "Draft" -> "pull_request_draft"
    else -> "pull_request_open"
}

@Composable
private fun ReviewStatBox(label: String, value: String, modifier: Modifier = Modifier, valueColor: androidx.compose.ui.graphics.Color? = null) {
    val colors = LocalTntColors.current
    Column(
        modifier
            .clip(TntShapes.card)
            .background(colors.surface)
            .padding(horizontal = 12.dp, vertical = 10.dp),
    ) {
        TntText(text = value, style = TntType.bodyMedium, color = valueColor ?: colors.textPrimary, maxLines = 1)
        TntText(text = label, style = TntType.labelSmall, color = colors.textSecondary, maxLines = 1)
    }
}

@Composable
private fun PullRequestStatusChip(status: String) {
    val colors = LocalTntColors.current
    val tint = when (status) {
        "Merged" -> colors.success
        "Closed" -> colors.danger
        "Draft" -> colors.textTertiary
        else -> colors.accent
    }
    val label = when (status) {
        "Merged" -> stringResource(R.string.review_status_merged)
        "Closed" -> stringResource(R.string.review_status_closed)
        "Draft" -> stringResource(R.string.review_status_draft)
        else -> stringResource(R.string.review_status_open)
    }
    Row(
        Modifier
            .height(26.dp)
            .clip(RoundedCornerShape(50))
            .background(tint.copy(alpha = 0.16f))
            .padding(horizontal = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.size(6.dp).clip(CircleShape).background(tint))
        TntSpacer(width = 6.dp)
        TntText(text = label, style = TntType.label, color = tint, maxLines = 1)
    }
}

@Composable
private fun CiStatusChip(status: String) {
    val tint = ciColor(status)
    Row(
        Modifier
            .height(26.dp)
            .clip(RoundedCornerShape(50))
            .background(tint.copy(alpha = 0.16f))
            .padding(horizontal = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        TntIcon(name = ciIcon(status), size = 13.dp, tint = tint)
        TntSpacer(width = 5.dp)
        TntText(text = ciLabel(status), style = TntType.label, color = tint, maxLines = 1)
    }
}

@Composable
private fun ciLabel(status: String): String = when (status) {
    "passing", "passed" -> stringResource(R.string.review_ci_passing)
    "failing", "failed" -> stringResource(R.string.review_ci_failing)
    "running" -> stringResource(R.string.review_ci_running)
    "queued" -> stringResource(R.string.review_ci_queued)
    else -> stringResource(R.string.review_ci_pending)
}

@Composable
private fun checkStatusLabel(status: String): String = ciLabel(status)

@Composable
private fun ciColor(status: String): androidx.compose.ui.graphics.Color {
    val colors = LocalTntColors.current
    return when (status) {
        "passing", "passed" -> colors.success
        "failing", "failed" -> colors.danger
        "running", "queued" -> colors.warning
        else -> colors.textSecondary
    }
}

private fun ciIcon(status: String): String = when (status) {
    "passing", "passed" -> "checkmark"
    "failing", "failed" -> "error_outline"
    else -> "rerun"
}

@Composable
private fun SessionUsageSheet(store: TntStore, sessionId: String) {
    val session = store.state.sessions.firstOrNull { it.id == sessionId } ?: return
    val colors = LocalTntColors.current
    val percent = com.barezen.tnt.ui.screens.sessionContextPercent(session)
    val limit = 128_000L
    val used = (limit * percent) / 100L
    val usage = session.usage
    val inputTokens = usage?.inputTokens ?: (used * 0.78f).toLong()
    val outputTokens = usage?.outputTokens ?: (used - inputTokens)
    val cacheRead = usage?.cacheReadTokens ?: (inputTokens * 0.62f).toLong()
    val hitRate = usage?.cacheHitRate ?: ((session.id.hashCode() and 0x7fffffff) % 30 + 55)
    val compactDone = stringResource(R.string.session_usage_compact_done)
    TntSheetLayout(title = stringResource(R.string.session_usage_title), onDismiss = { store.closeSheet() }) {
        Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp).padding(bottom = 24.dp)) {
            Column(
                Modifier
                    .fillMaxWidth()
                    .clip(TntShapes.card)
                    .background(colors.surface)
                    .padding(16.dp),
            ) {
                Row(verticalAlignment = Alignment.Bottom) {
                    TntText(
                        text = "$percent%",
                        style = TntType.heroTitle.copy(fontSize = 30.sp, lineHeight = 34.sp),
                        color = if (percent >= 80) colors.warning else colors.textPrimary,
                    )
                    TntSpacer(width = 8.dp)
                    TntText(
                        text = stringResource(R.string.session_usage_context),
                        style = TntType.bodySmall,
                        color = colors.textSecondary,
                        modifier = Modifier.padding(bottom = 5.dp),
                    )
                    Spacer(Modifier.weight(1f))
                    TntText(
                        text = "${"%,d".format(used)} / ${"%,d".format(limit)}",
                        style = TntType.bodySmall,
                        color = colors.textSecondary,
                        modifier = Modifier.padding(bottom = 5.dp),
                    )
                }
                TntSpacer(height = 10.dp)
                Box(
                    Modifier
                        .fillMaxWidth()
                        .height(8.dp)
                        .clip(RoundedCornerShape(4.dp))
                        .background(colors.surfaceRaised),
                ) {
                    Box(
                        Modifier
                            .fillMaxWidth((percent / 100f).coerceIn(0f, 1f))
                            .height(8.dp)
                            .clip(RoundedCornerShape(4.dp))
                            .background(if (percent >= 80) colors.warning else colors.accent),
                    )
                }
            }
            TntSpacer(height = 12.dp)
            Column(Modifier.fillMaxWidth().clip(TntShapes.card).background(colors.surface)) {
                SessionUsageRow(stringResource(R.string.session_usage_input), "%,d".format(inputTokens))
                SessionUsageDivider()
                SessionUsageRow(stringResource(R.string.session_usage_output), "%,d".format(outputTokens))
                SessionUsageDivider()
                SessionUsageRow(stringResource(R.string.session_usage_cache_read), "%,d".format(cacheRead))
                SessionUsageDivider()
                SessionUsageRow(stringResource(R.string.session_usage_cache_hit), "$hitRate%")
                SessionUsageDivider()
                SessionUsageRow(stringResource(R.string.session_usage_cost), "$22.08")
                SessionUsageDivider()
                SessionUsageRow(
                    stringResource(R.string.session_usage_model),
                    listOfNotNull(
                        session.modelId?.let { id -> store.state.agents.flatMap { it.models }.firstOrNull { it.id == id }?.name ?: id },
                        session.effort,
                    ).joinToString(" · "),
                )
            }
            TntSpacer(height = 14.dp)
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                TntButton(
                    text = stringResource(R.string.session_usage_compact),
                    onClick = {
                        store.showSnackbar(compactDone)
                        store.closeSheet()
                    },
                    style = TntButtonStyle.Secondary,
                    modifier = Modifier.weight(1f),
                    height = 42.dp,
                )
                TntButton(
                    text = stringResource(R.string.session_usage_new_thread),
                    onClick = {
                        store.closeSheet()
                        store.back()
                    },
                    style = TntButtonStyle.Primary,
                    modifier = Modifier.weight(1f),
                    height = 42.dp,
                )
            }
        }
    }
}

@Composable
private fun SessionUsageRow(label: String, value: String) {
    val colors = LocalTntColors.current
    Row(
        Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 11.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        TntText(text = label, style = TntType.bodySmall, color = colors.textSecondary, modifier = Modifier.weight(1f))
        TntText(text = value, style = TntType.bodySmall, color = colors.textPrimary, maxLines = 1)
    }
}

@Composable
private fun SessionUsageDivider() {
    Box(Modifier.fillMaxWidth().padding(horizontal = 14.dp).height(0.5.dp).background(LocalTntColors.current.divider))
}

@Composable
private fun ScannerViewfinder(onCode: (String) -> Unit) {
    val colors = LocalTntColors.current
    val context = androidx.compose.ui.platform.LocalContext.current
    var granted by remember {
        mutableStateOf(
            androidx.core.content.ContextCompat.checkSelfPermission(context, android.Manifest.permission.CAMERA) ==
                android.content.pm.PackageManager.PERMISSION_GRANTED,
        )
    }
    val lifecycleOwner = androidx.lifecycle.compose.LocalLifecycleOwner.current
    // 直接向宿主 Activity 申请相机权限；不能用 rememberLauncherForActivityResult，
    // 因为弹层所在的 composition 没有 ActivityResultRegistryOwner，会抛异常导致闪退。
    LaunchedEffect(Unit) {
        if (!granted) {
            findActivity(context)?.let { activity ->
                androidx.core.app.ActivityCompat.requestPermissions(activity, arrayOf(android.Manifest.permission.CAMERA), 9001)
            }
        }
    }
    // 授权完成回到前台时刷新权限，立即绑定相机预览与扫码分析。
    androidx.compose.runtime.DisposableEffect(lifecycleOwner) {
        val observer = androidx.lifecycle.LifecycleEventObserver { _, event ->
            if (event == androidx.lifecycle.Lifecycle.Event.ON_RESUME) {
                granted = androidx.core.content.ContextCompat.checkSelfPermission(context, android.Manifest.permission.CAMERA) ==
                    android.content.pm.PackageManager.PERMISSION_GRANTED
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose { lifecycleOwner.lifecycle.removeObserver(observer) }
    }
    val scanLock = remember { java.util.concurrent.atomic.AtomicBoolean(false) }
    val transition = androidx.compose.animation.core.rememberInfiniteTransition(label = "scan")
    val linePos by transition.animateFloat(
        initialValue = 0f,
        targetValue = 1f,
        animationSpec = androidx.compose.animation.core.infiniteRepeatable(
            animation = androidx.compose.animation.core.tween(durationMillis = 1800, easing = androidx.compose.animation.core.LinearEasing),
            repeatMode = androidx.compose.animation.core.RepeatMode.Reverse,
        ),
        label = "scanLine",
    )
    Box(
        Modifier
            .size(220.dp)
            .clip(RoundedCornerShape(20.dp))
            .background(Color(0xFF121315))
            .border(0.5.dp, colors.divider, RoundedCornerShape(20.dp)),
        contentAlignment = Alignment.Center,
    ) {
        if (granted) {
            androidx.compose.ui.viewinterop.AndroidView(
                modifier = Modifier.fillMaxSize(),
                factory = { ctx ->
                    val previewView = androidx.camera.view.PreviewView(ctx).apply {
                        implementationMode = androidx.camera.view.PreviewView.ImplementationMode.COMPATIBLE
                        scaleType = androidx.camera.view.PreviewView.ScaleType.FILL_CENTER
                    }
                    val providerFuture = androidx.camera.lifecycle.ProcessCameraProvider.getInstance(ctx)
                    providerFuture.addListener({
                        runCatching {
                            val provider = providerFuture.get()
                            val preview = androidx.camera.core.Preview.Builder().build().also {
                                it.surfaceProvider = previewView.surfaceProvider
                            }
                            val analyzerExecutor = java.util.concurrent.Executors.newSingleThreadExecutor()
                            val analysis = androidx.camera.core.ImageAnalysis.Builder()
                                .setBackpressureStrategy(androidx.camera.core.ImageAnalysis.STRATEGY_KEEP_ONLY_LATEST)
                                .build()
                            val scanner = com.google.mlkit.vision.barcode.BarcodeScanning.getClient()
                            analysis.setAnalyzer(analyzerExecutor) { proxy ->
                                val media = proxy.image
                                if (media == null) {
                                    proxy.close()
                                    return@setAnalyzer
                                }
                                val input = com.google.mlkit.vision.common.InputImage.fromMediaImage(media, proxy.imageInfo.rotationDegrees)
                                scanner.process(input)
                                    .addOnSuccessListener { barcodes ->
                                        val raw = barcodes.firstOrNull { !it.rawValue.isNullOrBlank() }?.rawValue
                                        if (raw != null && scanLock.compareAndSet(false, true)) {
                                            onCode(raw)
                                            // 固定冷却时间，避免连续重复触发同一个码。
                                            android.os.Handler(android.os.Looper.getMainLooper())
                                                .postDelayed({ scanLock.set(false) }, 3000)
                                        }
                                    }
                                    .addOnCompleteListener { proxy.close() }
                            }
                            provider.unbindAll()
                            provider.bindToLifecycle(
                                lifecycleOwner,
                                androidx.camera.core.CameraSelector.DEFAULT_BACK_CAMERA,
                                preview,
                                analysis,
                            )
                        }
                    }, androidx.core.content.ContextCompat.getMainExecutor(ctx))
                    previewView
                },
            )
        }
        // 扫码框四角与扫描线始终绘制在相机画面之上。
        Canvas(Modifier.fillMaxSize()) {
            val inset = 22.dp.toPx()
            val corner = 26.dp.toPx()
            val stroke = 2.5.dp.toPx()
            val w = size.width
            val h = size.height
            fun corner(x: Float, y: Float, dx: Float, dy: Float) {
                drawLine(Color.White, Offset(x, y), Offset(x + dx * corner, y), strokeWidth = stroke)
                drawLine(Color.White, Offset(x, y), Offset(x, y + dy * corner), strokeWidth = stroke)
            }
            corner(inset, inset, 1f, 1f)
            corner(w - inset, inset, -1f, 1f)
            corner(inset, h - inset, 1f, -1f)
            corner(w - inset, h - inset, -1f, -1f)
            val y = inset + (h - inset * 2f) * linePos
            drawLine(
                color = colors.accent,
                start = Offset(inset + 6.dp.toPx(), y),
                end = Offset(w - inset - 6.dp.toPx(), y),
                strokeWidth = 2.dp.toPx(),
            )
        }
        if (!granted) {
            TntText(
                text = stringResource(R.string.pairing_scan_hint),
                style = TntType.labelSmall,
                color = Color(0xFF9EA3A8),
                textAlign = TextAlign.Center,
            )
        }
    }
}

@Composable
private fun HomeMenuSheet(store: TntStore) {
    val colors = LocalTntColors.current
    TntSheetLayout(title = stringResource(R.string.home_menu_title), onDismiss = { store.closeSheet() }) {
        Column(
            Modifier
                .fillMaxWidth()
                .padding(horizontal = 12.dp)
                .padding(bottom = 24.dp),
        ) {
            HomeMenuRow(
                icon = "ai_chat",
                label = stringResource(R.string.home_menu_new_chat),
                onClick = {
                    store.closeSheet()
                    store.goHome()
                },
            )
            TntSpacer(height = 8.dp)
            HomeMenuRow(
                icon = "terminal",
                label = stringResource(R.string.terminal_title),
                onClick = { store.openNewTerminal() },
            )
        }
    }
}

@Composable
private fun HomeMenuRow(icon: String, label: String, onClick: () -> Unit) {
    val colors = LocalTntColors.current
    Row(
        Modifier
            .fillMaxWidth()
            .height(52.dp)
            .clip(RoundedCornerShape(12.dp))
            .background(colors.surface)
            .linkClickable(onClick = onClick)
            .padding(horizontal = 16.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        TntIcon(icon, size = 20.dp, tint = colors.textPrimary)
        TntSpacer(width = 12.dp)
        TntText(text = label, style = TntType.body, color = colors.textPrimary, modifier = Modifier.weight(1f), maxLines = 1)
    }
}


/** 远程页「+」底部弹层：第一步选 SSH 或终端，SSH 时第二步选主机，确认后开始连接。 */
@Composable
private fun RemoteAddSheet(store: TntStore, sheet: TntSheet.RemoteAdd) {
    val state = store.state
    val colors = LocalTntColors.current
    var kind by remember { mutableStateOf(if (sheet.step == 1) "ssh" else "") }
    var hostId by remember { mutableStateOf(sheet.hostId) }
    val hosts = state.hosts
    TntSheetLayout(
        title = if (kind == "ssh") stringResource(R.string.ij_tnt_manage_hosts_title) else "新建连接",
        onDismiss = { store.closeSheet() },
    ) {
        Column(Modifier.fillMaxWidth().padding(horizontal = 12.dp).padding(bottom = 20.dp)) {
            if (kind.isEmpty()) {
                listOf("ssh" to "SSH", "terminal" to "终端").forEach { (value, label) ->
                    Row(
                        Modifier
                            .fillMaxWidth()
                            .height(52.dp)
                            .clip(RoundedCornerShape(12.dp))
                            .linkClickable {
                                if (value == "ssh") {
                                    kind = "ssh"
                                    hostId = hosts.firstOrNull()?.id
                                } else {
                                    store.closeSheet()
                                    store.openNewTerminal()
                                }
                            }
                            .padding(horizontal = 16.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        TntIcon(name = "terminal", size = 20.dp, tint = colors.textPrimary)
                        TntSpacer(width = 12.dp)
                        TntText(text = label, style = TntType.body, color = colors.textPrimary)
                    }
                }
            } else {
                hosts.forEach { host ->
                    val selected = host.id == hostId
                    Row(
                        Modifier
                            .fillMaxWidth()
                            .height(52.dp)
                            .clip(RoundedCornerShape(12.dp))
                            .background(if (selected) colors.surface else androidx.compose.ui.graphics.Color.Transparent)
                            .linkClickable { hostId = host.id }
                            .padding(horizontal = 16.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        TntIcon(name = "desktop", size = 22.dp, tint = colors.textPrimary)
                        TntSpacer(width = 12.dp)
                        TntText(text = host.machineName, style = TntType.body, color = colors.textPrimary, modifier = Modifier.weight(1f))
                        if (selected) {
                            TntIcon(name = "check", size = 18.dp, tint = colors.accent)
                        }
                    }
                }
                if (hosts.isEmpty()) {
                    TntText(
                        text = stringResource(R.string.ij_tnt_manage_hosts_empty_title),
                        style = TntType.bodySmall,
                        color = colors.textSecondary,
                        modifier = Modifier.padding(16.dp),
                    )
                }
                TntSpacer(height = 12.dp)
                TntButton(
                    text = "连接",
                    onClick = {
                        store.closeSheet()
                        store.openNewTerminal()
                    },
                    style = TntButtonStyle.Primary,
                    modifier = Modifier.fillMaxWidth(),
                    height = 46.dp,
                    enabled = hostId != null,
                )
            }
        }
    }
}


/** 「显示」页里可多选的图标开关：选中时底色与图标高亮。 */
@Composable
private fun ShowIconToggle(icon: String, label: String, selected: Boolean, onClick: () -> Unit) {
    val colors = LocalTntColors.current
    Column(horizontalAlignment = Alignment.CenterHorizontally, modifier = Modifier.width(92.dp)) {
        Box(
            Modifier
                .size(56.dp)
                .clip(RoundedCornerShape(14.dp))
                .background(if (selected) colors.accent.copy(alpha = 0.18f) else colors.surface)
                .border(1.dp, if (selected) colors.accent else colors.divider, RoundedCornerShape(14.dp))
                .linkClickable(onClick = onClick),
            contentAlignment = Alignment.Center,
        ) {
            TntIcon(name = icon, size = 26.dp, tint = if (selected) colors.accent else colors.textSecondary)
        }
        TntSpacer(height = 6.dp)
        TntText(
            text = label,
            style = TntType.labelSmall,
            color = if (selected) colors.textPrimary else colors.textSecondary,
            maxLines = 1,
        )
    }
}


/** 余额来源设置弹层：逐个厂商填写 API Key，保存后立即查询并显示结果。 */
@Composable
private fun BalanceSettingsSheet(store: TntStore) {
    val state = store.state
    val colors = LocalTntColors.current
    var editing by remember { mutableStateOf<String?>(null) }
    var keyText by remember { mutableStateOf("") }
    TntSheetLayout(title = stringResource(R.string.balance_settings_title), onDismiss = { store.closeSheet() }) {
        Column(
            Modifier
                .fillMaxWidth()
                .heightIn(max = 560.dp)
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 12.dp)
                .padding(bottom = 20.dp),
        ) {
            TntText(
                text = stringResource(R.string.balance_settings_hint),
                style = TntType.bodySmall,
                color = colors.textSecondary,
                modifier = Modifier.padding(horizontal = 4.dp, vertical = 6.dp),
            )
            com.barezen.tnt.protocol.BalanceProvider.entries.forEach { provider ->
                val account = state.balances.firstOrNull { it.provider == provider.id }
                Column(
                    Modifier
                        .fillMaxWidth()
                        .padding(vertical = 4.dp)
                        .clip(RoundedCornerShape(12.dp))
                        .background(colors.surface)
                        .padding(14.dp),
                ) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        TntText(text = provider.label, style = TntType.bodyMedium, color = colors.textPrimary, modifier = Modifier.weight(1f))
                        TntText(
                            text = if (account != null) state.balanceResults[provider.id] ?: "…" else stringResource(R.string.balance_not_configured),
                            style = TntType.labelSmall,
                            color = colors.textSecondary,
                        )
                    }
                    TntSpacer(height = 8.dp)
                    if (editing == provider.id) {
                        BasicTextField(
                            value = keyText,
                            onValueChange = { keyText = it },
                            singleLine = true,
                            textStyle = TntType.body.copy(color = colors.textPrimary),
                            cursorBrush = androidx.compose.ui.graphics.SolidColor(colors.accent),
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(RoundedCornerShape(10.dp))
                                .background(colors.surfaceRaised)
                                .padding(horizontal = 12.dp, vertical = 10.dp),
                        )
                        TntSpacer(height = 8.dp)
                        Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                            TntButton(
                                text = stringResource(R.string.balance_save),
                                onClick = { store.addBalance(provider.id, keyText); editing = null; keyText = "" },
                                style = TntButtonStyle.Primary,
                                modifier = Modifier.weight(1f),
                                height = 40.dp,
                            )
                            TntButton(
                                text = stringResource(R.string.balance_cancel),
                                onClick = { editing = null; keyText = "" },
                                style = TntButtonStyle.Secondary,
                                modifier = Modifier.weight(1f),
                                height = 40.dp,
                            )
                        }
                    } else {
                        Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                            TntButton(
                                text = if (account != null) stringResource(R.string.balance_update) else stringResource(R.string.balance_add),
                                onClick = { editing = provider.id; keyText = account?.apiKey ?: "" },
                                style = if (account != null) TntButtonStyle.Secondary else TntButtonStyle.Primary,
                                modifier = Modifier.weight(1f),
                                height = 40.dp,
                            )
                            if (account != null) {
                                TntButton(
                                    text = stringResource(R.string.balance_remove),
                                    onClick = { store.removeBalance(provider.id) },
                                    style = TntButtonStyle.Secondary,
                                    modifier = Modifier.weight(1f),
                                    height = 40.dp,
                                )
                            }
                        }
                    }
                    TntSpacer(height = 6.dp)
                    TntText(text = provider.hint, style = TntType.finePrint, color = colors.textTertiary)
                }
            }
        }
    }
}


/** 从 Context 向上查找宿主 Activity，供权限申请使用。 */
private fun findActivity(context: android.content.Context): android.app.Activity? {
    var ctx = context
    while (ctx is android.content.ContextWrapper) {
        if (ctx is android.app.Activity) return ctx
        ctx = ctx.baseContext
    }
    return null
}
