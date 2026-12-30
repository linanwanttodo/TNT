package com.barezen.tnt.ui.screens

// 自动化管理页面：展示自动化任务列表，支持开关、立即运行、编辑、删除以及查看执行记录。

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.barezen.tnt.R
import com.barezen.tnt.protocol.Automation
import com.barezen.tnt.protocol.AutomationDraft
import com.barezen.tnt.protocol.AutomationRun
import com.barezen.tnt.protocol.AutomationsClient
import com.barezen.tnt.store.TntStore
import com.barezen.tnt.ui.TntIcon
import com.barezen.tnt.ui.components.TntButton
import com.barezen.tnt.ui.components.TntButtonStyle
import com.barezen.tnt.ui.components.TntEmptyState
import com.barezen.tnt.ui.components.TntIconButton
import com.barezen.tnt.ui.components.TntSheetLayout
import com.barezen.tnt.ui.components.TntSpacer
import com.barezen.tnt.ui.components.TntText
import com.barezen.tnt.ui.components.TntTextButton
import com.barezen.tnt.ui.components.TntToggle
import com.barezen.tnt.ui.components.TntTopBar
import com.barezen.tnt.ui.components.Spinner
import com.barezen.tnt.ui.components.relativeTime
import com.barezen.tnt.ui.theme.TntShapes
import com.barezen.tnt.ui.theme.TntType
import com.barezen.tnt.ui.theme.LocalTntColors
import kotlinx.coroutines.launch

