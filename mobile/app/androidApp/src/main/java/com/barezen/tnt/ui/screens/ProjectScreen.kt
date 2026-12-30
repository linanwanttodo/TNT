package com.barezen.tnt.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.barezen.tnt.R
import com.barezen.tnt.model.AgentInfo
import com.barezen.tnt.model.AgentModel
import com.barezen.tnt.model.Session
import com.barezen.tnt.model.effortDisplay
import com.barezen.tnt.store.TntSheet
import com.barezen.tnt.store.TntStore
import com.barezen.tnt.store.ComposerTarget
import com.barezen.tnt.store.Route
import com.barezen.tnt.store.TargetKind
import com.barezen.tnt.ui.TntIcon
import com.barezen.tnt.ui.components.TntButton
import com.barezen.tnt.ui.components.TntButtonStyle
import com.barezen.tnt.ui.components.TntChangedFileCard
import com.barezen.tnt.ui.components.TntChip
import com.barezen.tnt.ui.components.TntEmptyState
import com.barezen.tnt.ui.components.TntIconButton
import com.barezen.tnt.ui.components.TntSegmented
import com.barezen.tnt.ui.components.TntSpacer
import com.barezen.tnt.ui.components.TntText
import com.barezen.tnt.ui.components.TntTopBar
import com.barezen.tnt.ui.components.AttachmentChip
import com.barezen.tnt.ui.components.GroupHeader
import com.barezen.tnt.ui.components.StatsLabel
import com.barezen.tnt.ui.components.TaskRow
import com.barezen.tnt.ui.components.VoiceCaptureRow
import com.barezen.tnt.ui.components.linkClickable
import com.barezen.tnt.ui.components.relativeTime
import com.barezen.tnt.ui.theme.TntShapes
import com.barezen.tnt.ui.theme.TntType
import com.barezen.tnt.ui.theme.LocalTntColors

@Composable
fun ProjectScreen(store: TntStore, projectId: String) {
    val state = store.state
    val colors = LocalTntColors.current
    val project = state.projects.firstOrNull { it.id == projectId } ?: return
    var tab by remember { mutableStateOf(0) }
    val sessions = state.sessions.filter { it.projectId == projectId || it.repo == project.name }
    val agent = state.agents.firstOrNull { it.id == state.draftAgentId } ?: state.agents.first()
    val model = agent.models.firstOrNull { it.id == state.draftModelId } ?: agent.defaultModel

    Box(Modifier.fillMaxSize()) {
        Column(Modifier.fillMaxSize()) {
            TntTopBar(
                title = project.name,
                subtitle = project.owner,
                onBack = { store.back() },
                backContentDescription = stringResource(R.string.page_header_back),
                actions = {
                    TntIconButton(
                        icon = "filter",
                        onClick = { store.openSheet(TntSheet.ListOptionsSheet(projectId)) },
                        tint = colors.textSecondary,
                    )
                },
            )
            TntSegmented(
                options = listOf("Tasks", "Files", "Commits"),
                selectedIndex = tab,
                onSelect = { tab = it },
                modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 6.dp),
            )
            Box(Modifier.weight(1f)) {
                when (tab) {
                    0 -> ProjectTasks(store, projectId, sessions)
                    1 -> ProjectFiles(store, sessions)
                    else -> ProjectCommits(store, sessions)
                }
            }
            ProjectComposer(store, projectId, agent, model)
        }
        Box(Modifier.align(Alignment.BottomEnd).padding(end = 16.dp, bottom = 170.dp)) {
            Box(
                Modifier
                    .size(48.dp)
                    .clip(CircleShape)
                    .background(colors.surfaceRaised)
                    .linkClickable { store.openSheet(TntSheet.Configure(null)) },
                contentAlignment = Alignment.Center,
            ) {
                TntIcon(agent.icon, size = 26.dp)
            }
        }
    }
}

