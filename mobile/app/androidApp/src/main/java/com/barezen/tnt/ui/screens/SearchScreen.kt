package com.barezen.tnt.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.barezen.tnt.R
import com.barezen.tnt.store.TntSheet
import com.barezen.tnt.store.TntStore
import com.barezen.tnt.ui.TntIcon
import com.barezen.tnt.ui.components.TntEmptyState
import com.barezen.tnt.ui.components.TntIconButton
import com.barezen.tnt.ui.components.TntSpacer
import com.barezen.tnt.ui.components.TntText
import com.barezen.tnt.ui.components.TaskRow
import com.barezen.tnt.ui.theme.TntType
import com.barezen.tnt.ui.theme.LocalTntColors

@Composable
fun SearchScreen(store: TntStore) {
    val state = store.state
    val colors = LocalTntColors.current
    val query = state.searchQuery
    val focusRequester = remember { FocusRequester() }
    val keyboard = LocalSoftwareKeyboardController.current
    val results = remember(query, state.sessions) {
        val q = query.trim().lowercase()
        if (q.isEmpty()) emptyList()
        else state.sessions.filter {
            it.title.lowercase().contains(q) ||
                it.displayRepo.lowercase().contains(q) ||
                it.repo.lowercase().contains(q)
        }.sortedByDescending { it.updatedAt }
    }

    LaunchedEffect(Unit) {
        focusRequester.requestFocus()
        keyboard?.show()
    }

    Column(Modifier.fillMaxSize()) {
        Row(
            modifier = Modifier.fillMaxWidth().padding(horizontal = 8.dp, vertical = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            TntIconButton(
                icon = "chevron_left",
                onClick = { store.closeSearch() },
                size = 40.dp,
                iconSize = 20.dp,
                contentDescription = stringResource(R.string.page_header_back),
            )
            Row(
                modifier = Modifier
                    .weight(1f)
                    .height(40.dp)
                    .clip(RoundedCornerShape(10.dp))
                    .background(colors.surface)
                    .border(0.5.dp, colors.inputBorder, RoundedCornerShape(10.dp))
                    .padding(horizontal = 10.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                TntIcon("search", size = 16.dp, tint = colors.textSecondary)
                TntSpacer(width = 8.dp)
                Box(Modifier.weight(1f)) {
                    BasicTextField(
                        value = query,
                        onValueChange = { store.updateSearchQuery(it) },
                        textStyle = TntType.bodySmall.copy(color = colors.textPrimary),
                        cursorBrush = SolidColor(colors.accent),
                        maxLines = 1,
                        modifier = Modifier.fillMaxWidth().focusRequester(focusRequester),
                        decorationBox = { inner ->
                            Box {
                                if (query.isEmpty()) {
                                    TntText(
                                        text = stringResource(R.string.task_chat_input_search_hint),
                                        style = TntType.bodySmall,
                                        color = colors.textTertiary,
                                        maxLines = 1,
                                    )
                                }
                                inner()
                            }
                        },
                    )
                }
                if (query.isNotEmpty()) {
                    TntIconButton(
                        icon = "close_small",
                        onClick = { store.updateSearchQuery("") },
                        size = 28.dp,
                        iconSize = 12.dp,
                    )
                }
            }
        }
        Box(Modifier.weight(1f)) {
            when {
                query.isBlank() -> {
                    TntEmptyState(
                        icon = "search",
                        title = stringResource(R.string.task_chat_input_search_tasks),
                        message = stringResource(R.string.session_task_list_search_description),
                    )
                }
                results.isEmpty() -> {
                    TntEmptyState(
                        icon = "ai_chat_history",
                        title = stringResource(R.string.session_task_list_no_tasks_found),
                        message = stringResource(R.string.session_task_list_search_description),
                    )
                }
                else -> {
                    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(bottom = 16.dp)) {
                        items(results, key = { it.id }) { session ->
                            TaskRow(
                                session = session,
                                agents = state.agents,
                                onClick = { store.openSession(session.id) },
                                onLongClick = { store.openSheet(TntSheet.TaskMenu(session.id)) },
                            )
                        }
                    }
                }
            }
        }
    }
}