@Composable
/** 自动化任务管理页：负责加载列表、增删改、启停、立即运行与查看执行记录。 */
fun AutomationsScreen(store: TntStore) {
    val colors = LocalTntColors.current
    val scope = rememberCoroutineScope()
    // 按当前登录令牌构建自动化接口客户端。
    val client = remember(store.sessionToken) { AutomationsClient(token = store.sessionToken) }

    // 页面状态：任务列表、加载错误、刷新序号、保存中，以及编辑/创建/记录/删除目标。
    var automations by remember { mutableStateOf<List<Automation>?>(null) }
    var loadError by remember { mutableStateOf<String?>(null) }
    var reloadSeq by remember { mutableIntStateOf(0) }
    var saving by remember { mutableStateOf(false) }
    var editing by remember { mutableStateOf<Automation?>(null) }
    var creating by remember { mutableStateOf(false) }
    var runsFor by remember { mutableStateOf<Automation?>(null) }
    var runs by remember { mutableStateOf<List<AutomationRun>?>(null) }
    var runsError by remember { mutableStateOf<String?>(null) }
    var runsSeq by remember { mutableIntStateOf(0) }
    var pendingDelete by remember { mutableStateOf<Automation?>(null) }

    // 首次进入或刷新序号变化时从服务端加载任务列表。
    LaunchedEffect(reloadSeq) {
        if (reloadSeq == 0) automations = null
        loadError = null
        runCatching { client.list() }
            .onSuccess { automations = it }
            .onFailure {
                loadError = it.message ?: "Failed"
                if (automations == null) automations = emptyList()
            }
    }

    // 选定查看执行记录的任务后加载其运行历史。
    LaunchedEffect(runsFor?.id, runsSeq) {
        val target = runsFor ?: return@LaunchedEffect
        runs = null
        runsError = null
        runCatching { client.runs(target.id) }
            .onSuccess { runs = it }
            .onFailure {
                runsError = it.message ?: "Failed"
                runs = emptyList()
            }
    }

    /** 刷新任务列表，并在打开运行记录时同时刷新记录。 */
    fun reloadAll() {
        reloadSeq += 1
        if (runsFor != null) runsSeq += 1
    }

    /** 切换任务启用状态并刷新列表，失败时提示错误。 */
    fun toggle(automation: Automation, enabled: Boolean) {
        scope.launch {
            runCatching {
                client.update(automation.id, automation.toDraft().copy(enabled = enabled))
            }.onSuccess {
                reloadAll()
            }.onFailure {
                store.showSnackbar(it.message ?: "Failed")
            }
        }
    }

    /** 立即运行任务并刷新列表。 */
    fun runNow(automation: Automation) {
        scope.launch {
            runCatching { client.run(automation.id) }
                .onSuccess {
                    store.showSnackbar("Run started")
                    reloadAll()
                }
                .onFailure { store.showSnackbar(it.message ?: "Failed") }
        }
    }

    // 页面主体：顶部栏与任务列表，以及按需弹出的编辑/记录/删除弹层。
    Box(Modifier.fillMaxSize()) {
        Column(Modifier.fillMaxSize()) {
            TntTopBar(
                title = stringResource(R.string.automations_title),
                onBack = { store.back() },
                backContentDescription = stringResource(R.string.page_header_back),
                actions = {
                    TntTextButton(
                        text = stringResource(R.string.automations_new),
                        onClick = { creating = true },
                    )
                },
            )
            Column(
                Modifier
                    .weight(1f)
                    .fillMaxWidth()
                    .verticalScroll(rememberScrollState())
                    .padding(horizontal = 16.dp)
                    .padding(bottom = 24.dp),
            ) {
                // 内容区域按加载状态展示加载中、错误、空状态或任务卡片列表。
                when {
                    automations == null -> Box(Modifier.fillMaxWidth().padding(top = 48.dp), contentAlignment = Alignment.Center) {
                        Spinner()
                    }
                    loadError != null && automations.isNullOrEmpty() -> TntEmptyState(
                        icon = "ai_automation_paused",
                        title = stringResource(R.string.automations_load_error),
                        message = loadError ?: "",
                        actionLabel = stringResource(R.string.automations_retry),
                        onAction = { reloadSeq += 1 },
                    )
                    automations.isNullOrEmpty() -> TntEmptyState(
                        icon = "ai_automation_paused",
                        title = stringResource(R.string.automations_empty),
                        message = stringResource(R.string.automations_empty_message),
                    )
                    else -> {
                        if (loadError != null) {
                            TntSpacer(height = 8.dp)
                            TntText(
                                text = loadError ?: "",
                                style = TntType.labelSmall,
                                color = colors.danger,
                            )
                        }
                        // 逐个渲染自动化任务卡片。
                        automations.orEmpty().forEach { automation ->
                            TntSpacer(height = 10.dp)
                            AutomationCard(
                                automation = automation,
                                onToggle = { toggle(automation, it) },
                                onRun = { runNow(automation) },
                                onEdit = { editing = automation },
                                onRuns = { runsFor = automation },
                                onDelete = { pendingDelete = automation },
                            )
                        }
                    }
                }
            }
        }

        // 创建或编辑任务时显示编辑弹层。
        if (creating || editing != null) {
            AutomationEditorSheet(
                initial = editing,
                saving = saving,
                onDismiss = {
                    if (!saving) {
                        creating = false
                        editing = null
                    }
                },
                // 保存草稿：根据是否有编辑目标调用创建或更新接口，成功后刷新并关闭。
                onSave = { draft ->
                    saving = true
                    scope.launch {
                        val target = editing
                        runCatching {
                            if (target == null) client.create(draft) else client.update(target.id, draft)
                        }.onSuccess {
                            saving = false
                            creating = false
                            editing = null
                            store.showSnackbar("Saved")
                            reloadAll()
                        }.onFailure {
                            saving = false
                            store.showSnackbar(it.message ?: "Failed")
                        }
                    }
                },
            )
        }

        // 查看运行记录弹层。
        val targetRuns = runsFor
        if (targetRuns != null) {
            AutomationRunsSheet(
                automation = targetRuns,
                runs = runs,
                error = runsError,
                onRetry = { runsSeq += 1 },
                onDismiss = { runsFor = null; runs = null },
            )
        }

        // 删除确认弹层。
        val targetDelete = pendingDelete
        if (targetDelete != null) {
            TntSheetLayout(
                title = stringResource(R.string.automations_delete),
                onDismiss = { pendingDelete = null },
            ) {
                Column(Modifier.padding(horizontal = 20.dp).padding(bottom = 24.dp)) {
                    TntText(
                        text = stringResource(R.string.automations_delete_message, targetDelete.name),
                        style = TntType.body,
                        color = colors.textPrimary,
                    )
                    TntSpacer(height = 16.dp)
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End) {
                        TntTextButton(
                            text = stringResource(R.string.automation_run_now_cancel),
                            onClick = { pendingDelete = null },
                            color = colors.textSecondary,
                        )
                        TntSpacer(width = 8.dp)
                        TntTextButton(
                            text = stringResource(R.string.automations_delete),
                            color = colors.danger,
                            onClick = {
                                val id = targetDelete.id
                                pendingDelete = null
                                scope.launch {
                                    runCatching { client.delete(id) }
                                        .onSuccess { reloadAll() }
                                        .onFailure { store.showSnackbar(it.message ?: "Failed") }
                                }
                            },
                        )
                    }
                }
            }
        }
    }
}

