package com.barezen.tnt.ui.screens

// 数据板块的 SSH 监控：本地主机卡片列表与详情页，所有采集在手机端直接连 SSH 完成。

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.barezen.tnt.R
import com.barezen.tnt.ssh.SshHost
import com.barezen.tnt.ssh.SshHostData
import com.barezen.tnt.ssh.SshMetrics
import com.barezen.tnt.ssh.SshSample
import com.barezen.tnt.store.TntStore
import com.barezen.tnt.ui.components.TntButton
import com.barezen.tnt.ui.components.TntButtonStyle
import com.barezen.tnt.ui.components.TntChip
import com.barezen.tnt.ui.components.TntEmptyState
import com.barezen.tnt.ui.components.TntSpacer
import com.barezen.tnt.ui.components.TntText
import com.barezen.tnt.ui.components.TntTopBar
import com.barezen.tnt.ui.components.linkClickable
import com.barezen.tnt.ui.components.relativeTime
import com.barezen.tnt.ui.theme.LocalTntColors
import com.barezen.tnt.ui.theme.TntType
import kotlinx.coroutines.delay

/** 数据 → SSH 面板：主机卡片列表入口。 */
@Composable
internal fun DataSshView(store: TntStore) {
    val colors = LocalTntColors.current
    val state = store.state
    var adding by remember { mutableStateOf(false) }
    LaunchedEffect(state.sshHosts.size) {
        if (state.sshHosts.isNotEmpty()) {
            while (true) {
                store.refreshAllSshHosts()
                delay(SSH_REFRESH_INTERVAL_MS)
            }
        }
    }
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(bottom = 16.dp)) {
        item {
            SshCard {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Column(Modifier.weight(1f)) {
                        TntText(text = stringResource(R.string.ssh_title), style = TntType.bodyMedium, color = colors.textPrimary)
                        TntSpacer(height = 2.dp)
                        TntText(text = stringResource(R.string.ssh_local_only_hint), style = TntType.labelSmall, color = colors.textSecondary)
                    }
                }
                TntSpacer(height = 12.dp)
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    TntButton(
                        text = stringResource(R.string.ssh_add_host),
                        onClick = { adding = !adding },
                        style = TntButtonStyle.Primary,
                        height = 38.dp,
                        modifier = Modifier.weight(1f),
                    )
                    TntButton(
                        text = stringResource(R.string.ssh_refresh_all),
                        onClick = { store.refreshAllSshHosts() },
                        style = TntButtonStyle.Secondary,
                        height = 38.dp,
                        modifier = Modifier.weight(1f),
                    )
                }
                if (adding) {
                    TntSpacer(height = 12.dp)
                    SshAddForm(
                        onCancel = { adding = false },
                        onSave = { name, host, port, user, authType, secret ->
                            store.addSshHost(name, host, port, user, authType, secret)
                            adding = false
                        },
                    )
                }
            }
        }
        if (state.sshHosts.isEmpty()) {
            item {
                TntEmptyState(
                    icon = "manage_remotes",
                    title = stringResource(R.string.ssh_empty_title),
                    message = stringResource(R.string.ssh_empty_body),
                )
            }
        } else {
            items(state.sshHosts, key = { it.id }) { host ->
                val data = state.sshData[host.id] ?: SshHostData()
                val history = state.sshHistory[host.id].orEmpty()
                SshHostCard(host, data, history) { store.openSshHost(host.id) }
            }
        }
    }
}

