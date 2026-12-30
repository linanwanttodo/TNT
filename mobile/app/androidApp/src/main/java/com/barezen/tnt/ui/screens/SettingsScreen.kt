package com.barezen.tnt.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Popup
import androidx.compose.ui.window.PopupProperties
import com.barezen.tnt.R
import com.barezen.tnt.model.AppSettings
import com.barezen.tnt.model.Appearance
import com.barezen.tnt.store.TntDialog
import com.barezen.tnt.store.TntSheet
import com.barezen.tnt.store.TntStore
import com.barezen.tnt.store.ConfirmAction
import com.barezen.tnt.ui.TntIcon
import com.barezen.tnt.ui.components.TntAvatar
import com.barezen.tnt.ui.components.TntButton
import com.barezen.tnt.ui.components.TntButtonStyle
import com.barezen.tnt.ui.components.TntDivider
import com.barezen.tnt.ui.components.TntEmptyState
import com.barezen.tnt.ui.components.TntIconButton
import com.barezen.tnt.ui.components.TntSegmented
import com.barezen.tnt.ui.components.TntSpacer
import com.barezen.tnt.ui.components.TntText
import com.barezen.tnt.ui.components.TntTextButton
import com.barezen.tnt.ui.components.TntToggle
import com.barezen.tnt.ui.components.TntTopBar
import com.barezen.tnt.ui.components.linkClickable
import com.barezen.tnt.ui.theme.TntShapes
import com.barezen.tnt.ui.theme.TntType
import com.barezen.tnt.ui.theme.LocalTntColors

private fun initialsOf(name: String): String {
    val parts = name.trim().split(Regex("\\s+")).filter { it.isNotEmpty() }
    return when {
        parts.isEmpty() -> "A"
        parts.size == 1 -> parts[0].take(1)
        else -> parts[0].take(1) + parts[1].take(1)
    }
}

