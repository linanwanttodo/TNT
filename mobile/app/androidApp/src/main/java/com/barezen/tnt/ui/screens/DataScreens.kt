package com.barezen.tnt.ui.screens

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.barezen.tnt.R
import com.barezen.tnt.ui.components.TntButton
import com.barezen.tnt.ui.components.TntButtonStyle
import com.barezen.tnt.ui.components.TntSpacer
import com.barezen.tnt.ui.components.TntText
import com.barezen.tnt.ui.components.linkClickable
import com.barezen.tnt.ui.theme.TntColors
import com.barezen.tnt.ui.theme.TntType
import com.barezen.tnt.ui.theme.LocalTntColors

/** 时间范围胶囊（24h / 7d / 30d / 90d）。 */
@Composable
internal fun WindowChips(colors: TntColors, windowDays: Int, onChange: (Int) -> Unit) {
    Row(
        Modifier.fillMaxWidth().padding(vertical = 6.dp),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        listOf(1 to "24h", 7 to "7d", 30 to "30d", 90 to "90d").forEach { (days, label) ->
            val selected = windowDays == days
            Box(
                Modifier
                    .height(32.dp)
                    .clip(RoundedCornerShape(50))
                    .background(if (selected) colors.surfaceRaised else colors.surface)
                    .linkClickable { onChange(days) }
                    .padding(horizontal = 14.dp),
                contentAlignment = Alignment.Center,
            ) {
                TntText(text = label, style = TntType.label, color = if (selected) colors.textPrimary else colors.textSecondary)
            }
        }
    }
}

/** 通用卡片容器：统一圆角、底色与内边距。 */
@Composable
private fun DataCard(colors: TntColors, content: @Composable ColumnScope.() -> Unit) {
    Column(
        Modifier
            .fillMaxWidth()
            .padding(vertical = 6.dp)
            .clip(RoundedCornerShape(12.dp))
            .background(colors.surface)
            .padding(16.dp),
        content = content,
    )
}