/** SSH 主机监控详情页。 */
@Composable
fun SshHostDetailScreen(store: TntStore, hostId: String) {
    val colors = LocalTntColors.current
    val host = store.state.sshHosts.firstOrNull { it.id == hostId }
    val data = store.state.sshData[hostId] ?: SshHostData()
    val history = store.state.sshHistory[hostId].orEmpty()
    var confirmingDelete by remember { mutableStateOf(false) }
    LaunchedEffect(hostId) {
        while (true) {
            store.refreshSshHost(hostId)
            delay(SSH_REFRESH_INTERVAL_MS)
        }
    }
    Column(Modifier.fillMaxSize()) {
        TntTopBar(
            title = host?.name ?: stringResource(R.string.data_view_ssh),
            subtitle = host?.let { "${it.username}@${it.host}:${it.port}" },
            onBack = { store.back() },
            backContentDescription = stringResource(R.string.page_header_back),
            actions = {
                TntButton(
                    text = stringResource(R.string.ssh_refresh),
                    onClick = { store.refreshSshHost(hostId) },
                    style = TntButtonStyle.Secondary,
                    height = 34.dp,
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
            if (host == null) {
                TntEmptyState(
                    icon = "error_outline",
                    title = stringResource(R.string.ssh_host_missing_title),
                    message = stringResource(R.string.ssh_host_missing_body),
                )
                return@Column
            }
            SshStatusRow(data)
            TntSpacer(height = 8.dp)
            val metrics = data.metrics
            if (metrics != null) {
                SshCard {
                    if (history.isNotEmpty()) {
                        TntText(
                            text = stringResource(R.string.ssh_history_window, history.size),
                            style = TntType.labelSmall,
                            color = colors.textSecondary,
                        )
                        TntSpacer(height = 8.dp)
                    }
                    SshMetricBar(stringResource(R.string.ssh_cpu), metrics.cpuPercent.fmtPercent(), metrics.cpuPercent / 100f, cpuColor(metrics.cpuPercent))
                    SshTrend(history.map { it.cpu }, 100f, listOf(cpuColor(metrics.cpuPercent)))
                    TntSpacer(height = 10.dp)
                    SshMetricBar(
                        stringResource(R.string.ssh_memory),
                        "${formatBytes(metrics.memUsedKb * 1024)} / ${formatBytes(metrics.memTotalKb * 1024)}",
                        ratio(metrics.memUsedKb, metrics.memTotalKb),
                        colors.accent,
                    )
                    SshTrend(history.map { it.mem }, 100f, listOf(colors.accent))
                    TntSpacer(height = 10.dp)
                    SshMetricBar(
                        stringResource(R.string.ssh_disk),
                        "${formatBytes(metrics.diskUsedKb * 1024)} / ${formatBytes(metrics.diskTotalKb * 1024)}",
                        ratio(metrics.diskUsedKb, metrics.diskTotalKb),
                        colors.warning,
                    )
                    SshTrend(history.map { it.disk }, 100f, listOf(colors.warning))
                }
                SshCard {
                    SshInfoRow(stringResource(R.string.ssh_load), "%.2f  %.2f  %.2f".format(metrics.load1, metrics.load5, metrics.load15))
                    SshInfoRow(stringResource(R.string.ssh_uptime), formatUptime(metrics.uptimeSecs))
                    SshInfoRow(
                        stringResource(R.string.ssh_network),
                        "↓ ${formatRate(data.rxRate)}   ↑ ${formatRate(data.txRate)}",
                    )
                    val rxSeries = history.map { it.rx.toFloat() }
                    val txSeries = history.map { it.tx.toFloat() }
                    SshTrend(
                        rxSeries,
                        maxOf(rxSeries.maxOrNull() ?: 0f, txSeries.maxOrNull() ?: 0f, 1024f),
                        listOf(colors.accent, colors.warning),
                        second = txSeries,
                    )
                    SshInfoRow(stringResource(R.string.ssh_total_traffic), "↓ ${formatBytes(metrics.netRxBytes)}   ↑ ${formatBytes(metrics.netTxBytes)}")
                    if (metrics.os.isNotBlank()) {
                        SshInfoRow(stringResource(R.string.ssh_system), metrics.os)
                    }
                    SshInfoRow(stringResource(R.string.ssh_sampled_at), relativeTime(data.sampledAt))
                }
            } else if (!data.loading && data.error == null) {
                SshCard {
                    TntText(text = stringResource(R.string.ssh_no_metrics), style = TntType.bodySmall, color = colors.textSecondary)
                }
            }
            TntSpacer(height = 12.dp)
            if (confirmingDelete) {
                SshCard {
                    TntText(
                        text = stringResource(R.string.ssh_delete_confirm, host.name),
                        style = TntType.bodySmall,
                        color = colors.textPrimary,
                    )
                    TntSpacer(height = 10.dp)
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        TntButton(
                            text = stringResource(R.string.ssh_delete_host),
                            onClick = { store.deleteSshHost(hostId) },
                            style = TntButtonStyle.Danger,
                            height = 38.dp,
                            modifier = Modifier.weight(1f),
                        )
                        TntButton(
                            text = stringResource(R.string.ssh_cancel),
                            onClick = { confirmingDelete = false },
                            style = TntButtonStyle.Secondary,
                            height = 38.dp,
                            modifier = Modifier.weight(1f),
                        )
                    }
                }
            } else {
                TntButton(
                    text = stringResource(R.string.ssh_delete_host),
                    onClick = { confirmingDelete = true },
                    style = TntButtonStyle.Ghost,
                    height = 38.dp,
                    modifier = Modifier.fillMaxWidth(),
                )
            }
        }
    }
}

@Composable
private fun SshHostCard(host: SshHost, data: SshHostData, history: List<SshSample>, onClick: () -> Unit) {
    val colors = LocalTntColors.current
    val metrics = data.metrics
    SshCard(Modifier.linkClickable { onClick() }) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Box(
                Modifier
                    .size(9.dp)
                    .clip(CircleShape)
                    .background(
                        when {
                            data.error != null -> colors.danger
                            metrics != null -> colors.success
                            else -> colors.textTertiary
                        },
                    ),
            )
            TntSpacer(width = 8.dp)
            Column(Modifier.weight(1f)) {
                TntText(
                    text = host.name,
                    style = TntType.bodyMedium,
                    color = colors.textPrimary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                TntText(
                    text = "${host.username}@${host.host}:${host.port}",
                    style = TntType.labelSmall,
                    color = colors.textSecondary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            if (data.loading) {
                TntText(text = stringResource(R.string.ssh_loading), style = TntType.labelSmall, color = colors.textSecondary)
            }
        }
        data.error?.let { err ->
            TntSpacer(height = 8.dp)
            TntText(
                text = err,
                style = TntType.labelSmall,
                color = colors.danger,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
        }
        if (metrics != null) {
            TntSpacer(height = 12.dp)
            SshMetricBar(stringResource(R.string.ssh_cpu), metrics.cpuPercent.fmtPercent(), metrics.cpuPercent / 100f, cpuColor(metrics.cpuPercent))
            TntSpacer(height = 8.dp)
            SshMetricBar(
                stringResource(R.string.ssh_memory),
                ratio(metrics.memUsedKb, metrics.memTotalKb).fmtPercent(),
                ratio(metrics.memUsedKb, metrics.memTotalKb),
                colors.accent,
            )
            TntSpacer(height = 8.dp)
            SshMetricBar(
                stringResource(R.string.ssh_disk),
                ratio(metrics.diskUsedKb, metrics.diskTotalKb).fmtPercent(),
                ratio(metrics.diskUsedKb, metrics.diskTotalKb),
                colors.warning,
            )
            TntSpacer(height = 10.dp)
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                TntText(
                    text = stringResource(R.string.ssh_load) + " %.2f".format(metrics.load1),
                    style = TntType.labelSmall,
                    color = colors.textSecondary,
                )
                TntText(text = formatUptime(metrics.uptimeSecs), style = TntType.labelSmall, color = colors.textSecondary)
            }
            TntSpacer(height = 4.dp)
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                TntText(text = "↓ ${formatRate(data.rxRate)}", style = TntType.labelSmall, color = colors.textSecondary)
                TntText(text = "↑ ${formatRate(data.txRate)}", style = TntType.labelSmall, color = colors.textSecondary)
            }
            if (history.size >= 2) {
                TntSpacer(height = 6.dp)
                SshSparkline(
                    series = listOf(history.map { it.cpu }),
                    maxValue = 100f,
                    colors = listOf(cpuColor(metrics.cpuPercent)),
                    modifier = Modifier.fillMaxWidth().height(28.dp),
                )
            }
        }
    }
}

@Composable
private fun SshStatusRow(data: SshHostData) {
    val colors = LocalTntColors.current
    Row(verticalAlignment = Alignment.CenterVertically) {
        Box(
            Modifier
                .size(9.dp)
                .clip(CircleShape)
                .background(
                    when {
                        data.error != null -> colors.danger
                        data.metrics != null -> colors.success
                        else -> colors.textTertiary
                    },
                ),
        )
        TntSpacer(width = 8.dp)
        TntText(
            text = when {
                data.loading -> stringResource(R.string.ssh_loading)
                data.error != null -> data.error
                data.metrics != null -> stringResource(R.string.ssh_online)
                else -> stringResource(R.string.ssh_offline)
            },
            style = TntType.labelSmall,
            color = if (data.error != null) colors.danger else colors.textSecondary,
            maxLines = 2,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

@Composable
private fun SshAddForm(
    onCancel: () -> Unit,
    onSave: (name: String, host: String, port: Int, user: String, authType: String, secret: String) -> Unit,
) {
    val colors = LocalTntColors.current
    var name by remember { mutableStateOf("") }
    var host by remember { mutableStateOf("") }
    var port by remember { mutableStateOf("22") }
    var user by remember { mutableStateOf("root") }
    var authType by remember { mutableStateOf("password") }
    var secret by remember { mutableStateOf("") }
    var error by remember { mutableStateOf<String?>(null) }
    val portInvalid = stringResource(R.string.ssh_port_invalid)
    val hostRequired = stringResource(R.string.ssh_host_required)
    val secretRequired = stringResource(R.string.ssh_secret_required)
    Column(Modifier.fillMaxWidth()) {
        SshField(name, { name = it }, stringResource(R.string.ssh_host_name))
        TntSpacer(height = 8.dp)
        SshField(host, { host = it }, stringResource(R.string.ssh_host_address))
        TntSpacer(height = 8.dp)
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            SshField(port, { port = it.filter(Char::isDigit) }, stringResource(R.string.ssh_port), Modifier.weight(1f))
            SshField(user, { user = it }, stringResource(R.string.ssh_username), Modifier.weight(2f))
        }
        TntSpacer(height = 8.dp)
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            TntChip(
                text = stringResource(R.string.ssh_auth_password),
                selected = authType == "password",
                onClick = { authType = "password" },
            )
            TntChip(
                text = stringResource(R.string.ssh_auth_key),
                selected = authType == "key",
                onClick = { authType = "key" },
            )
        }
        TntSpacer(height = 8.dp)
        SshField(
            value = secret,
            onValueChange = { secret = it },
            placeholder = if (authType == "key") stringResource(R.string.ssh_private_key) else stringResource(R.string.ssh_password),
            singleLine = authType == "key",
            minHeight = if (authType == "key") 88.dp else 46.dp,
        )
        error?.let {
            TntSpacer(height = 8.dp)
            TntText(text = it, style = TntType.labelSmall, color = colors.danger)
        }
        TntSpacer(height = 10.dp)
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            TntButton(
                text = stringResource(R.string.ssh_save),
                onClick = {
                    val parsedPort = port.toIntOrNull()
                    when {
                        host.isBlank() || user.isBlank() -> error = hostRequired
                        parsedPort == null || parsedPort !in 1..65535 -> error = portInvalid
                        secret.isBlank() -> error = secretRequired
                        else -> {
                            error = null
                            onSave(name, host, parsedPort ?: 22, user, authType, secret)
                        }
                    }
                },
                style = TntButtonStyle.Primary,
                height = 38.dp,
                modifier = Modifier.weight(1f),
            )
            TntButton(
                text = stringResource(R.string.ssh_cancel),
                onClick = onCancel,
                style = TntButtonStyle.Secondary,
                height = 38.dp,
                modifier = Modifier.weight(1f),
            )
        }
    }
}

@Composable
private fun SshField(
    value: String,
    onValueChange: (String) -> Unit,
    placeholder: String,
    modifier: Modifier = Modifier,
    singleLine: Boolean = true,
    minHeight: androidx.compose.ui.unit.Dp = 46.dp,
) {
    val colors = LocalTntColors.current
    Box(
        modifier = modifier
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
            keyboardOptions = androidx.compose.foundation.text.KeyboardOptions(keyboardType = if (singleLine) KeyboardType.Text else KeyboardType.Ascii),
            modifier = Modifier.fillMaxWidth(),
        )
    }
}