@Composable
fun SettingsScreen(store: TntStore) {
    val state = store.state
    val colors = LocalTntColors.current
    val uriHandler = LocalUriHandler.current
    val resetPairingsTitle = stringResource(R.string.ij_air_manage_hosts_reset_title)
    val resetPairingsMessage = stringResource(R.string.ij_air_manage_hosts_reset_message)
    val resetPairingsConfirm = stringResource(R.string.ij_air_manage_hosts_reset_confirm)
    val logOutTitle = stringResource(R.string.settings_log_out)
    val logOutMessage = stringResource(R.string.settings_log_out_confirmation)
    val systemLabel = stringResource(R.string.settings_appearance_system)
    val lightLabel = stringResource(R.string.settings_appearance_light)
    val darkLabel = stringResource(R.string.settings_appearance_dark)
    val queueLabel = stringResource(R.string.settings_follow_up_queue)
    val sendNowLabel = stringResource(R.string.settings_follow_up_send_now)
    val inAppLabel = stringResource(R.string.settings_web_links_in_app)
    val logOutCancel = stringResource(R.string.settings_log_out_cancel)
    val enLabel = stringResource(R.string.settings_language_en)
    val zhLabel = stringResource(R.string.settings_language_zh)
    val inBrowserLabel = stringResource(R.string.settings_web_links_in_browser)
    val appearance = state.settings.appearance
    val appearanceLabel = when (appearance) {
        Appearance.System -> systemLabel
        Appearance.Light -> lightLabel
        Appearance.Dark -> darkLabel
    }
    val appearanceIcon = when (appearance) {
        Appearance.System -> "color_mode_sync_with_os"
        Appearance.Light -> "color_mode_light"
        Appearance.Dark -> "color_mode_dark"
    }

    Column(Modifier.fillMaxSize()) {
        Box(Modifier.fillMaxWidth().height(56.dp)) {
            TntIconButton(
                icon = "chevron_left",
                onClick = { store.back() },
                modifier = Modifier.align(Alignment.CenterStart).padding(start = 12.dp),
                size = 48.dp,
                iconSize = 22.dp,
                contentDescription = stringResource(R.string.page_header_back),
            )
            TntText(
                text = stringResource(R.string.settings_title),
                modifier = Modifier.align(Alignment.Center),
                style = TntType.topBarTitle,
                color = colors.textPrimary,
                maxLines = 1,
            )
        }
        Column(
            Modifier
                .weight(1f)
                .fillMaxWidth()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 12.dp)
                .padding(top = 17.dp, bottom = 24.dp),
        ) {
            SettingsRow(
                title = state.settings.signedInAs,
                onClick = { uriHandler.openUri("https://tnt.linanwanttodo.dpdns.org:8443/dashboard.html") },
                modifier = Modifier.heightIn(min = 47.dp),
                textStyle = LocalTntColors.current.let { TntType.body },
            )

            TntSpacer(height = 20.dp)
            SettingsDropdownRow(
                icon = appearanceIcon,
                title = stringResource(R.string.settings_appearance),
                value = appearanceLabel,
                options = listOf(
                    MenuOption("color_mode_sync_with_os", systemLabel),
                    MenuOption("color_mode_light", lightLabel),
                    MenuOption("color_mode_dark", darkLabel),
                ),
                selectedIndex = appearance.ordinal,
                onSelect = { index -> store.setAppearance(Appearance.values()[index]) },
            )
            TntSpacer(height = 2.dp)
            SettingsDropdownRow(
                icon = "web",
                title = stringResource(R.string.settings_language),
                value = if (state.settings.language == "zh") zhLabel else enLabel,
                options = listOf(
                    MenuOption("web", enLabel),
                    MenuOption("web", zhLabel),
                ),
                selectedIndex = if (state.settings.language == "zh") 1 else 0,
                onSelect = { index -> store.updateSettings { it.copy(language = if (index == 1) "zh" else "en") } },
            )
            TntSpacer(height = 2.dp)
            SettingsDropdownRow(
                icon = if (state.settings.followUpQueue) "ai_add_to_queue" else "ai_send",
                title = stringResource(R.string.settings_follow_up),
                value = if (state.settings.followUpQueue) queueLabel else sendNowLabel,
                options = listOf(
                    MenuOption("ai_add_to_queue", queueLabel),
                    MenuOption("ai_send", sendNowLabel),
                ),
                selectedIndex = if (state.settings.followUpQueue) 0 else 1,
                onSelect = { index -> store.updateSettings { it.copy(followUpQueue = index == 0) } },
            )
            TntSpacer(height = 2.dp)
            SettingsRow(
                icon = "collapse",
                title = stringResource(R.string.settings_collapse_work_when_finished),
                subtitle = stringResource(R.string.settings_collapse_work_when_finished_description),
                onClick = { store.updateSettings { it.copy(collapseWorkWhenFinished = !it.collapseWorkWhenFinished) } },
                trailing = {
                    TntToggle(
                        checked = state.settings.collapseWorkWhenFinished,
                        onCheckedChange = { store.updateSettings { s -> s.copy(collapseWorkWhenFinished = it) } },
                    )
                },
            )
            TntSpacer(height = 2.dp)
            SettingsDropdownRow(
                icon = "web",
                title = stringResource(R.string.settings_web_links),
                value = if (state.settings.webLinksInBrowser) inBrowserLabel else inAppLabel,
                options = listOf(
                    MenuOption("web", inAppLabel),
                    MenuOption("open_in_browser", inBrowserLabel),
                ),
                selectedIndex = if (state.settings.webLinksInBrowser) 1 else 0,
                onSelect = { index -> store.updateSettings { it.copy(webLinksInBrowser = index == 1) } },
            )
            TntSpacer(height = 2.dp)
            SettingsRow(
                icon = "notifications",
                title = stringResource(R.string.settings_notifications),
                onClick = { store.openNotificationSettings() },
                trailing = { TntIcon("chevron_right", size = 16.dp, tint = colors.textTertiary) },
            )
            TntSpacer(height = 2.dp)
            SettingsRow(
                icon = "search_text",
                title = stringResource(R.string.settings_soft_wraps),
                onClick = { store.updateSettings { it.copy(softWrap = !it.softWrap) } },
                trailing = {
                    TntToggle(
                        checked = state.settings.softWrap,
                        onCheckedChange = { store.updateSettings { s -> s.copy(softWrap = it) } },
                    )
                },
            )
            TntSpacer(height = 2.dp)
            SettingsRow(
                icon = "source_code",
                title = stringResource(R.string.settings_show_line_numbers),
                onClick = { store.updateSettings { it.copy(showLineNumbers = !it.showLineNumbers) } },
                trailing = {
                    TntToggle(
                        checked = state.settings.showLineNumbers,
                        onCheckedChange = { store.updateSettings { s -> s.copy(showLineNumbers = it) } },
                    )
                },
            )
            TntSpacer(height = 2.dp)
            SettingsDropdownRow(
                icon = "terminal",
                title = stringResource(R.string.settings_terminal_font_size),
                value = stringResource(R.string.settings_terminal_font_size_value, state.settings.terminalFontSize),
                options = listOf(10, 12, 14, 16, 18, 20).map { size ->
                    MenuOption("terminal", stringResource(R.string.settings_terminal_font_size_value, size))
                },
                selectedIndex = listOf(10, 12, 14, 16, 18, 20).indexOf(state.settings.terminalFontSize).coerceAtLeast(0),
                onSelect = { index ->
                    store.updateSettings { it.copy(terminalFontSize = listOf(10, 12, 14, 16, 18, 20)[index]) }
                },
            )
            TntSpacer(height = 2.dp)
            SettingsRow(
                icon = "external_link",
                title = stringResource(R.string.settings_terminal_open_externally),
                subtitle = stringResource(R.string.settings_terminal_open_externally_description),
                onClick = { store.updateSettings { it.copy(openTerminalExternally = !it.openTerminalExternally) } },
                trailing = {
                    TntToggle(
                        checked = state.settings.openTerminalExternally,
                        onCheckedChange = { enabled -> store.updateSettings { it.copy(openTerminalExternally = enabled) } },
                    )
                },
            )
            TntSpacer(height = 2.dp)
            SettingsRow(
                icon = "shield",
                title = stringResource(R.string.settings_encrypted_channel_title),
                subtitle = stringResource(R.string.settings_encrypted_channel_description),
                onClick = { store.setEncryptedChannel(!state.settings.encryptedChannel) },
                trailing = {
                    TntToggle(
                        checked = state.settings.encryptedChannel,
                        onCheckedChange = { enabled -> store.setEncryptedChannel(enabled) },
                    )
                },
            )
            TntSpacer(height = 2.dp)
            SettingsRow(
                icon = "shield",
                title = stringResource(R.string.settings_telemetry_title),
                subtitle = stringResource(R.string.settings_telemetry_description),
                onClick = { store.updateSettings { it.copy(telemetryEnabled = !it.telemetryEnabled) } },
                trailing = {
                    TntToggle(
                        checked = state.settings.telemetryEnabled,
                        onCheckedChange = { enabled -> store.updateSettings { it.copy(telemetryEnabled = enabled) } },
                    )
                },
            )
            TntSpacer(height = 2.dp)
            SettingsRow(
                icon = "cost",
                title = stringResource(R.string.balance_settings_title),
                subtitle = stringResource(R.string.balance_settings_hint),
                onClick = { store.openSheet(TntSheet.BalanceSettings) },
            )
            TntSpacer(height = 2.dp)
            SettingsRow(
                icon = "desktop",
                title = stringResource(R.string.ij_tnt_manage_hosts_title),
                subtitle = stringResource(R.string.settings_hosts_subtitle),
                onClick = { store.openManageHosts() },
            )
            TntSpacer(height = 2.dp)
            SettingsRow(
                icon = "submit_feedback",
                title = stringResource(R.string.feedback_open),
                onClick = { store.openFeedback() },
                trailing = { TntIcon("chevron_right", size = 16.dp, tint = colors.textTertiary) },
            )

            TntSpacer(height = 20.dp)
            SettingsRow(
                icon = "user",
                title = stringResource(R.string.settings_manage_account),
                onClick = { uriHandler.openUri("https://tnt.linanwanttodo.dpdns.org:8443/dashboard.html") },
                trailing = { TntIcon("chevron_right", size = 16.dp, tint = colors.textTertiary) },
            )
            TntSpacer(height = 2.dp)
            SettingsRow(
                icon = "exit",
                title = stringResource(R.string.settings_log_out),
                onClick = {
                    store.openDialog(
                        TntDialog.Confirm(
                            title = logOutTitle,
                            message = logOutMessage,
                            confirmLabel = logOutTitle,
                            cancelLabel = logOutCancel,
                            danger = true,
                            action = ConfirmAction.LogOut,
                        ),
                    )
                },
                trailing = { TntIcon("chevron_right", size = 16.dp, tint = colors.textTertiary) },
            )

            TntText(
                text = stringResource(R.string.settings_app_version, state.settings.appVersion),
                modifier = Modifier.fillMaxWidth().padding(top = 32.dp),
                style = TntType.bodySmall,
                color = colors.textSecondary,
                textAlign = androidx.compose.ui.text.style.TextAlign.Center,
            )
        }
    }
}

