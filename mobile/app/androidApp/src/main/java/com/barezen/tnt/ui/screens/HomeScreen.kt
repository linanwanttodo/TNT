package com.barezen.tnt.ui.screens

import android.content.Context
import androidx.compose.animation.animateContentSize
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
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
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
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
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.unit.Velocity
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Popup
import androidx.compose.ui.window.PopupProperties
import androidx.compose.ui.unit.dp
import com.barezen.tnt.R
import com.barezen.tnt.model.TntTab
import com.barezen.tnt.model.GroupBy
import com.barezen.tnt.model.ListOptions
import com.barezen.tnt.model.ReviewItem
import com.barezen.tnt.model.Session
import com.barezen.tnt.model.SessionStatus
import com.barezen.tnt.model.effortDisplay
import com.barezen.tnt.store.TntSheet
import com.barezen.tnt.store.TntStore
import com.barezen.tnt.store.ComposerTarget
import com.barezen.tnt.store.DemoData
import com.barezen.tnt.store.TargetKind
import com.barezen.tnt.ui.TntIcon
import com.barezen.tnt.ui.components.TntAvatar
import com.barezen.tnt.ui.components.TntChip
import com.barezen.tnt.ui.components.TntIconButton
import com.barezen.tnt.ui.components.TntSegmented
import com.barezen.tnt.ui.components.TntSpacer
import com.barezen.tnt.ui.components.TntText
import com.barezen.tnt.ui.components.TntTextButton
import com.barezen.tnt.ui.components.TntEmptyState
import com.barezen.tnt.ui.components.TntButton
import com.barezen.tnt.ui.components.TntButtonStyle
import com.barezen.tnt.ui.components.AttachActionButton
import com.barezen.tnt.ui.components.AttachmentChip
import com.barezen.tnt.ui.components.GroupHeader
import com.barezen.tnt.ui.components.RepoCard
import com.barezen.tnt.ui.components.TaskRow
import com.barezen.tnt.ui.components.ComposerActionSlot
import com.barezen.tnt.ui.components.SlashCommandPanel
import com.barezen.tnt.ui.components.Spinner
import com.barezen.tnt.ui.components.TntDivider
import com.barezen.tnt.ui.components.VoiceCaptureRow
import com.barezen.tnt.ui.components.linkClickable
import com.barezen.tnt.ui.components.relativeTime
import com.barezen.tnt.ui.theme.TntShapes
import com.barezen.tnt.ui.theme.TntType
import com.barezen.tnt.ui.theme.LocalTntColors

@Composable
fun HomeScreen(store: TntStore) {
    val state = store.state
    Column(Modifier.fillMaxSize()) {
        HomeTopBar(store)
        Box(Modifier.weight(1f)) {
            when (state.tab) {
                TntTab.Review -> ReviewHome(store)
                TntTab.Remote -> RemoteHome(store)
                TntTab.Data -> DataHome(store)
            }
        }
        if (state.searchActive) {
            InlineSearchBar(store)
        } else if (state.tab == TntTab.Remote) {
            CloudBottomComposer(store)
        }
    }
}

private fun initials(name: String): String {
    val parts = name.trim().split(Regex("\\s+")).filter { it.isNotEmpty() }
    return when {
        parts.isEmpty() -> "A"
        parts.size == 1 -> parts[0].take(1)
        else -> parts[0].take(1) + parts[1].take(1)
    }
}