/** 费用视图：总花费、环比、每日花费折线、按模型与按会话的花费排行。 */
@Composable
internal fun DataCostView(windowDays: Int, onWindow: (Int) -> Unit) {
    val colors = LocalTntColors.current
    val daily = listOf(0.9f, 1.6f, 1.2f, 2.4f, 1.9f, 3.1f, 2.6f, 3.8f, 2.2f, 4.4f, 3.2f, 5.1f, 4.0f, 4.6f)
    val slices = listOf(30.1f, 29.9f, 22.1f, 10.2f, 7.7f)
    val costByModel = listOf(
        Triple("Claude Opus 5.5", 12.4f, "38%"),
        Triple("GPT-6.1 Sol", 9.8f, "30%"),
        Triple("Claude Sonnet 5.5", 5.2f, "16%"),
        Triple("Gemini 4 Pro", 3.1f, "10%"),
        Triple("Other models", 1.9f, "6%"),
    )
    val costBySession = listOf(
        "Fix payment flow bug" to 8.6f,
        "Java EE 课程设计提交历史与版本标签" to 6.4f,
        "Build inbox filter chips" to 4.9f,
        "Greet the user" to 2.8f,
        "Refactor session store" to 1.9f,
    )
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(bottom = 16.dp)) {
        item {
            DataCard(colors) {
                TntText(text = stringResource(R.string.data_total_cost), style = TntType.bodySmall, color = colors.textSecondary)
                TntSpacer(height = 4.dp)
                Row(verticalAlignment = Alignment.Bottom) {
                    TntText(text = "$32.42", style = TntType.heroTitle, color = colors.textPrimary)
                    TntSpacer(width = 8.dp)
                    TntText(text = "▲ 12% " + stringResource(R.string.data_vs_prev), style = TntType.labelSmall, color = Color(0xFF34C759))
                }
                TntSpacer(height = 10.dp)
                TntText(text = stringResource(R.string.data_cost_note), style = TntType.labelSmall, color = colors.textTertiary)
            }
        }
        item { WindowChips(colors, windowDays, onWindow) }
        item {
            DataCard(colors) {
                TntText(text = stringResource(R.string.data_daily_cost), style = TntType.bodySmall, color = colors.textSecondary)
                TntSpacer(height = 10.dp)
                Canvas(Modifier.fillMaxWidth().height(120.dp)) {
                    val values = if (windowDays == 1) daily.takeLast(8) else daily
                    val max = values.maxOrNull() ?: 1f
                    val step = size.width / (values.size - 1).coerceAtLeast(1)
                    val path = Path()
                    values.forEachIndexed { index, v ->
                        val x = index * step
                        val y = size.height - (v / max) * (size.height - 8.dp.toPx()) - 4.dp.toPx()
                        if (index == 0) path.moveTo(x, y) else path.lineTo(x, y)
                    }
                    // 折线下的渐变填充
                    val area = Path().apply {
                        addPath(path)
                        lineTo(size.width, size.height)
                        lineTo(0f, size.height)
                        close()
                    }
                    drawPath(area, Brush.verticalGradient(listOf(colors.accent.copy(alpha = 0.28f), Color.Transparent)))
                    drawPath(path, colors.accent, style = Stroke(width = 2.dp.toPx(), cap = StrokeCap.Round))
                }
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                    TntText(text = if (windowDays == 1) "24h" else "-${windowDays}d", style = TntType.labelSmall, color = colors.textTertiary)
                    TntText(text = stringResource(R.string.data_now), style = TntType.labelSmall, color = colors.textTertiary)
                }
            }
        }
        item {
            DataCard(colors) {
                TntText(text = stringResource(R.string.data_by_model), style = TntType.bodySmall, color = colors.textSecondary)
                TntSpacer(height = 10.dp)
                // 横向堆叠条，展示各模型费用占比
                Row(Modifier.fillMaxWidth().height(10.dp).clip(RoundedCornerShape(5.dp))) {
                    val palette = listOf(colors.accent, Color(0xFF5AC8FA), Color(0xFFAF52DE), Color(0xFFFF9F0A), Color(0xFF8E8E93))
                    slices.forEachIndexed { index, value ->
                        Box(Modifier.weight(value).fillMaxHeight().background(palette[index % palette.size]))
                    }
                }
                TntSpacer(height = 12.dp)
                costByModel.forEach { (name, cost, pct) ->
                    Row(Modifier.fillMaxWidth().padding(vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                        TntText(text = name, style = TntType.body, color = colors.textPrimary, modifier = Modifier.weight(1f))
                        TntText(text = "$${"%.2f".format(cost)}", style = TntType.bodySmall, color = colors.textPrimary)
                        TntSpacer(width = 10.dp)
                        TntText(text = pct, style = TntType.labelSmall, color = colors.textSecondary)
                    }
                }
            }
        }
        item {
            DataCard(colors) {
                TntText(text = stringResource(R.string.data_by_session), style = TntType.bodySmall, color = colors.textSecondary)
                TntSpacer(height = 8.dp)
                val max = costBySession.maxOf { it.second }
                costBySession.forEach { (name, cost) ->
                    Column(Modifier.fillMaxWidth().padding(vertical = 6.dp)) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            TntText(
                                text = name,
                                style = TntType.body,
                                color = colors.textPrimary,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f),
                            )
                            TntText(text = "$${"%.2f".format(cost)}", style = TntType.bodySmall, color = colors.textSecondary)
                        }
                        TntSpacer(height = 6.dp)
                        Box(Modifier.fillMaxWidth().height(6.dp).clip(RoundedCornerShape(3.dp)).background(colors.surfaceRaised)) {
                            Box(Modifier.fillMaxWidth(cost / max).height(6.dp).clip(RoundedCornerShape(3.dp)).background(colors.accent))
                        }
                    }
                }
            }
        }
    }
}