private data class MenuOption(val icon: String, val label: String)

@Composable
private fun SettingsCard(content: @Composable () -> Unit) {
    Column(
        Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(12.dp))
            .background(LocalTntColors.current.surface),
    ) {
        content()
    }
}

@Composable
private fun SettingsRow(
    title: String,
    modifier: Modifier = Modifier,
    icon: String? = null,
    subtitle: String? = null,
    onClick: (() -> Unit)? = null,
    trailing: (@Composable () -> Unit)? = null,
    textStyle: androidx.compose.ui.text.TextStyle = TntType.body,
) {
    val colors = LocalTntColors.current
    val base = modifier
        .fillMaxWidth()
        .heightIn(min = 48.dp)
        .clip(RoundedCornerShape(12.dp))
        .background(colors.surface)
    Row(
        modifier = (if (onClick != null) base.linkClickable(onClick = onClick) else base)
            .padding(horizontal = 12.dp, vertical = 11.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (icon != null) {
            TntIcon(icon, size = 24.dp, tint = colors.textPrimary)
            TntSpacer(width = 10.dp)
        } else {
            TntSpacer(width = 0.dp)
        }
        Column(Modifier.weight(1f)) {
            TntText(
                text = title,
                style = textStyle,
                color = colors.textPrimary,
                maxLines = 2,
            )
            if (subtitle != null) {
                TntText(text = subtitle, style = TntType.bodySmall, color = colors.textSecondary, maxLines = 2)
            }
        }
        if (trailing != null) {
            TntSpacer(width = 8.dp)
            trailing()
        }
    }
}

@Composable
private fun SettingsDropdownRow(
    icon: String,
    title: String,
    value: String,
    options: List<MenuOption>,
    selectedIndex: Int,
    onSelect: (Int) -> Unit,
) {
    var expanded by remember { mutableStateOf(false) }
    val colors = LocalTntColors.current
    Box(Modifier.fillMaxWidth()) {
        SettingsRow(
            icon = icon,
            title = title,
            subtitle = value,
            onClick = { expanded = !expanded },
            trailing = {
                TntIcon(
                    name = if (expanded) "chevron_up" else "chevron_down",
                    size = 16.dp,
                    tint = colors.textSecondary,
                )
            },
        )
        if (expanded) {
            Popup(
                popupPositionProvider = remember { AnchoredBelowRightProvider() },
                onDismissRequest = { expanded = false },
                properties = PopupProperties(focusable = true),
            ) {
                Column(
                    Modifier
                        .width(192.dp)
                        .shadow(12.dp, RoundedCornerShape(12.dp))
                        .clip(RoundedCornerShape(12.dp))
                        .background(colors.surface)
                        .border(0.5.dp, colors.divider, RoundedCornerShape(12.dp)),
                ) {
                    options.forEachIndexed { index, option ->
                        Row(
                            Modifier
                                .fillMaxWidth()
                                .height(48.dp)
                                .linkClickable {
                                    onSelect(index)
                                    expanded = false
                                }
                                .padding(horizontal = 16.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            TntIcon(name = option.icon, size = 20.dp, tint = colors.textPrimary)
                            TntSpacer(width = 12.dp)
                            TntText(
                                text = option.label,
                                style = TntType.body,
                                color = colors.textPrimary,
                                modifier = Modifier.weight(1f),
                                maxLines = 1,
                            )
                            if (index == selectedIndex) {
                                TntIcon("checkmark", size = 18.dp, tint = colors.textSecondary)
                            }
                        }
                    }
                }
            }
        }
    }
}

private class AnchoredBelowRightProvider : androidx.compose.ui.window.PopupPositionProvider {
    override fun calculatePosition(
        anchorBounds: androidx.compose.ui.unit.IntRect,
        windowSize: androidx.compose.ui.unit.IntSize,
        layoutDirection: androidx.compose.ui.unit.LayoutDirection,
        popupContentSize: androidx.compose.ui.unit.IntSize,
    ): androidx.compose.ui.unit.IntOffset {
        val margin = 12
        val x = (anchorBounds.right - popupContentSize.width - margin).coerceIn(margin, (windowSize.width - popupContentSize.width - margin).coerceAtLeast(margin))
        val y = (anchorBounds.bottom + margin).coerceIn(margin, (windowSize.height - popupContentSize.height - margin).coerceAtLeast(margin))
        return androidx.compose.ui.unit.IntOffset(x, y)
    }
}

@Composable
fun NotificationSettingsScreen(store: TntStore) {
    val state = store.state
    val colors = LocalTntColors.current
    Column(Modifier.fillMaxSize()) {
        TntTopBar(
            title = stringResource(R.string.notification_settings_title),
            onBack = { store.back() },
            backContentDescription = stringResource(R.string.page_header_back),
        )
        Column(
            Modifier
                .weight(1f)
                .fillMaxWidth()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 16.dp)
                .padding(bottom = 24.dp),
        ) {
            if (!state.notificationPermissionGranted) {
                Column(
                    Modifier
                        .fillMaxWidth()
                        .clip(TntShapes.card)
                        .background(colors.warningSoft)
                        .padding(14.dp),
                ) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        TntIcon("warning", size = 16.dp)
                        TntSpacer(width = 8.dp)
                        TntText(
                            text = stringResource(R.string.notification_settings_disabled_title),
                            style = TntType.bodyMedium,
                            color = colors.textPrimary,
                        )
                    }
                    TntSpacer(height = 4.dp)
                    TntText(
                        text = stringResource(R.string.notification_settings_disabled_text),
                        style = TntType.bodySmall,
                        color = colors.textSecondary,
                    )
                    TntSpacer(height = 10.dp)
                    TntButton(
                        text = stringResource(R.string.notification_settings_enable),
                        onClick = { store.setNotificationPermission(true) },
                        style = TntButtonStyle.Primary,
                        height = 36.dp,
                    )
                }
                TntSpacer(height = 16.dp)
            }
            SettingsCard {
                NotificationRow(
                    title = stringResource(R.string.notification_settings_approval_needed),
                    description = stringResource(R.string.notification_settings_approval_needed_description),
                    checked = state.settings.notifications.approvalNeeded,
                    onChange = { store.toggleNotification("approval") },
                )
                TntDivider()
                NotificationRow(
                    title = stringResource(R.string.notification_settings_input_required),
                    description = stringResource(R.string.notification_settings_input_required_description),
                    checked = state.settings.notifications.inputRequired,
                    onChange = { store.toggleNotification("input") },
                )
                TntDivider()
                NotificationRow(
                    title = stringResource(R.string.notification_settings_agent_finished),
                    description = stringResource(R.string.notification_settings_agent_finished_description),
                    checked = state.settings.notifications.agentFinished,
                    onChange = { store.toggleNotification("finished") },
                )
                TntDivider()
                NotificationRow(
                    title = stringResource(R.string.notification_settings_agent_failed),
                    description = stringResource(R.string.notification_settings_agent_failed_description),
                    checked = state.settings.notifications.agentFailed,
                    onChange = { store.toggleNotification("failed") },
                )
            }
        }
    }
}

