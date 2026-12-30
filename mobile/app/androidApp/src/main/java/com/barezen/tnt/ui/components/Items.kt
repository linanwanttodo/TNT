package com.barezen.tnt.ui.components

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.barezen.tnt.model.AgentInfo
import com.barezen.tnt.model.ProjectInfo
import com.barezen.tnt.model.Session
import com.barezen.tnt.model.SessionStatus
import com.barezen.tnt.ui.TntIcon
import com.barezen.tnt.ui.theme.TntShapes
import com.barezen.tnt.ui.theme.TntType
import com.barezen.tnt.ui.theme.LocalTntColors

fun relativeTime(timestamp: Long, now: Long = System.currentTimeMillis()): String {
    if (timestamp <= 0L) return ""
    val diff = (now - timestamp).coerceAtLeast(0L)
    val minute = 60_000L
    val hour = 60 * minute
    val day = 24 * hour
    return when {
        diff < minute -> "Now"
        diff < hour -> "${diff / minute}m"
        diff < day -> "${diff / hour}h"
        diff < 30 * day -> "${diff / day}d"
        else -> "${diff / (30 * day)}mo"
    }
}

fun leadingIconFor(session: Session, agentIcon: String): Pair<String, Color?> {
    return when {
        session.archived -> "ai_archive" to null
        session.status == SessionStatus.WaitingForInput || session.status == SessionStatus.NeedsApproval -> "ai_task_user_input" to null
        session.status == SessionStatus.Failed -> "ai_task_error" to null
        session.status == SessionStatus.Done -> "ai_task_completed" to null
        session.status == SessionStatus.Running -> agentIcon to null
        else -> agentIcon to null
    }
}

@Composable
fun TaskRow(
    session: Session,
    agents: List<AgentInfo>,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    onLongClick: (() -> Unit)? = null,
    showRepo: Boolean = true,
    showChanges: Boolean = true,
    showTime: Boolean = true,
    showCost: Boolean = false,
) {
    val colors = LocalTntColors.current
    val agent = agents.firstOrNull { it.id == session.agentId }
    val (icon, _) = leadingIconFor(session, agent?.icon ?: "ai_agent")
    val rowModifier = if (onLongClick != null) {
        modifier.fillMaxWidth().heightIn(min = 56.dp).linkCombinedClickable(onClick = onClick, onLongClick = onLongClick)
    } else {
        modifier.fillMaxWidth().heightIn(min = 56.dp).linkClickable(onClick = onClick)
    }
    Row(
        modifier = rowModifier.padding(horizontal = 16.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.size(20.dp), contentAlignment = Alignment.Center) {
            TntIcon(icon, size = 16.dp)
        }
        TntSpacer(width = 10.dp)
        Column(Modifier.weight(1f)) {
            TntText(
                text = session.title.ifBlank { "Untitled" },
                style = TntType.listTitle,
                color = if (session.archived) colors.textSecondary else colors.textPrimary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(top = 2.dp)) {
                if (showRepo) {
                    TntText(
                        text = session.displayRepo,
                        style = TntType.secondary,
                        color = colors.textSecondary,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f, fill = false),
                    )
                }
                if (showChanges && (session.added > 0 || session.removed > 0)) {
                    if (showRepo) TntSpacer(width = 8.dp)
                    StatsLabel(added = session.added.takeIf { it > 0 }, removed = session.removed.takeIf { it > 0 })
                }
                if (session.pullRequest != null) {
                    TntSpacer(width = 8.dp)
                    val prIcon = when (session.pullRequest) {
                        com.barezen.tnt.model.PullRequestState.Open -> "pull_request_open"
                        com.barezen.tnt.model.PullRequestState.Merged -> "pull_request_merged"
                        com.barezen.tnt.model.PullRequestState.Closed -> "pull_request_closed"
                    }
                    TntIcon(prIcon, size = 14.dp)
                }
            }
        }
        TntSpacer(width = 8.dp)
        Column(horizontalAlignment = Alignment.End) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                // 勾选「费用」后，在时间前显示本次会话消费金额。
                if (showCost && session.cost != null) {
                    TntText(
                        text = "$" + String.format("%.2f", session.cost),
                        style = TntType.secondary,
                        color = colors.textSecondary,
                        maxLines = 1,
                    )
                    if (showTime) TntSpacer(width = 8.dp)
                }
                if (showTime) {
                    TntText(text = relativeTime(session.updatedAt), style = TntType.secondary, color = colors.textSecondary, maxLines = 1)
                }
            }
            if (session.unread) {
                Spacer(Modifier.height(8.dp))
                Box(Modifier.size(8.dp).clip(CircleShape).background(colors.accent))
            }
        }
    }
}

@Composable
fun RepoCard(
    project: ProjectInfo,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = LocalTntColors.current
    Column(
        modifier = modifier
            .size(width = 130.dp, height = 100.dp)
            .clip(TntShapes.card)
            .background(colors.surface)
            .linkClickable(onClick = onClick)
            .padding(12.dp),
    ) {
        Box(
            Modifier.size(28.dp).clip(CircleShape).background(colors.surfaceRaised),
            contentAlignment = Alignment.Center,
        ) {
            TntIcon("folder_filled", size = 16.dp)
        }
        Spacer(Modifier.weight(1f))
        TntText(text = project.name, style = TntType.label, color = colors.textPrimary, maxLines = 2, overflow = TextOverflow.Ellipsis)
        TntText(text = project.owner, style = TntType.labelSmall, color = colors.textSecondary, maxLines = 1)
    }
}

@Composable
fun GroupHeader(text: String, modifier: Modifier = Modifier) {
    val colors = LocalTntColors.current
    TntText(
        text = text,
        modifier = modifier.padding(start = 16.dp, end = 16.dp, top = 14.dp, bottom = 4.dp),
        style = TntType.sectionHeader,
        color = colors.textTertiary,
        maxLines = 1,
    )
}