@Composable
private fun HomeTopBar(store: TntStore) {
    val state = store.state
    val colors = LocalTntColors.current
    Row(
        Modifier.fillMaxWidth().height(56.dp).padding(horizontal = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        TntAvatar(
            initials = initials(state.settings.signedInAs),
            size = 42.dp,
            showRing = false,
            onClick = { store.openSettings() },
        )
        TntSpacer(width = 10.dp)
        TntSegmented(
            options = listOf(
                stringResource(R.string.app_tab_switch_review),
                stringResource(R.string.app_tab_switch_remote),
                stringResource(R.string.app_tab_switch_data),
            ),
            selectedIndex = when (state.tab) {
                TntTab.Review -> 0
                TntTab.Remote -> 1
                TntTab.Data -> 2
            },
            onSelect = { index ->
                store.setTab(
                    when (index) {
                        0 -> TntTab.Review
                        1 -> TntTab.Remote
                        else -> TntTab.Data
                    },
                )
            },
            modifier = Modifier.weight(1f),
        )
    }
}

private data class SessionGroup(val label: String?, val sessions: List<Session>)

private fun cloudGroups(context: Context, sessions: List<Session>, options: ListOptions): List<SessionGroup> {
    val filtered = sessions.filter { session ->
        val archiveOk = when (options.archiveMode.lowercase()) {
            "active" -> !session.archived
            "archived" -> session.archived
            else -> true
        }
        if (!archiveOk) return@filter false
        if (!session.archived && session.status !in options.visibleStatuses && session.status != SessionStatus.Archived) return@filter false
        if (!options.showUnread && session.unread) return@filter false
        if (options.repositoryFilter != null && session.displayRepo != options.repositoryFilter) return@filter false
        true
    }.sortedByDescending { it.updatedAt }.let { list ->
        if (options.sessionsVisible > 0) list.take(options.sessionsVisible) else list
    }

    val archived = filtered.filter { it.archived }
    val active = filtered.filterNot { it.archived }

    return when (options.groupBy) {
        GroupBy.Repository -> {
            active.groupBy { it.repo.ifBlank { it.displayRepo } }.toList().sortedBy { it.first }.map { (repo, list) -> SessionGroup(repo, list) } +
                if (archived.isNotEmpty()) listOf(SessionGroup(context.getString(R.string.task_list_item_archived), archived)) else emptyList()
        }
        GroupBy.Date -> active.sortedByDescending { it.updatedAt }.let { list -> list.map { SessionGroup(null, listOf(it)) } }
        GroupBy.Unread -> {
            val unread = active.filter { it.unread }
            val read = active.filterNot { it.unread }
            listOfNotNull(
                if (unread.isNotEmpty()) SessionGroup(context.getString(R.string.task_list_item_unread), unread) else null,
                if (read.isNotEmpty()) SessionGroup(null, read) else null,
            ) + if (archived.isNotEmpty()) listOf(SessionGroup(context.getString(R.string.task_list_item_archived), archived)) else emptyList()
        }
        GroupBy.None -> listOf(SessionGroup(null, active + archived))
        else -> {
            val buckets = listOf(
                SessionGroup(context.getString(R.string.task_list_options_running), active.filter { it.status == SessionStatus.Running }),
                SessionGroup(
                    context.getString(R.string.task_list_item_waiting_for_input),
                    active.filter { it.status == SessionStatus.WaitingForInput || it.status == SessionStatus.NeedsApproval },
                ),
                SessionGroup(context.getString(R.string.task_list_item_idle), active.filter { it.status == SessionStatus.Idle }),
                SessionGroup(context.getString(R.string.task_list_item_done), active.filter { it.status == SessionStatus.Done }),
                SessionGroup(context.getString(R.string.task_list_item_problem), active.filter { it.status == SessionStatus.Failed }),
            ).filter { it.sessions.isNotEmpty() }
            if (archived.isNotEmpty()) {
                buckets + SessionGroup(context.getString(R.string.task_list_item_archived), archived)
            } else buckets
        }
    }
}

@Composable
private fun ReviewHome(store: TntStore) {
    val state = store.state
    val colors = LocalTntColors.current
    LaunchedEffect(Unit) { store.refreshReview() }
    val query = state.searchQuery.trim().lowercase()
    val items = (state.reviewPrs.ifEmpty { DemoData.reviewItems })
        .filter { item ->
            query.isEmpty() ||
                item.title.lowercase().contains(query) ||
                item.repo.lowercase().contains(query) ||
                "#${item.number}".contains(query)
        }
        .let { list -> if (state.listOptions.sessionsVisible > 0) list.take(state.listOptions.sessionsVisible) else list }
        .sortedByDescending { it.updatedAt }
    val groups = items.groupBy { it.repo }.toList().sortedBy { it.first }
    LazyColumn(
        modifier = Modifier.fillMaxSize(),
        contentPadding = PaddingValues(bottom = 12.dp),
    ) {
        if (items.isEmpty()) {
            item(key = "empty") {
                TntEmptyState(
                    icon = "empty_state_desktop",
                    title = stringResource(R.string.review_empty_title),
                    message = stringResource(R.string.review_empty_message),
                )
            }
        }
        groups.forEach { (repo, list) ->
            item(key = "header-$repo") { GroupHeader(repo) }
            items(list, key = { it.id }) { item ->
                ReviewRow(item = item, onClick = { store.openSheet(TntSheet.ReviewDetail(item.id)) })
            }
        }
    }
}

@Composable
private fun ReviewRow(item: ReviewItem, onClick: () -> Unit) {
    val colors = LocalTntColors.current
    val statusColor = when (item.ciStatus) {
        "passing" -> colors.success
        "failing" -> colors.danger
        else -> colors.warning
    }
    val statusIcon = when (item.prStatus) {
        "Merged" -> "pull_request_closed"
        "Draft" -> "pull_request_draft"
        else -> "pull_request_open"
    }
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .heightIn(min = 64.dp)
            .linkClickable(onClick = onClick)
            .padding(horizontal = 16.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        TntIcon(name = statusIcon, size = 20.dp, tint = colors.textSecondary)
        TntSpacer(width = 14.dp)
        Column(Modifier.weight(1f)) {
            TntText(
                text = item.title,
                style = TntType.body,
                color = colors.textPrimary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Row(verticalAlignment = Alignment.CenterVertically) {
                TntText(
                    text = "#${item.number}",
                    style = TntType.bodySmall,
                    color = colors.textSecondary,
                )
                TntSpacer(width = 8.dp)
                TntText(text = "+${item.additions}", style = TntType.bodySmall, color = colors.successText)
                TntSpacer(width = 4.dp)
                TntText(text = "−${item.deletions}", style = TntType.bodySmall, color = colors.dangerText)
                TntSpacer(width = 8.dp)
                TntText(
                    text = when (item.ciStatus) {
                        "passing" -> stringResource(R.string.review_ci_passing)
                        "failing" -> stringResource(R.string.review_ci_failing)
                        else -> stringResource(R.string.review_ci_pending)
                    },
                    style = TntType.bodySmall,
                    color = statusColor,
                )
            }
        }
        TntSpacer(width = 8.dp)
        TntText(
            text = relativeTime(item.updatedAt),
            style = TntType.bodySmall,
            color = colors.textSecondary,
            maxLines = 1,
        )
    }
}

@Composable
private fun InlineSearchBar(store: TntStore) {
    val state = store.state
    val colors = LocalTntColors.current
    val focusRequester = remember { FocusRequester() }
    LaunchedEffect(Unit) {
        runCatching { focusRequester.requestFocus() }
    }
    val hint = if (state.tab == TntTab.Review) {
        stringResource(R.string.search_review_hint)
    } else {
        stringResource(R.string.ide_tree_search_sessions)
    }
    Row(
        Modifier.fillMaxWidth().padding(horizontal = 24.dp).padding(bottom = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Row(
            Modifier
                .weight(1f)
                .height(56.dp)
                .clip(RoundedCornerShape(28.dp))
                .background(colors.surface)
                .border(0.5.dp, colors.inputBorder, RoundedCornerShape(28.dp))
                .padding(horizontal = 16.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            TntIcon(name = "search", size = 22.dp, tint = colors.textSecondary)
            TntSpacer(width = 8.dp)
            Box(Modifier.weight(1f)) {
                BasicTextField(
                    value = state.searchQuery,
                    onValueChange = { store.updateSearchQuery(it) },
                    textStyle = TntType.body.copy(color = colors.textPrimary),
                    cursorBrush = SolidColor(colors.accent),
                    maxLines = 1,
                    modifier = Modifier
                        .fillMaxWidth()
                        .focusRequester(focusRequester)
                        .padding(vertical = 10.dp),
                    decorationBox = { inner ->
                        Box {
                            if (state.searchQuery.isEmpty()) {
                                TntText(
                                    text = hint,
                                    style = TntType.body,
                                    color = colors.textSecondary,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                            inner()
                        }
                    },
                )
            }
        }
        TntSpacer(width = 8.dp)
        Box(
            Modifier
                .size(56.dp)
                .clip(CircleShape)
                .background(colors.surface)
                .linkClickable { store.closeSearch() },
            contentAlignment = Alignment.Center,
        ) {
            TntIcon(name = "close", size = 22.dp, tint = colors.textPrimary)
        }
    }
}

@Composable
private fun SetupStep(icon: String, plain: String, bold: String) {
    val colors = LocalTntColors.current
    Row(
        modifier = Modifier.fillMaxWidth().padding(horizontal = 24.dp, vertical = 10.dp),
        verticalAlignment = Alignment.Top,
    ) {
        Box(
            Modifier.size(36.dp).clip(CircleShape).background(colors.surface),
            contentAlignment = Alignment.Center,
        ) {
            TntIcon(icon, size = 20.dp)
        }
        TntSpacer(width = 12.dp)
        val annotation = androidx.compose.ui.text.buildAnnotatedString {
            withStyle(androidx.compose.ui.text.SpanStyle(color = colors.textPrimary)) {
                append(plain)
                if (!plain.endsWith(" ")) append(" ")
            }
            withStyle(
                androidx.compose.ui.text.SpanStyle(
                    color = colors.textPrimary,
                    fontWeight = androidx.compose.ui.text.font.FontWeight.SemiBold,
                ),
            ) { append(bold) }
        }
        TntText(
            text = annotation,
            style = TntType.bodySmall.copy(fontSize = 14.sp),
            color = colors.textSecondary,
            modifier = Modifier.weight(1f),
        )
    }
}

@Composable
private fun RemoteHome(store: TntStore) {
    val state = store.state
    val context = androidx.compose.ui.platform.LocalContext.current
    val host = state.hosts.firstOrNull { it.id == state.selectedHostId }
        ?: state.hosts.firstOrNull { it.online }
        ?: state.hosts.firstOrNull()
    val remoteSessions = state.sessions
        .filter { session ->
            val q = state.searchQuery.trim()
            q.isEmpty() || session.title.contains(q, true) || session.repo.contains(q, true)
        }
    val groups = cloudGroups(context, remoteSessions, state.listOptions)
    PullRefreshContainer(
        refreshing = state.refreshing,
        onRefresh = { store.refresh() },
        modifier = Modifier.fillMaxSize(),
    ) {
        LazyColumn(
            modifier = Modifier.fillMaxSize(),
            contentPadding = PaddingValues(bottom = 12.dp),
        ) {
            item(key = "host-selector") { HostSelector(store, host) }
            if (groups.isEmpty()) {
                item(key = "remote-empty") {
                    TntEmptyState(
                        icon = "empty_state_desktop",
                        title = context.getString(R.string.session_history_empty_title),
                        message = context.getString(R.string.session_task_list_empty_description),
                    )
                }
            }
            groups.forEach { group ->
                if (group.label != null) {
                    item(key = "header-${group.label}") { GroupHeader(group.label) }
                }
                items(group.sessions, key = { it.id }) { session ->
                    TaskRow(
                        session = session,
                        agents = state.agents,
                        onClick = { store.openSession(session.id) },
                        onLongClick = { store.openSheet(TntSheet.TaskMenu(session.id)) },
                        showRepo = false,
                        showChanges = state.listOptions.showChanges,
                        showTime = state.listOptions.showTime,
                        showCost = state.listOptions.showCost,
                    )
                }
            }
        }
    }
}

@Composable
private fun HostSelector(store: TntStore, host: com.barezen.tnt.model.PairedHost?) {
    val state = store.state
    val colors = LocalTntColors.current
    var expanded by remember { mutableStateOf(false) }
    var addMenu by remember { mutableStateOf(false) }
    var addSub by remember { mutableStateOf(false) }
    val current = host
    val osIcon = if (current != null) osIconFor(current.platform) else "add_project"
    Box(Modifier.fillMaxWidth().padding(start = 12.dp, end = 12.dp, top = 8.dp)) {
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        Row(
            Modifier
                .widthIn(max = 240.dp)
                .height(36.dp)
                .clip(RoundedCornerShape(50))
                .background(colors.surface)
                .linkClickable { expanded = !expanded }
                .padding(start = 10.dp, end = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            TntIcon(name = osIcon, size = 20.dp, tint = colors.textPrimary)
            TntSpacer(width = 8.dp)
            TntText(
                text = current?.machineName ?: stringResource(R.string.host_add),
                style = TntType.body,
                color = colors.textPrimary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f, fill = false),
            )
            TntSpacer(width = 4.dp)
            TntIcon(
                name = if (expanded) "chevron_up" else "chevron_down",
                size = 16.dp,
                tint = colors.textSecondary,
            )
        }
        Spacer(Modifier.weight(1f))
        TntIconButton(
            icon = "search",
            onClick = { store.openSearch() },
            size = 44.dp,
            iconSize = 22.dp,
            tint = colors.textPrimary,
            contentDescription = stringResource(R.string.ide_tree_search_sessions),
        )
        TntIconButton(
            icon = "add",
            onClick = { store.openSheet(TntSheet.RemoteAdd()) },
            size = 44.dp,
            iconSize = 22.dp,
            tint = colors.textPrimary,
            contentDescription = "add",
        )
        TntIconButton(
            icon = "filter",
            onClick = { store.openSheet(TntSheet.ListOptionsSheet()) },
            size = 44.dp,
            iconSize = 22.dp,
            tint = colors.textPrimary,
            contentDescription = stringResource(R.string.session_list_options_title),
        )
        }
        if (expanded) {
            Popup(
                popupPositionProvider = remember { com.barezen.tnt.ui.components.BelowLeftPopupProvider() },
                onDismissRequest = { expanded = false },
                properties = PopupProperties(focusable = true),
            ) {
                Column(
                    Modifier
                        .width(IntrinsicSize.Max)
                        .widthIn(min = 132.dp, max = 240.dp)
                        .shadow(12.dp, RoundedCornerShape(12.dp))
                        .clip(RoundedCornerShape(12.dp))
                        .background(colors.surface)
                        .border(0.5.dp, colors.divider, RoundedCornerShape(12.dp)),
                ) {
                    state.hosts.forEach { item ->
                        Row(
                            Modifier
                                .fillMaxWidth()
                                .height(48.dp)
                                .linkClickable {
                                    store.selectHost(item.id)
                                    expanded = false
                                }
                                .padding(horizontal = 14.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Box(Modifier.size(12.dp), contentAlignment = Alignment.Center) {
                                if (item.id == current?.id) {
                                    Box(Modifier.size(7.dp).clip(CircleShape).background(colors.textPrimary))
                                }
                            }
                            TntSpacer(width = 8.dp)
                            TntIcon(name = osIconFor(item.platform), size = 24.dp, tint = colors.textPrimary)
                            TntSpacer(width = 10.dp)
                            TntText(
                                text = item.machineName,
                                style = TntType.body,
                                color = colors.textPrimary,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f),
                            )
                        }
                    }
                    TntDivider(Modifier.padding(horizontal = 14.dp))
                    MenuEntryRow(icon = "add_project", label = stringResource(R.string.host_add)) {
                        expanded = false
                        store.startPairing(null)
                    }
                    MenuEntryRow(icon = "desktop", label = stringResource(R.string.manage_hosts_title)) {
                        expanded = false
                        store.openManageHosts()
                    }
                }
            }
        }
    }
}

@Composable
private fun MenuEntryRow(icon: String, label: String, onClick: () -> Unit) {
    val colors = LocalTntColors.current
    Row(
        Modifier.fillMaxWidth().linkClickable(onClick = onClick).padding(horizontal = 14.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        TntIcon(name = icon, size = 20.dp, tint = colors.textPrimary)
        TntSpacer(width = 10.dp)
        TntText(
            text = label,
            style = TntType.body,
            color = colors.textPrimary,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f, fill = false),
        )
    }
}

internal fun osIconFor(platform: String): String = when (platform.lowercase()) {
    "windows", "win" -> "os_windows"
    "mac", "macos", "darwin" -> "os_mac"
    else -> "os_linux"
}

@Composable
private fun DiscoveredHostCard(
    ideName: String,
    machineName: String,
    projects: List<String>,
    icon: String,
    online: Boolean,
    onClick: () -> Unit,
) {
    val colors = LocalTntColors.current
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 16.dp, vertical = 4.dp)
            .clip(TntShapes.card)
            .background(colors.surface)
            .linkClickable(onClick = onClick)
            .padding(12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(
            Modifier.size(40.dp).clip(RoundedCornerShape(10.dp)).background(colors.surfaceRaised),
            contentAlignment = Alignment.Center,
        ) {
            TntIcon(icon, size = 24.dp)
        }
        TntSpacer(width = 12.dp)
        Column(Modifier.weight(1f)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                TntText(text = ideName, style = TntType.bodyMedium, color = if (online) colors.textPrimary else colors.textSecondary, maxLines = 1, modifier = Modifier.weight(1f, fill = false))
                if (!online) {
                    TntSpacer(width = 6.dp)
                    TntText(text = stringResource(R.string.ide_tree_offline), style = TntType.labelSmall, color = colors.textTertiary, maxLines = 1)
                }
            }
            TntText(text = machineName, style = TntType.labelSmall, color = colors.textSecondary, maxLines = 1)
            if (projects.isNotEmpty()) {
                TntText(
                    text = projectSummary(projects),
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

private fun projectSummary(projects: List<String>): String {
    if (projects.size <= 2) return projects.joinToString(", ")
    return projects.take(2).joinToString(", ") + " and ${projects.size - 2} more"
}

@Composable
private fun PairedHostCard(
    name: String,
    machineName: String,
    projects: List<String>,
    icon: String,
    online: Boolean,
    onClick: () -> Unit,
) {
    val colors = LocalTntColors.current
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 16.dp, vertical = 4.dp)
            .clip(TntShapes.card)
            .background(colors.surface)
            .linkClickable(onClick = onClick)
            .padding(12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(
            Modifier.size(40.dp).clip(RoundedCornerShape(10.dp)).background(colors.surfaceRaised),
            contentAlignment = Alignment.Center,
        ) {
            TntIcon(icon, size = 24.dp)
        }
        TntSpacer(width = 12.dp)
        Column(Modifier.weight(1f)) {
            TntText(text = name, style = TntType.bodyMedium, color = colors.textPrimary, maxLines = 1)
            TntText(text = machineName, style = TntType.labelSmall, color = colors.textSecondary, maxLines = 1)
            if (projects.isNotEmpty()) {
                TntText(
                    text = projectSummary(projects),
                    style = TntType.labelSmall,
                    color = colors.textSecondary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
        Box(
            Modifier.size(8.dp).clip(CircleShape).background(if (online) colors.success else colors.textTertiary),
        )
        TntSpacer(width = 8.dp)
        TntIcon("chevron_right", size = 16.dp, tint = colors.textTertiary)
    }
}

@Composable
private fun CloudBottomComposer(store: TntStore) {
    val state = store.state
    val colors = LocalTntColors.current
    val target = ComposerTarget(TargetKind.Home)
    val voice = state.voice
    val voiceHere = voice.target == target && (voice.recording || voice.transcribing)
    val hasContent = state.homeDraft.isNotBlank() || state.homeAttachments.isNotEmpty()
    val focusManager = LocalFocusManager.current
    val focusRequester = remember { FocusRequester() }
    var focusExpanded by remember { mutableStateOf(false) }
    var expandedHadFocus by remember { mutableStateOf(false) }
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
    val agent = state.agents.firstOrNull { it.id == state.draftAgentId } ?: state.agents.firstOrNull()
    val model = agent?.models?.firstOrNull { it.id == state.draftModelId } ?: agent?.defaultModel
    val effort = state.draftEffort.ifBlank { model?.defaultEffort ?: "" }
    val language = LocalConfiguration.current.locales[0].language
    val modelLabel = listOfNotNull(model?.name, effort.takeIf { it.isNotBlank() }?.let { effortDisplay(it, language) }).joinToString(" ")
    val projectName = state.selectedRepoCard ?: state.projects.firstOrNull()?.name ?: ""
    val expansion by androidx.compose.animation.core.animateFloatAsState(
        targetValue = if (expanded) 1f else 0f,
        animationSpec = androidx.compose.animation.core.spring(
            dampingRatio = 0.82f,
            stiffness = 300f,
        ),
        label = "composerExpansion",
    )
    val controlsAlpha by androidx.compose.animation.core.animateFloatAsState(
        targetValue = if (expanded) 1f else 0f,
        animationSpec = androidx.compose.animation.core.spring(
            dampingRatio = 0.9f,
            stiffness = 360f,
        ),
        label = "composerControls",
    )
    // 折叠与展开保持相同左右边距，只做纵向放大动画。
    val hPad = 12.dp
    val cardHeight = (56f + (132f - 56f) * expansion).dp
    val cardRadius = (28f + (20f - 28f) * expansion).dp
    val composerShape = RoundedCornerShape(cardRadius)

    Column(
        Modifier
            .fillMaxWidth()
            .padding(horizontal = hPad)
            .padding(bottom = 12.dp),
    ) {
        if (expanded && projectName.isNotBlank() && state.homeAttachments.isEmpty() && !state.homeDraft.startsWith("/")) {
            Row(Modifier.fillMaxWidth().padding(bottom = 10.dp)) {
                Row(
                    Modifier
                        .height(34.dp)
                        .clip(RoundedCornerShape(50))
                        .background(colors.surface)
                        .border(0.5.dp, colors.inputBorder, RoundedCornerShape(50))
                        .linkClickable {
                            focusExpanded = false
                            focusManager.clearFocus()
                            store.openSheet(TntSheet.Projects(state.selectedRepoCard))
                        }
                        .padding(start = 12.dp, end = 14.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    TntIcon("folder", size = 18.dp, tint = colors.textPrimary)
                    TntSpacer(width = 6.dp)
                    TntText(text = projectName, style = TntType.body, color = colors.textPrimary, maxLines = 1)
                }
            }
        }
        if (state.homeAttachments.isNotEmpty()) {
            LazyRow(
                modifier = Modifier.fillMaxWidth().padding(bottom = 8.dp),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                items(state.homeAttachments, key = { it.id }) { attachment ->
                    AttachmentChip(attachment = attachment, onRemove = { store.removeAttachment(target, attachment.id) })
                }
            }
        }
        if (expanded) {
            SlashCommandPanel(
                draft = state.homeDraft,
                onPick = { store.updateHomeDraft(it) },
                modifier = Modifier.padding(bottom = 8.dp),
            )
        }
        Row(verticalAlignment = Alignment.Bottom) {
            Box(
                Modifier
                    .weight(1f)
                    .heightIn(min = cardHeight)
                    .clip(composerShape)
                    .background(colors.surface)
                    .border(0.5.dp, colors.inputBorder, composerShape),
                contentAlignment = Alignment.CenterStart,
            ) {
                when {
                    expanded -> Column(
                        Modifier
                            .fillMaxWidth()
                            .heightIn(min = 132.dp)
                            .padding(start = 4.dp, end = 4.dp, top = 10.dp, bottom = 4.dp),
                        verticalArrangement = Arrangement.SpaceBetween,
                    ) {
                        BasicTextField(
                            value = state.homeDraft,
                            onValueChange = { store.updateHomeDraft(it) },
                            textStyle = TntType.body.copy(color = colors.textPrimary),
                            cursorBrush = SolidColor(colors.accent),
                            maxLines = 8,
                            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
                            keyboardActions = KeyboardActions(onSend = {
                                if (hasContent) {
                                    store.sendFromHome()
                                    focusExpanded = false
                                    focusManager.clearFocus()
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
                                },
                            decorationBox = { inner ->
                                Box {
                                    if (state.homeDraft.isEmpty()) {
                                        TntText(
                                            text = stringResource(R.string.task_chat_input_task_hint),
                                            style = TntType.body,
                                            color = colors.textSecondary,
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
                            AttachActionButton(store = store, target = target, iconSize = 18.dp)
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
                                            store.openConfigure(null)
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
                            if (hasContent) {
                                ComposerActionSlot(
                                    icon = "arrow_up",
                                    onClick = {
                                        store.sendFromHome()
                                        focusExpanded = false
                                        focusManager.clearFocus()
                                    },
                                    background = colors.accent,
                                    tint = colors.onAccent,
                                    iconSize = 18.dp,
                                    contentDescription = stringResource(R.string.chat_input_buttons_send),
                                )
                            } else {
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
                    else -> Row(
                        Modifier.fillMaxWidth().height(56.dp).padding(horizontal = 4.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        AttachActionButton(store = store, target = target, iconSize = 18.dp)
                        Box(Modifier.weight(1f).padding(horizontal = 2.dp)) {
                            BasicTextField(
                                value = state.homeDraft,
                                onValueChange = { store.updateHomeDraft(it) },
                                textStyle = TntType.body.copy(color = colors.textPrimary),
                                cursorBrush = SolidColor(colors.accent),
                                maxLines = 1,
                                keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
                                keyboardActions = KeyboardActions(onSend = {
                                    if (hasContent) {
                                        store.sendFromHome()
                                        focusExpanded = false
                                        focusManager.clearFocus()
                                    }
                                }),
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .onFocusChanged { if (it.isFocused) focusExpanded = true }
                                    .padding(vertical = 10.dp),
                                decorationBox = { inner ->
                                    Box {
                                        if (state.homeDraft.isEmpty()) {
                                            TntText(
                                                text = stringResource(R.string.task_chat_input_task_hint),
                                                style = TntType.body,
                                                color = colors.textSecondary,
                                                maxLines = 1,
                                                overflow = TextOverflow.Ellipsis,
                                            )
                                        }
                                        inner()
                                    }
                                },
                            )
                        }
                        if (hasContent) {
                            ComposerActionSlot(
                                icon = "arrow_up",
                                onClick = {
                                    store.sendFromHome()
                                    focusExpanded = false
                                    focusManager.clearFocus()
                                },
                                background = colors.accent,
                                tint = colors.onAccent,
                                iconSize = 18.dp,
                                contentDescription = stringResource(R.string.chat_input_buttons_send),
                            )
                        } else {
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
    }
}

@Composable
private fun DataHome(store: TntStore) {
    // 顶部四段切换：费用 / Token / 余额 / SSH（第 4 项为并列入口，原三项保持不变）
    var view by remember { mutableStateOf(1) }
    var windowDays by remember { mutableStateOf(7) }
    Column(Modifier.fillMaxSize()) {
        Row(Modifier.fillMaxWidth().padding(horizontal = 12.dp).padding(top = 8.dp, bottom = 8.dp)) {
            TntSegmented(
                options = listOf(
                    stringResource(R.string.data_view_cost),
                    stringResource(R.string.data_view_tokens),
                    stringResource(R.string.data_view_limits),
                    stringResource(R.string.data_view_ssh),
                ),
                selectedIndex = view,
                onSelect = { view = it },
                modifier = Modifier.fillMaxWidth(),
            )
        }
        Box(Modifier.fillMaxSize().padding(horizontal = 12.dp)) {
            when (view) {
                0 -> DataCostView(windowDays) { windowDays = it }
                1 -> DataTokensView(windowDays) { windowDays = it }
                2 -> DataBalanceView(store)
                else -> DataSshView(store)
            }
        }
    }
}

internal fun formatTokens(value: Int): String {
    val s = value.toString()
    val sb = StringBuilder()
    for ((i, ch) in s.withIndex()) {
        if (i > 0 && (s.length - i) % 3 == 0) sb.append(',')
        sb.append(ch)
    }
    return sb.toString()
}

@Composable
private fun PullRefreshContainer(
    refreshing: Boolean,
    onRefresh: () -> Unit,
    modifier: Modifier = Modifier,
    content: @Composable androidx.compose.foundation.layout.BoxScope.() -> Unit,
) {
    // 使用 Material3 原生下拉刷新组件，保证与系统手势一致、手感顺滑
    androidx.compose.material3.pulltorefresh.PullToRefreshBox(
        isRefreshing = refreshing,
        onRefresh = onRefresh,
        modifier = modifier,
    ) {
        content()
    }
}