@Composable
private fun ProjectTasks(store: TntStore, projectId: String, sessions: List<Session>) {
    val state = store.state
    val visible = sessions.sortedByDescending { it.updatedAt }
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(bottom = 12.dp)) {
        if (visible.isEmpty()) {
            item {
                TntEmptyState(
                    icon = "empty_state_desktop",
                    title = stringResource(R.string.session_task_list_repository_empty_title),
                    message = stringResource(R.string.session_task_list_empty_description),
                )
            }
        }
        items(visible, key = { it.id }) { session ->
            TaskRow(
                session = session,
                agents = state.agents,
                onClick = { store.openSession(session.id) },
                onLongClick = { store.openSheet(TntSheet.TaskMenu(session.id)) },
            )
        }
    }
}

@Composable
private fun ProjectFiles(store: TntStore, sessions: List<Session>) {
    val withChanges = sessions.filter { it.changes.isNotEmpty() }
    if (withChanges.isEmpty()) {
        Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
            TntEmptyState(
                icon = "file_types_diff",
                title = stringResource(R.string.session_overview_no_changes),
                message = stringResource(R.string.session_overview_no_changes_message),
            )
        }
        return
    }
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(bottom = 12.dp)) {
        withChanges.forEach { session ->
            item(key = "h-${session.id}") { GroupHeader(session.title) }
            items(session.changes, key = { "${session.id}-${it.path}" }) { file ->
                Box(Modifier.padding(horizontal = 16.dp, vertical = 3.dp)) {
                    TntChangedFileCard(file = file, onClick = {
                        store.openSheet(TntSheet.TaskDetails(session.id, com.barezen.tnt.store.DetailTab.Changes))
                    })
                }
            }
        }
    }
}

@Composable
private fun ProjectCommits(store: TntStore, sessions: List<Session>) {
    val commits = sessions.flatMap { session -> session.commits.map { session to it } }.sortedByDescending { it.second.time }
    if (commits.isEmpty()) {
        Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
            TntEmptyState(
                icon = "vcs_commit",
                title = stringResource(R.string.session_overview_no_commits),
                message = stringResource(R.string.session_overview_no_commits_message),
            )
        }
        return
    }
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(bottom = 12.dp)) {
        items(commits, key = { "${it.first.id}-${it.second.hash}" }) { (session, commit) ->
            Row(
                Modifier
                    .fillMaxWidth()
                    .linkClickable { store.openSheet(TntSheet.TaskDetails(session.id, com.barezen.tnt.store.DetailTab.Commits)) }
                    .padding(horizontal = 16.dp, vertical = 10.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Box(
                    Modifier.size(36.dp).clip(CircleShape).background(LocalTntColors.current.surface),
                    contentAlignment = Alignment.Center,
                ) {
                    TntIcon("vcs_commit", size = 18.dp)
                }
                TntSpacer(width = 10.dp)
                Column(Modifier.weight(1f)) {
                    TntText(text = commit.message, style = TntType.bodyMedium, color = LocalTntColors.current.textPrimary, maxLines = 2)
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        TntText(text = commit.hash, style = TntType.monoSmall, color = LocalTntColors.current.textSecondary, maxLines = 1)
                        TntSpacer(width = 8.dp)
                        TntText(text = session.title, style = TntType.labelSmall, color = LocalTntColors.current.textTertiary, maxLines = 1, modifier = Modifier.weight(1f))
                        TntText(text = relativeTime(commit.time), style = TntType.labelSmall, color = LocalTntColors.current.textTertiary, maxLines = 1)
                    }
                }
                TntSpacer(width = 8.dp)
                StatsLabel(added = commit.added.takeIf { it > 0 }, removed = commit.removed.takeIf { it > 0 })
            }
        }
    }
}