@Composable
private fun NotificationRow(title: String, description: String, checked: Boolean, onChange: (Boolean) -> Unit) {
    val colors = LocalTntColors.current
    Row(
        Modifier.fillMaxWidth().linkClickable { onChange(!checked) }.padding(horizontal = 14.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f)) {
            TntText(text = title, style = TntType.bodyMedium, color = colors.textPrimary)
            TntText(text = description, style = TntType.labelSmall, color = colors.textSecondary)
        }
        TntSpacer(width = 12.dp)
        TntToggle(checked = checked, onCheckedChange = onChange)
    }
}

@Composable
fun ManageHostsScreen(store: TntStore) {
    val state = store.state
    val colors = LocalTntColors.current
    val resetTitle = stringResource(R.string.ij_air_manage_hosts_reset_title)
    val resetMessage = stringResource(R.string.ij_air_manage_hosts_reset_message)
    val resetConfirm = stringResource(R.string.ij_air_manage_hosts_reset_confirm)
    Column(Modifier.fillMaxSize()) {
        TntTopBar(
            title = stringResource(R.string.ij_air_manage_hosts_title),
            onBack = { store.back() },
            backContentDescription = stringResource(R.string.page_header_back),
            actions = {
                // 右上角唯一的添加入口
                TntIconButton(
                    icon = "add",
                    onClick = { store.startPairing(null) },
                    size = 40.dp,
                    iconSize = 22.dp,
                    tint = colors.textPrimary,
                    contentDescription = stringResource(R.string.ij_air_manage_hosts_add),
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
            if (state.hosts.isEmpty()) {
                TntEmptyState(
                    icon = "remote_machine_offline",
                    title = stringResource(R.string.ij_air_manage_hosts_empty_title),
                    message = stringResource(R.string.ij_air_manage_hosts_empty_text),
                )
            } else {
                state.hosts.forEach { host ->
                    val forgetTitle = stringResource(R.string.ij_air_manage_hosts_forget_title)
                    val forgetMessage = stringResource(R.string.ij_air_manage_hosts_forget_message, host.ideName)
                    val forgetLabel = stringResource(R.string.ij_air_manage_hosts_forget)
                    Row(
                        Modifier
                            .fillMaxWidth()
                            .padding(top = 8.dp)
                            .clip(TntShapes.card)
                            .background(colors.surface)
                            .padding(12.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Box(
                            Modifier.size(40.dp).clip(RoundedCornerShape(10.dp)).background(colors.surfaceRaised),
                            contentAlignment = Alignment.Center,
                        ) {
                            TntIcon(osIconFor(host.platform), size = 24.dp, tint = colors.textPrimary)
                        }
                        TntSpacer(width = 12.dp)
                        Column(Modifier.weight(1f)) {
                            Row(verticalAlignment = Alignment.CenterVertically) {
                                TntText(text = host.ideName, style = TntType.bodyMedium, color = colors.textPrimary, maxLines = 1)
                                TntSpacer(width = 6.dp)
                                Box(
                                    Modifier.size(8.dp).clip(CircleShape)
                                        .background(if (host.online) colors.success else colors.textTertiary),
                                )
                            }
                            TntText(text = host.machineName, style = TntType.labelSmall, color = colors.textSecondary, maxLines = 1)
                            if (host.projects.isNotEmpty()) {
                                TntText(
                                    text = host.projects.joinToString(", "),
                                    style = TntType.labelSmall,
                                    color = colors.textSecondary,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                        }
                        TntTextButton(
                            text = stringResource(R.string.ij_air_manage_hosts_forget),
                            color = colors.danger,
                            onClick = {
                                store.openDialog(
                                    TntDialog.Confirm(
                                        title = forgetTitle,
                                        message = forgetMessage,
                                        confirmLabel = forgetLabel,
                                        danger = true,
                                        action = ConfirmAction.ForgetHost,
                                        payload = host.id,
                                    ),
                                )
                            },
                        )
                    }
                }
                TntSpacer(height = 16.dp)
                TntButton(
                    text = stringResource(R.string.ij_air_manage_hosts_reset),
                    onClick = {
                        store.openDialog(
                            TntDialog.Confirm(
                                title = resetTitle,
                                message = resetMessage,
                                confirmLabel = resetConfirm,
                                danger = true,
                                action = ConfirmAction.ResetPairings,
                            ),
                        )
                    },
                    style = TntButtonStyle.Secondary,
                    modifier = Modifier.fillMaxWidth(),
                )
            }
        }
    }
}

@Composable
/** 登录/注册引导页：邮箱密码登录或注册，并展示环境切换与协议链接。 */
fun OnboardingScreen(store: TntStore) {
    val state = store.state
    val colors = LocalTntColors.current
    val uriHandler = LocalUriHandler.current
    // 本地表单状态：邮箱、密码与是否为注册模式。
    var email by remember { mutableStateOf("") }
    var password by remember { mutableStateOf("") }
    var registerMode by remember { mutableStateOf(false) }
    // 社交登录的本地化标签与「尚未接入」提示，提前在组合期取好以便点击回调使用。
    val githubLabel = stringResource(R.string.login_social_github)
    val googleLabel = stringResource(R.string.login_social_google)
    val wechatLabel = stringResource(R.string.login_social_wechat)
    val githubUnavailable = stringResource(R.string.login_social_unavailable, githubLabel)
    val googleUnavailable = stringResource(R.string.login_social_unavailable, googleLabel)
    val wechatUnavailable = stringResource(R.string.login_social_unavailable, wechatLabel)
    // 页面布局：右上角环境切换、居中登录表单。
    Box(Modifier.fillMaxSize().background(colors.background)) {
        TntTextButton(
            text = environmentLabel(state.settings.environment),
            onClick = { store.openSheet(TntSheet.EnvironmentPicker(false)) },
            modifier = Modifier.align(Alignment.TopEnd).padding(top = 8.dp, end = 8.dp),
            color = colors.textSecondary,
        )
        // 整页可滚动并避让软键盘，避免 Android 15 边到边下输入法把表单顶出屏幕。
        Column(
            Modifier
                .fillMaxSize()
                .imePadding()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 24.dp, vertical = 24.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.Center,
        ) {
            // 表单容器：输入框与主按钮共用同一宽度，并在宽屏上限制最大宽度。
            Column(
                Modifier.widthIn(max = 360.dp).fillMaxWidth(),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                // 品牌艺术字：高对比度衬线体的大写 TNT 字标。
                TntText(
                    text = "TNT",
                    style = TextStyle(
                        fontFamily = FontFamily.Serif,
                        fontWeight = FontWeight.Black,
                        fontSize = 72.sp,
                        lineHeight = 76.sp,
                        letterSpacing = 6.sp,
                    ),
                    color = colors.textPrimary,
                    textAlign = androidx.compose.ui.text.style.TextAlign.Center,
                )
                TntSpacer(height = 12.dp)
                TntText(
                    text = stringResource(R.string.login_welcome_title),
                    // 与顶部 TNT 字标一致：衬线体、单行显示，不再使用点阵品牌字体。
                    style = TextStyle(
                        fontFamily = FontFamily.Serif,
                        fontWeight = FontWeight.SemiBold,
                        fontSize = 30.sp,
                        lineHeight = 36.sp,
                    ),
                    color = colors.textPrimary,
                    maxLines = 1,
                    softWrap = false,
                    textAlign = androidx.compose.ui.text.style.TextAlign.Center,
                )
                TntSpacer(height = 12.dp)
                TntText(
                    text = stringResource(R.string.login_subtitle),
                    style = TntType.bodySmall.copy(fontSize = 14.sp, lineHeight = 21.sp),
                    color = colors.textSecondary,
                    textAlign = androidx.compose.ui.text.style.TextAlign.Center,
                )
                TntSpacer(height = 28.dp)
                // 邮箱与密码输入框，与主按钮同宽同高。
                AuthField(
                    value = email,
                    onValueChange = { email = it },
                    placeholder = stringResource(R.string.login_email_hint),
                    modifier = Modifier.fillMaxWidth(),
                )
                TntSpacer(height = 12.dp)
                AuthField(
                    value = password,
                    onValueChange = { password = it },
                    placeholder = stringResource(R.string.login_password_hint),
                    password = true,
                    modifier = Modifier.fillMaxWidth(),
                )
                // 认证失败时显示错误信息。
                if (store.authError != null) {
                    TntSpacer(height = 10.dp)
                    TntText(
                        text = store.authError ?: "",
                        style = TntType.labelSmall,
                        color = colors.danger,
                        textAlign = androidx.compose.ui.text.style.TextAlign.Center,
                    )
                }
                TntSpacer(height = 18.dp)
                // 登录/注册主按钮与模式切换链接。
                TntButton(
                    text = if (registerMode) stringResource(R.string.login_register) else stringResource(R.string.login_log_in),
                    onClick = { store.logIn(email, password, registerMode) },
                    style = TntButtonStyle.Primary,
                    modifier = Modifier.fillMaxWidth(),
                    height = 46.dp,
                )
                TntSpacer(height = 8.dp)
                // 登录按钮下方一行：左侧第三方登录圆形按钮，右侧创建账号 / 已有账号切换。
                Row(
                    Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Row(horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) {
                        SocialLoginButton("integrations_github_light", githubLabel) { store.showSnackbar(githubUnavailable) }
                        SocialLoginButton("google_light", googleLabel) { store.showSnackbar(googleUnavailable) }
                        SocialLoginButton("ic_login_wechat", wechatLabel) { store.showSnackbar(wechatUnavailable) }
                    }
                    TntTextButton(
                        text = if (registerMode) stringResource(R.string.login_have_account) else stringResource(R.string.login_create_account),
                        onClick = { registerMode = !registerMode },
                        color = colors.accent,
                    )
                }
                TntSpacer(height = 16.dp)
                // 底部法律条款说明与链接。
                TntText(
                    text = stringResource(
                        R.string.login_legal,
                        stringResource(R.string.login_legal_terms),
                        stringResource(R.string.login_legal_privacy),
                    ),
                    style = TntType.finePrint,
                    color = colors.textTertiary,
                    textAlign = androidx.compose.ui.text.style.TextAlign.Center,
                    maxLines = 4,
                )
                TntSpacer(height = 6.dp)
                Row(horizontalArrangement = Arrangement.Center, verticalAlignment = Alignment.CenterVertically) {
                    TntText(
                        text = stringResource(R.string.login_legal_terms),
                        style = TntType.labelSmall,
                        color = colors.textSecondary,
                        textDecoration = androidx.compose.ui.text.style.TextDecoration.Underline,
                        modifier = Modifier.linkClickable { uriHandler.openUri("https://tnt.linanwanttodo.dpdns.org:8443/terms.html") }.padding(6.dp),
                    )
                    TntText(
                        text = stringResource(R.string.login_legal_privacy),
                        style = TntType.labelSmall,
                        color = colors.textSecondary,
                        textDecoration = androidx.compose.ui.text.style.TextDecoration.Underline,
                        modifier = Modifier.linkClickable { uriHandler.openUri("https://tnt.linanwanttodo.dpdns.org:8443/privacy.html") }.padding(6.dp),
                    )
                }
            }
        }
    }
}


@Composable
/** 认证输入框：支持占位提示与密码掩码。 */
private fun AuthField(
    value: String,
    onValueChange: (String) -> Unit,
    placeholder: String,
    modifier: Modifier = Modifier,
    password: Boolean = false,
) {
    val colors = LocalTntColors.current
    Box(
        modifier = modifier
            .height(46.dp)
            .background(colors.surfaceRaised, RoundedCornerShape(10.dp))
            .border(0.5.dp, colors.inputBorder, RoundedCornerShape(10.dp))
            .padding(horizontal = 14.dp),
        contentAlignment = Alignment.CenterStart,
    ) {
        if (value.isEmpty()) {
            TntText(text = placeholder, style = TntType.body, color = colors.textTertiary)
        }
        BasicTextField(
            value = value,
            onValueChange = onValueChange,
            singleLine = true,
            textStyle = TntType.body.copy(color = colors.textPrimary),
            cursorBrush = SolidColor(colors.accent),
            visualTransformation = if (password) PasswordVisualTransformation() else androidx.compose.ui.text.input.VisualTransformation.None,
            modifier = Modifier.fillMaxWidth(),
        )
    }
}


/** 把环境内部值（Production / Staging / Pre-production）映射为本地化显示文案。 */
@Composable
private fun environmentLabel(value: String): String = when (value) {
    "Production" -> stringResource(R.string.login_environment_production)
    "Staging" -> stringResource(R.string.login_environment_staging)
    "Pre-production" -> stringResource(R.string.login_environment_preproduction)
    else -> value
}

/** 第三方登录圆形按钮：圆形底色 + 品牌图标，点击由调用方处理。 */
@Composable
private fun SocialLoginButton(icon: String, label: String, onClick: () -> Unit) {
    val colors = LocalTntColors.current
    Box(
        Modifier
            .size(44.dp)
            .clip(CircleShape)
            .background(colors.surfaceRaised)
            .border(0.5.dp, colors.inputBorder, CircleShape)
            .linkClickable(onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        TntIcon(icon, size = 22.dp, tint = colors.textPrimary)
    }
}