@Composable
private fun SshCard(modifier: Modifier = Modifier, content: @Composable () -> Unit) {
    val colors = LocalTntColors.current
    Column(
        modifier
            .fillMaxWidth()
            .padding(vertical = 6.dp)
            .clip(RoundedCornerShape(12.dp))
            .background(colors.surface)
            .padding(16.dp),
    ) {
        content()
    }
}

@Composable
private fun SshMetricBar(label: String, valueText: String, fraction: Float, color: Color) {
    val colors = LocalTntColors.current
    Column(Modifier.fillMaxWidth()) {
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            TntText(text = label, style = TntType.labelSmall, color = colors.textSecondary)
            TntSpacer(width = 8.dp)
            TntText(
                text = valueText,
                style = TntType.labelSmall,
                color = colors.textPrimary,
                modifier = Modifier.weight(1f),
                textAlign = androidx.compose.ui.text.style.TextAlign.End,
            )
        }
        TntSpacer(height = 4.dp)
        Box(
            Modifier
                .fillMaxWidth()
                .height(6.dp)
                .clip(RoundedCornerShape(3.dp))
                .background(colors.surfaceRaised),
        ) {
            Box(
                Modifier
                    .fillMaxWidth(fraction.coerceIn(0f, 1f))
                    .height(6.dp)
                    .clip(RoundedCornerShape(3.dp))
                    .background(color),
            )
        }
    }
}

