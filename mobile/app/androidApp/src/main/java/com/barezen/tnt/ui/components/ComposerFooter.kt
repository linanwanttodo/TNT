package com.barezen.tnt.ui.components

// 主页输入区底栏：模型芯片、机器芯片与令牌圆环，对应桌面输入区下方的信息栏。

import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import java.util.Locale
import com.barezen.tnt.ui.TntIcon
import com.barezen.tnt.ui.theme.TntType
import com.barezen.tnt.ui.theme.LocalTntColors

/** 将令牌数格式化为底栏样式（如 240.9M tokens）。 */
fun formatComposerTokens(tokens: Long): String {
    val short = when {
        tokens >= 1_000_000L -> String.format(Locale.US, "%.1fM", tokens / 1_000_000.0)
        tokens >= 1_000L -> String.format(Locale.US, "%.1fK", tokens / 1_000.0)
        else -> tokens.toString()
    }
    return "$short tokens"
}

/** 让底栏芯片在按下时轻微缩放，提供触感反馈。 */
@Composable
private fun Modifier.composerPressable(onClick: () -> Unit): Modifier {
    val interaction = remember { MutableInteractionSource() }
    val pressed by interaction.collectIsPressedAsState()
    val scale by animateFloatAsState(
        targetValue = if (pressed) 0.96f else 1f,
        animationSpec = tween(durationMillis = 90),
        label = "composerChipScale",
    )
    return this
        .graphicsLayer {
            scaleX = scale
            scaleY = scale
        }
        .clickable(interactionSource = interaction, indication = modifierRipple(), onClick = onClick)
}

@Composable
/** 模型芯片：透明底、智能体图标、模型名与下拉箭头。 */
fun ComposerModelChip(
    agentIcon: String,
    label: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = LocalTntColors.current
    Row(
        modifier = modifier
            .height(32.dp)
            .clip(RoundedCornerShape(8.dp))
            .composerPressable(onClick = onClick)
            .padding(horizontal = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        TntIcon(name = agentIcon, size = 16.dp, tint = colors.textPrimary)
        TntSpacer(width = 6.dp)
        TntText(
            text = label,
            style = TntType.label,
            color = colors.textPrimary,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f, fill = false),
        )
        TntSpacer(width = 4.dp)
        TntIcon(name = "chevron_down", size = 12.dp, tint = colors.textTertiary)
    }
}

@Composable
/** 机器芯片：系统图标 + 主机名 + 在线圆点 + 下拉箭头。 */
fun ComposerMachineChip(
    hostName: String,
    osIcon: String,
    online: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = LocalTntColors.current
    Row(
        modifier = modifier
            .height(32.dp)
            .clip(RoundedCornerShape(8.dp))
            .composerPressable(onClick = onClick)
            .padding(horizontal = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        TntIcon(name = osIcon, size = 14.dp, tint = colors.textSecondary)
        TntSpacer(width = 5.dp)
        TntText(
            text = hostName,
            style = TntType.labelSmall,
            color = colors.textSecondary,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.widthIn(max = 96.dp),
        )
        TntSpacer(width = 4.dp)
        Box(Modifier.size(6.dp).clip(CircleShape).background(if (online) colors.success else colors.textTertiary))
        TntSpacer(width = 3.dp)
        TntIcon(name = "chevron_down", size = 12.dp, tint = colors.textTertiary)
    }
}

@Composable
/** 令牌圆环：小号环形进度 + “X tokens”文案。 */
fun ComposerTokenRing(
    tokens: Long,
    percent: Int,
    onClick: (() -> Unit)? = null,
    modifier: Modifier = Modifier,
) {
    val colors = LocalTntColors.current
    val ringColor = if (percent >= 80) colors.warning else colors.textSecondary
    val used = (percent / 100f).coerceIn(0f, 1f)
    var ringModifier = modifier.height(32.dp).clip(RoundedCornerShape(8.dp))
    if (onClick != null) {
        ringModifier = ringModifier.composerPressable(onClick = onClick)
    }
    Row(
        modifier = ringModifier.padding(horizontal = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        // 轨道圆环与按百分比绘制的进度弧。
        Canvas(Modifier.size(12.dp)) {
            val stroke = 1.6.dp.toPx()
            val inset = stroke / 2f
            val arcSize = Size(size.width - stroke, size.height - stroke)
            drawArc(
                color = colors.surfaceRaised,
                startAngle = -90f,
                sweepAngle = 360f,
                useCenter = false,
                topLeft = Offset(inset, inset),
                size = arcSize,
                style = Stroke(width = stroke),
            )
            drawArc(
                color = ringColor,
                startAngle = -90f,
                sweepAngle = 360f * used,
                useCenter = false,
                topLeft = Offset(inset, inset),
                size = arcSize,
                style = Stroke(width = stroke, cap = StrokeCap.Round),
            )
        }
        TntSpacer(width = 6.dp)
        TntText(
            text = formatComposerTokens(tokens),
            style = TntType.labelSmall,
            color = colors.textSecondary,
            maxLines = 1,
        )
    }
}

@Composable
/** 输入区底栏：左侧模型芯片，右侧机器芯片与令牌圆环。 */
fun ComposerFooter(
    hostName: String,
    hostIcon: String,
    online: Boolean,
    tokens: Long,
    percent: Int,
    onMachineClick: () -> Unit,
    onTokensClick: (() -> Unit)? = null,
    modifier: Modifier = Modifier,
    agentIcon: String? = null,
    modelLabel: String? = null,
    onModelClick: (() -> Unit)? = null,
) {
    Row(
        modifier = modifier.fillMaxWidth().height(36.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        // 模型芯片占据左侧剩余宽度，超长时用省略号截断；无模型时用空白占位推右侧靠右。
        if (agentIcon != null && !modelLabel.isNullOrBlank() && onModelClick != null) {
            ComposerModelChip(
                agentIcon = agentIcon,
                label = modelLabel,
                onClick = onModelClick,
                modifier = Modifier.weight(1f),
            )
            TntSpacer(width = 6.dp)
        } else {
            Box(Modifier.weight(1f))
        }
        // 机器芯片与令牌圆环统一为 32dp 高，保证底栏三者垂直居中。
        ComposerMachineChip(
            hostName = hostName,
            osIcon = hostIcon,
            online = online,
            onClick = onMachineClick,
        )
        TntSpacer(width = 4.dp)
        ComposerTokenRing(tokens = tokens, percent = percent, onClick = onTokensClick)
    }
}