/** 将自动化任务转换为可提交的草稿。 */
private fun Automation.toDraft(): AutomationDraft = AutomationDraft(
    name = name,
    prompt = prompt,
    repo = repo,
    cron = cron,
    enabled = enabled,
)

@Composable
/** 自动化任务卡片：显示启停开关、名称、CRON/仓库、最近运行时间及操作按钮。 */
private fun AutomationCard(
    automation: Automation,
    onToggle: (Boolean) -> Unit,
    onRun: () -> Unit,
    onEdit: () -> Unit,
    onRuns: () -> Unit,
    onDelete: () -> Unit,
) {
    val colors = LocalTntColors.current
    // 卡片内容：头部启停行、最近运行信息与操作按钮行。
    Column(
        Modifier
            .fillMaxWidth()
            .clip(TntShapes.card)
            .background(colors.surface)
            .padding(14.dp),
    ) {
        // 头部：状态图标、名称与 CRON/仓库信息、启停开关。
        Row(verticalAlignment = Alignment.CenterVertically) {
            TntIcon(
                if (automation.enabled) "ai_automation_active" else "ai_automation_paused",
                size = 18.dp,
                tint = if (automation.enabled) colors.accent else colors.textTertiary,
            )
            TntSpacer(width = 8.dp)
            Column(Modifier.weight(1f)) {
                TntText(
                    text = automation.name,
                    style = TntType.bodyMedium,
                    color = colors.textPrimary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                TntText(
                    text = "${automation.cron} · ${automation.repo}",
                    style = TntType.labelSmall,
                    color = colors.textSecondary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            TntToggle(checked = automation.enabled, onCheckedChange = onToggle)
        }
        TntSpacer(height = 6.dp)
        // 显示最近一次运行时间或从未运行提示。
        TntText(
            text = if (automation.lastRun > 0L) {
                stringResource(R.string.automation_run_subtitle, "Last run", relativeTime(automation.lastRun))
            } else {
                stringResource(R.string.automations_never_run)
            },
            style = TntType.labelSmall,
            color = colors.textSecondary,
        )
        TntSpacer(height = 8.dp)
        // 操作行：立即运行、运行记录、编辑与删除按钮。
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
            TntTextButton(
                text = stringResource(R.string.automations_run_now),
                onClick = onRun,
                enabled = automation.enabled,
            )
            TntTextButton(
                text = stringResource(R.string.automations_runs_title),
                onClick = onRuns,
                color = colors.textSecondary,
            )
            TntSpacer(width = 4.dp)
            Spacer(Modifier.weight(1f))
            TntIconButton(
                icon = "edit",
                onClick = onEdit,
                size = 32.dp,
                iconSize = 16.dp,
                tint = colors.textSecondary,
            )
            TntIconButton(
                icon = "delete",
                onClick = onDelete,
                size = 32.dp,
                iconSize = 16.dp,
                tint = colors.danger,
            )
        }
    }
}

@Composable
/** 简易占位 Spacer 组件。 */
private fun Spacer(modifier: Modifier) {
    Box(modifier)
}

@Composable
/** 自动化任务编辑弹层：填写名称、CRON、仓库、提示词与启用状态，校验后保存。 */
private fun AutomationEditorSheet(
    initial: Automation?,
    saving: Boolean,
    onDismiss: () -> Unit,
    onSave: (AutomationDraft) -> Unit,
) {
    val colors = LocalTntColors.current
    var name by remember(initial?.id) { mutableStateOf(initial?.name ?: "") }
    var cron by remember(initial?.id) { mutableStateOf(initial?.cron ?: "") }
    var repo by remember(initial?.id) { mutableStateOf(initial?.repo ?: "") }
    var prompt by remember(initial?.id) { mutableStateOf(initial?.prompt ?: "") }
    var enabled by remember(initial?.id) { mutableStateOf(initial?.enabled ?: true) }
    var error by remember(initial?.id) { mutableStateOf<String?>(null) }
    val promptRequired = stringResource(R.string.automations_prompt_required)
    val cronRequired = stringResource(R.string.automations_cron_required)

    // 弹层标题根据是否新建切换，并提供可滚动的表单。
    TntSheetLayout(
        title = stringResource(
            if (initial == null) R.string.automations_create_title else R.string.automations_edit_title,
        ),
        onDismiss = onDismiss,
        fillHeight = true,
    ) {
        Column(
            Modifier
                .fillMaxWidth()
                .weight(1f)
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 16.dp)
                .padding(bottom = 24.dp),
        ) {
            // 表单字段：名称、CRON、仓库、提示词、启用开关、错误提示与保存按钮。
            AutomationField(
                value = name,
                onValueChange = { name = it },
                placeholder = stringResource(R.string.automations_name),
            )
            TntSpacer(height = 10.dp)
            AutomationField(
                value = cron,
                onValueChange = { cron = it },
                placeholder = stringResource(R.string.automations_cron_hint),
                label = stringResource(R.string.automations_cron),
            )
            TntSpacer(height = 10.dp)
            AutomationField(
                value = repo,
                onValueChange = { repo = it },
                placeholder = stringResource(R.string.automations_repo),
            )
            TntSpacer(height = 10.dp)
            AutomationField(
                value = prompt,
                onValueChange = { prompt = it },
                placeholder = stringResource(R.string.automations_prompt),
                minHeight = 120.dp,
                singleLine = false,
            )
            TntSpacer(height = 12.dp)
            Row(verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    TntText(
                        text = stringResource(R.string.automations_enabled),
                        style = TntType.bodyMedium,
                        color = colors.textPrimary,
                    )
                    TntText(
                        text = stringResource(R.string.automation_active_description),
                        style = TntType.labelSmall,
                        color = colors.textSecondary,
                    )
                }
                TntToggle(checked = enabled, onCheckedChange = { enabled = it })
            }
            // 显示校验错误信息。
            if (error != null) {
                TntSpacer(height = 10.dp)
                TntText(text = error ?: "", style = TntType.labelSmall, color = colors.danger)
            }
            TntSpacer(height = 18.dp)
            // 保存前校验提示词与 CRON 非空，成功后组装草稿回调。
            TntButton(
                text = stringResource(R.string.automations_save),
                onClick = {
                    val trimmedPrompt = prompt.trim()
                    val trimmedCron = cron.trim()
                    when {
                        trimmedPrompt.isEmpty() -> error = promptRequired
                        trimmedCron.isEmpty() -> error = cronRequired
                        else -> {
                            error = null
                            onSave(
                                AutomationDraft(
                                    name = name.trim(),
                                    prompt = trimmedPrompt,
                                    repo = repo.trim(),
                                    cron = trimmedCron,
                                    enabled = enabled,
                                ),
                            )
                        }
                    }
                },
                enabled = !saving,
                style = TntButtonStyle.Primary,
                modifier = Modifier.fillMaxWidth(),
                height = 44.dp,
            )
        }
    }
}