@Composable
private fun ProjectComposer(store: TntStore, projectId: String, agent: AgentInfo, model: AgentModel) {
    val state = store.state
    val colors = LocalTntColors.current
    val project = state.projects.firstOrNull { it.id == projectId } ?: return
    val draft = state.projectDrafts[projectId] ?: ""
    val attachments = state.projectAttachments[projectId] ?: emptyList()
    val target = ComposerTarget(TargetKind.Project, projectId)
    val voiceHere = state.voice.target == target && (state.voice.recording || state.voice.transcribing)
    val hasContent = draft.isNotBlank() || attachments.isNotEmpty()
    val focusManager = androidx.compose.ui.platform.LocalFocusManager.current

    Column(Modifier.fillMaxWidth().padding(horizontal = 12.dp).padding(bottom = 10.dp)) {
        Row(Modifier.padding(horizontal = 4.dp, vertical = 4.dp), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            TntChip(text = project.name, icon = "folder_filled")
            TntChip(text = project.branch, icon = "git_branch")
        }
        val language = LocalConfiguration.current.locales[0].language
        val effort = effortDisplay(state.draftEffort, language)
        Column(
            Modifier
                .fillMaxWidth()
                .heightIn(min = 132.dp)
                .clip(TntShapes.composerCard)
                .background(colors.surface)
                .border(0.5.dp, colors.inputBorder, TntShapes.composerCard)
                .padding(10.dp),
        ) {
            if (attachments.isNotEmpty()) {
                LazyRow(Modifier.padding(bottom = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    items(attachments, key = { it.id }) { attachment ->
                        AttachmentChip(attachment = attachment, onRemove = { store.removeAttachment(target, attachment.id) })
                    }
                }
            }
            if (voiceHere) {
                VoiceCaptureRow(store, Modifier.padding(vertical = 8.dp))
            } else {
                Box(Modifier.fillMaxWidth().heightIn(min = 64.dp)) {
                    BasicTextField(
                        value = draft,
                        onValueChange = { store.updateProjectDraft(projectId, it) },
                        textStyle = TntType.body.copy(color = colors.textPrimary),
                        cursorBrush = SolidColor(colors.accent),
                        maxLines = 6,
                        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
                        keyboardActions = KeyboardActions(onSend = {
                            store.sendFromProject(projectId)
                            focusManager.clearFocus()
                        }),
                        modifier = Modifier.fillMaxWidth().padding(top = 4.dp),
                        decorationBox = { inner ->
                            Box {
                                if (draft.isEmpty()) {
                                    TntText(
                                        text = stringResource(R.string.task_chat_input_task_hint),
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
            }
            Row(Modifier.fillMaxWidth().height(36.dp), verticalAlignment = Alignment.CenterVertically) {
                TntIconButton(
                    icon = "add",
                    onClick = { store.openSheet(TntSheet.AttachmentSource(target)) },
                    size = 36.dp,
                    iconSize = 18.dp,
                    background = colors.surfaceRaised,
                    tint = colors.textPrimary,
                )
                TntSpacer(width = 8.dp)
                Row(
                    Modifier
                        .height(32.dp)
                        .clip(RoundedCornerShape(50))
                        .background(colors.surfaceRaised)
                        .linkClickable { store.openSheet(TntSheet.Configure(null)) }
                        .padding(horizontal = 10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    TntIcon(agent.icon, size = 14.dp)
                    TntSpacer(width = 4.dp)
                    TntText(text = "${model.name} $effort", style = TntType.chip, color = colors.textSecondary, maxLines = 1)
                }
                Spacer(Modifier.weight(1f))
                if (voiceHere) {
                    TntIconButton(icon = "ai_stop", onClick = { store.stopVoice() }, size = 36.dp, iconSize = 16.dp, background = colors.accent, tint = colors.onAccent)
                } else if (hasContent) {
                    TntIconButton(
                        icon = "arrow_up",
                        onClick = {
                            store.sendFromProject(projectId)
                            focusManager.clearFocus()
                        },
                        size = 36.dp,
                        iconSize = 16.dp,
                        background = colors.accent,
                        tint = colors.onAccent,
                        contentDescription = stringResource(R.string.chat_input_buttons_send),
                    )
                    TntSpacer(width = 8.dp)
                    TntIconButton(
                        icon = "ai_voice_command",
                        onClick = { store.startVoice(target) },
                        size = 36.dp,
                        iconSize = 18.dp,
                        background = colors.accent,
                        tint = colors.onAccent,
                        contentDescription = stringResource(R.string.chat_input_buttons_record_voice),
                    )
                } else {
                    TntIconButton(
                        icon = "ai_voice_command",
                        onClick = { store.startVoice(target) },
                        size = 36.dp,
                        iconSize = 18.dp,
                        background = colors.accent,
                        tint = colors.onAccent,
                        contentDescription = stringResource(R.string.chat_input_buttons_record_voice),
                    )
                }
            }
        }
    }
}