/** Token 视图：输入/输出/缓存堆叠柱、模型占比、Top 会话。 */
@Composable
internal fun DataTokensView(windowDays: Int, onWindow: (Int) -> Unit) {
    val colors = LocalTntColors.current
    val models = listOf(
        Triple("Claude Opus 5.5", 482_000, 68_000),
        Triple("GPT-6.1 Sol", 356_000, 71_000),
        Triple("Claude Sonnet 5.5", 241_000, 49_000),
        Triple("Gemini 4 Pro", 140_000, 32_000),
        Triple("Other models", 65_912, 23_692),
    )
    val total = models.sumOf { it.second + it.third }
    val inputTotal = models.sumOf { it.second }
    val outputTotal = models.sumOf { it.third }
    val cacheTotal = (inputTotal * 0.42).toInt()
    val maxModel = models.maxOf { it.second + it.third }.coerceAtLeast(1)
    val sessions = listOf(
        "Fix payment flow bug" to 267_400,
        "Java EE 课程设计提交历史与版本标签" to 198_300,
        "Build inbox filter chips" to 154_800,
        "Greet the user" to 92_100,
        "Refactor session store" to 61_200,
    )
    val maxSession = sessions.maxOf { it.second }.coerceAtLeast(1)
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(bottom = 16.dp)) {
        item {
            DataCard(colors) {
                TntText(text = stringResource(R.string.data_total_tokens), style = TntType.bodySmall, color = colors.textSecondary)
                TntSpacer(height = 4.dp)
                TntText(text = formatTokens(total), style = TntType.heroTitle, color = colors.textPrimary)
                TntSpacer(height = 12.dp)
                // 输入 / 输出 / 缓存 三段占比条
                Row(Modifier.fillMaxWidth().height(10.dp).clip(RoundedCornerShape(5.dp))) {
                    Box(Modifier.weight(inputTotal.toFloat()).fillMaxHeight().background(colors.accent))
                    Box(Modifier.weight(outputTotal.toFloat()).fillMaxHeight().background(Color(0xFF5AC8FA)))
                    Box(Modifier.weight(cacheTotal.toFloat()).fillMaxHeight().background(Color(0xFF8E8E93)))
                }
                TntSpacer(height = 12.dp)
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                    TokenLegend(colors, colors.accent, stringResource(R.string.data_input_tokens), formatTokens(inputTotal))
                    TokenLegend(colors, Color(0xFF5AC8FA), stringResource(R.string.data_output_tokens), formatTokens(outputTotal))
                    TokenLegend(colors, Color(0xFF8E8E93), stringResource(R.string.data_cache_tokens), formatTokens(cacheTotal))
                }
            }
        }
        item { WindowChips(colors, windowDays, onWindow) }
        item {
            DataCard(colors) {
                TntText(text = stringResource(R.string.data_daily_tokens), style = TntType.bodySmall, color = colors.textSecondary)
                TntSpacer(height = 10.dp)
                Canvas(Modifier.fillMaxWidth().height(140.dp)) {
                    // 堆叠柱：输入（强调色）+ 输出（浅蓝）
                    val bars = if (windowDays == 1) 8 else if (windowDays == 7) 7 else 14
                    val fractions = listOf(0.4f, 0.62f, 0.5f, 0.8f, 0.66f, 0.9f, 0.72f, 0.55f, 0.46f, 0.7f, 0.6f, 0.85f, 0.5f, 1f).takeLast(bars)
                    val gap = 8.dp.toPx()
                    val barWidth = ((size.width - gap * (bars - 1)) / bars).coerceAtLeast(2f)
                    val maxH = size.height - 6.dp.toPx()
                    fractions.forEachIndexed { index, fraction ->
                        val h = (maxH * fraction).coerceAtLeast(4.dp.toPx())
                        val x = index * (barWidth + gap)
                        drawRoundRect(
                            color = colors.accent,
                            topLeft = androidx.compose.ui.geometry.Offset(x, size.height - h),
                            size = androidx.compose.ui.geometry.Size(barWidth, h * 0.68f),
                            cornerRadius = androidx.compose.ui.geometry.CornerRadius(4.dp.toPx(), 4.dp.toPx()),
                        )
                        drawRoundRect(
                            color = Color(0xFF5AC8FA),
                            topLeft = androidx.compose.ui.geometry.Offset(x, size.height - h * 0.32f),
                            size = androidx.compose.ui.geometry.Size(barWidth, h * 0.32f),
                            cornerRadius = androidx.compose.ui.geometry.CornerRadius(4.dp.toPx(), 4.dp.toPx()),
                        )
                    }
                }
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                    TntText(text = if (windowDays == 1) "24h" else "-${windowDays}d", style = TntType.labelSmall, color = colors.textTertiary)
                    TntText(text = stringResource(R.string.data_now), style = TntType.labelSmall, color = colors.textTertiary)
                }
            }
        }
        item {
            DataCard(colors) {
                TntText(text = stringResource(R.string.data_by_model), style = TntType.bodySmall, color = colors.textSecondary)
                TntSpacer(height = 6.dp)
                models.forEach { (name, input, output) ->
                    val value = input + output
                    Column(Modifier.fillMaxWidth().padding(vertical = 7.dp)) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            TntText(text = name, style = TntType.body, color = colors.textPrimary, modifier = Modifier.weight(1f))
                            TntText(text = formatTokens(value), style = TntType.bodySmall, color = colors.textSecondary)
                        }
                        TntSpacer(height = 6.dp)
                        Box(Modifier.fillMaxWidth().height(6.dp).clip(RoundedCornerShape(3.dp)).background(colors.surfaceRaised)) {
                            Box(Modifier.fillMaxWidth(value.toFloat() / maxModel).height(6.dp).clip(RoundedCornerShape(3.dp)).background(colors.accent))
                        }
                    }
                }
            }
        }
        item {
            DataCard(colors) {
                TntText(text = stringResource(R.string.data_by_session), style = TntType.bodySmall, color = colors.textSecondary)
                TntSpacer(height = 6.dp)
                sessions.forEach { (name, tokens) ->
                    Column(Modifier.fillMaxWidth().padding(vertical = 7.dp)) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            TntText(
                                text = name,
                                style = TntType.body,
                                color = colors.textPrimary,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f),
                            )
                            TntText(text = formatTokens(tokens), style = TntType.bodySmall, color = colors.textSecondary)
                        }
                        TntSpacer(height = 6.dp)
                        Box(Modifier.fillMaxWidth().height(6.dp).clip(RoundedCornerShape(3.dp)).background(colors.surfaceRaised)) {
                            Box(Modifier.fillMaxWidth(tokens.toFloat() / maxSession).height(6.dp).clip(RoundedCornerShape(3.dp)).background(colors.accent))
                        }
                    }
                }
            }
        }
    }
}