@Composable
/** 通用输入字段：可选标签、占位提示与多行支持。 */
private fun AutomationField(
    value: String,
    onValueChange: (String) -> Unit,
    placeholder: String,
    modifier: Modifier = Modifier,
    label: String? = null,
    minHeight: androidx.compose.ui.unit.Dp = 46.dp,
    singleLine: Boolean = true,
) {
    val colors = LocalTntColors.current
    // 字段布局：可选标签 + 带占位文字的输入框。
    Column(modifier.fillMaxWidth()) {
        if (label != null) {
            TntText(
                text = label,
                style = TntType.labelSmall,
                color = colors.textSecondary,
                modifier = Modifier.padding(bottom = 4.dp),
            )
        }
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(min = minHeight)
                .background(colors.surfaceRaised, RoundedCornerShape(12.dp))
                .border(0.5.dp, colors.inputBorder, RoundedCornerShape(12.dp))
                .padding(horizontal = 14.dp, vertical = 12.dp),
            contentAlignment = Alignment.TopStart,
        ) {
            if (value.isEmpty()) {
                TntText(text = placeholder, style = TntType.body, color = colors.textTertiary)
            }
            BasicTextField(
                value = value,
                onValueChange = onValueChange,
                singleLine = singleLine,
                textStyle = TntType.body.copy(color = colors.textPrimary),
                cursorBrush = SolidColor(colors.accent),
                modifier = Modifier.fillMaxWidth(),
            )
        }
    }
}