@Composable
private fun SshInfoRow(label: String, value: String) {
    val colors = LocalTntColors.current
    Row(Modifier.fillMaxWidth().padding(vertical = 5.dp), verticalAlignment = Alignment.CenterVertically) {
        TntText(text = label, style = TntType.labelSmall, color = colors.textSecondary, modifier = Modifier.width(96.dp))
        TntText(text = value, style = TntType.bodySmall, color = colors.textPrimary, modifier = Modifier.weight(1f))
    }
}

/** 详情页单指标趋势图：历史不足两条时显示「采样中…」。 */
@Composable
private fun SshTrend(
    values: List<Float>,
    maxValue: Float,
    colors: List<Color>,
    second: List<Float>? = null,
) {
    val muted = LocalTntColors.current.textTertiary
    if (values.size < 2) {
        TntText(
            text = stringResource(R.string.ssh_sampling),
            style = TntType.labelSmall,
            color = muted,
            modifier = Modifier.padding(top = 6.dp),
        )
        return
    }
    val series = if (second != null) listOf(values, second) else listOf(values)
    SshSparkline(
        series = series,
        maxValue = maxValue,
        colors = colors,
        modifier = Modifier
            .fillMaxWidth()
            .height(52.dp)
            .padding(top = 6.dp),
    )
}