/** 图例：颜色点 + 名称 + 数值。 */
@Composable
private fun TokenLegend(colors: TntColors, dot: Color, label: String, value: String) {
    Column {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Box(Modifier.size(8.dp).clip(CircleShape).background(dot))
            TntSpacer(width = 6.dp)
            TntText(text = label, style = TntType.labelSmall, color = colors.textSecondary)
        }
        TntSpacer(height = 2.dp)
        TntText(text = value, style = TntType.bodySmall, color = colors.textPrimary)
    }
}

/** 余额视图：列出已配置厂商的余额，未配置时提示去设置里添加。 */
@Composable
internal fun DataBalanceView(store: com.barezen.tnt.store.TntStore) {
    val colors = LocalTntColors.current
    val state = store.state
    val configured = state.balances
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(bottom = 16.dp)) {
        if (configured.isEmpty()) {
            item {
                DataCard(colors) {
                    TntText(text = stringResource(R.string.balance_empty_title), style = TntType.bodyMedium, color = colors.textPrimary)
                    TntSpacer(height = 6.dp)
                    TntText(text = stringResource(R.string.balance_empty_body), style = TntType.bodySmall, color = colors.textSecondary)
                    TntSpacer(height = 14.dp)
                    TntButton(
                        text = stringResource(R.string.balance_go_settings),
                        onClick = { store.openSheet(com.barezen.tnt.store.TntSheet.BalanceSettings) },
                        style = TntButtonStyle.Primary,
                        modifier = Modifier.fillMaxWidth(),
                        height = 44.dp,
                    )
                }
            }
        } else {
            item {
                DataCard(colors) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        TntText(text = stringResource(R.string.data_view_limits), style = TntType.bodyMedium, color = colors.textPrimary, modifier = Modifier.weight(1f))
                        TntButton(
                            text = stringResource(R.string.balance_refresh),
                            onClick = { store.refreshBalances() },
                            style = TntButtonStyle.Secondary,
                            height = 34.dp,
                        )
                    }
                }
            }
            items(configured.size, key = { "balance-${configured[it].provider}" }) { index ->
                val account = configured[index]
                val provider = com.barezen.tnt.protocol.BalanceProvider.of(account.provider)
                DataCard(colors) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        TntText(text = provider.label, style = TntType.bodyMedium, color = colors.textPrimary, modifier = Modifier.weight(1f))
                        TntText(
                            text = state.balanceResults[account.provider] ?: "…",
                            style = TntType.body,
                            color = colors.textPrimary,
                        )
                    }
                    TntSpacer(height = 6.dp)
                    TntText(text = provider.hint, style = TntType.finePrint, color = colors.textTertiary)
                }
            }
            item {
                DataCard(colors) {
                    TntButton(
                        text = stringResource(R.string.balance_settings_title),
                        onClick = { store.openSheet(com.barezen.tnt.store.TntSheet.BalanceSettings) },
                        style = TntButtonStyle.Secondary,
                        modifier = Modifier.fillMaxWidth(),
                        height = 44.dp,
                    )
                }
            }
        }
    }
}