@Composable
/** 运行记录弹层：展示指定任务的历史运行状态、触发方式与错误信息。 */
private fun AutomationRunsSheet(
    automation: Automation,
    runs: List<AutomationRun>?,
    error: String?,
    onRetry: () -> Unit,
    onDismiss: () -> Unit,
) {
    val colors = LocalTntColors.current
    TntSheetLayout(
        title = automation.name,
        onDismiss = onDismiss,
        fillHeight = true,
    ) {
        // 弹层内容：标题与运行记录列表，按加载状态分别展示。
        Column(
            Modifier
                .fillMaxWidth()
                .weight(1f)
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 16.dp)
                .padding(bottom = 24.dp),
        ) {
            TntText(
                text = stringResource(R.string.automations_runs_title),
                style = TntType.bodyMedium,
                color = colors.textPrimary,
            )
            TntSpacer(height = 10.dp)
            // 按运行记录加载状态渲染加载中、错误重试、空状态或记录卡片。
            when {
                runs == null -> Box(Modifier.fillMaxWidth().padding(top = 24.dp), contentAlignment = Alignment.Center) {
                    Spinner()
                }
                error != null && runs.isEmpty() -> Column(Modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally) {
                    TntText(text = stringResource(R.string.automations_action_failed), style = TntType.bodySmall, color = colors.textSecondary)
                    TntSpacer(height = 8.dp)
                    TntTextButton(text = stringResource(R.string.automations_retry), onClick = onRetry)
                }
                runs.isEmpty() -> TntText(
                    text = stringResource(R.string.automations_no_runs),
                    style = TntType.bodySmall,
                    color = colors.textSecondary,
                )
                // 渲染每条运行记录：状态、时间、触发方式与错误。
                else -> runs.forEach { run ->
                    Column(
                        Modifier
                            .fillMaxWidth()
                            .padding(vertical = 8.dp)
                            .clip(RoundedCornerShape(10.dp))
                            .background(colors.surface)
                            .padding(12.dp),
                    ) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            TntText(
                                text = runStatusLabel(run.status),
                                style = TntType.bodyMedium,
                                color = when (run.status.lowercase()) {
                                    "failed", "error" -> colors.danger
                                    "completed", "done", "success" -> colors.success
                                    else -> colors.textPrimary
                                },
                            )
                            Spacer(Modifier.weight(1f))
                            TntText(
                                text = relativeTime(run.startedAt),
                                style = TntType.labelSmall,
                                color = colors.textSecondary,
                            )
                        }
                        if (run.trigger.isNotBlank()) {
                            TntText(
                                text = triggerLabel(run.trigger),
                                style = TntType.labelSmall,
                                color = colors.textSecondary,
                            )
                        }
                        if (run.error.isNotBlank()) {
                            TntSpacer(height = 4.dp)
                            TntText(
                                text = run.error,
                                style = TntType.labelSmall,
                                color = colors.danger,
                                maxLines = 4,
                            )
                        }
                    }
                }
            }
        }
    }
}

/** 将运行状态字符串映射为本地化文案。 */
@Composable
private fun runStatusLabel(status: String): String = when (status.lowercase()) {
    "running" -> stringResource(R.string.automation_run_status_running)
    "starting" -> stringResource(R.string.automation_run_status_starting)
    "waiting" -> stringResource(R.string.automation_run_status_waiting)
    "completed", "done", "success" -> stringResource(R.string.automation_run_status_completed)
    "failed", "error" -> stringResource(R.string.automation_run_status_failed)
    "cancelled", "canceled" -> stringResource(R.string.automation_run_status_cancelled)
    "action_needed" -> stringResource(R.string.automation_run_status_action_needed)
    "archived" -> stringResource(R.string.automation_run_status_archived)
    else -> status.replaceFirstChar { it.uppercase() }.ifBlank { "—" }
}

@Composable
/** 将触发方式字符串映射为本地化文案。 */
private fun triggerLabel(trigger: String): String = when (trigger.lowercase()) {
    "manual" -> stringResource(R.string.automation_run_trigger_manual)
    "schedule", "scheduled" -> stringResource(R.string.automation_run_trigger_scheduled)
    "webhook" -> stringResource(R.string.automation_run_trigger_webhook)
    "event" -> stringResource(R.string.automation_run_trigger_event)
    else -> trigger
}