/** 画多组平滑折线与渐变面积，纵轴按 0..maxValue 归一。 */
@Composable
private fun SshSparkline(
    series: List<List<Float>>,
    maxValue: Float,
    colors: List<Color>,
    modifier: Modifier = Modifier,
) {
    Canvas(modifier) {
        val safeMax = maxValue.coerceAtLeast(1f)
        val usable = size.height - 6.dp.toPx()
        series.forEachIndexed { index, values ->
            if (values.isEmpty()) return@forEachIndexed
            val color = colors.getOrElse(index) { colors.last() }
            val step = if (values.size > 1) size.width / (values.size - 1) else 0f
            fun point(i: Int): Offset {
                val x = if (values.size > 1) i * step else size.width / 2f
                val y = 3.dp.toPx() + usable * (1f - (values[i] / safeMax).coerceIn(0f, 1f))
                return Offset(x, y)
            }
            if (values.size == 1) {
                drawCircle(color, radius = 3.dp.toPx(), center = point(0))
                return@forEachIndexed
            }
            val line = Path().apply {
                val first = point(0)
                moveTo(first.x, first.y)
                for (i in 1 until values.size) {
                    val prev = point(i - 1)
                    val cur = point(i)
                    val midX = (prev.x + cur.x) / 2f
                    cubicTo(midX, prev.y, midX, cur.y, cur.x, cur.y)
                }
            }
            val area = Path().apply {
                addPath(line)
                lineTo(size.width, size.height)
                lineTo(0f, size.height)
                close()
            }
            drawPath(
                area,
                Brush.verticalGradient(
                    listOf(color.copy(alpha = 0.30f), color.copy(alpha = 0.02f)),
                    startY = 0f,
                    endY = size.height,
                ),
            )
            drawPath(
                line,
                color,
                style = Stroke(width = 2.dp.toPx(), cap = StrokeCap.Round, join = StrokeJoin.Round),
            )
            drawCircle(color, radius = 2.5.dp.toPx(), center = point(values.lastIndex))
        }
    }
}

private const val SSH_REFRESH_INTERVAL_MS = 30_000L

@Composable
private fun cpuColor(percent: Float): Color {
    val colors = LocalTntColors.current
    return when {
        percent >= 85f -> colors.danger
        percent >= 60f -> colors.warning
        else -> colors.success
    }
}

private fun ratio(used: Long, total: Long): Float = if (total > 0) used.toFloat() / total else 0f

private fun Float.fmtPercent(): String = "%.0f%%".format(this * 100f)

private fun formatBytes(bytes: Long): String {
    if (bytes < 1024) return "$bytes B"
    val units = listOf("KB", "MB", "GB", "TB")
    var value = bytes.toDouble()
    var index = -1
    while (value >= 1024 && index < units.lastIndex) {
        value /= 1024.0
        index++
    }
    return if (value >= 100) "%.0f %s".format(value, units[index.coerceAtLeast(0)])
    else "%.1f %s".format(value, units[index.coerceAtLeast(0)])
}

private fun formatRate(bytesPerSec: Long): String = formatBytes(bytesPerSec) + "/s"

private fun formatUptime(seconds: Long): String {
    if (seconds <= 0) return "—"
    val days = seconds / 86400
    val hours = (seconds % 86400) / 3600
    val minutes = (seconds % 3600) / 60
    return when {
        days > 0 -> "${days}d ${hours}h"
        hours > 0 -> "${hours}h ${minutes}m"
        else -> "${minutes}m"
    }
}
