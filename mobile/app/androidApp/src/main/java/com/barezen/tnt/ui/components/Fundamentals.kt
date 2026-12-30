package com.barezen.tnt.ui.components

import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectVerticalDragGestures
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.LocalIndication
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicText
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.rememberScrollState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.setValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import com.barezen.tnt.model.Attachment
import com.barezen.tnt.model.ChangedFile
import com.barezen.tnt.model.DiffKind
import com.barezen.tnt.model.DiffLine
import com.barezen.tnt.ui.TntIcon
import com.barezen.tnt.ui.fileTypeIcon
import com.barezen.tnt.ui.theme.TntDimens
import com.barezen.tnt.ui.theme.TntShapes
import com.barezen.tnt.ui.theme.TntType
import com.barezen.tnt.ui.theme.LocalTntColors

@Composable
fun TntText(
    text: String,
    modifier: Modifier = Modifier,
    style: TextStyle = TntType.body,
    color: Color = LocalTntColors.current.textPrimary,
    maxLines: Int = Int.MAX_VALUE,
    minLines: Int = 1,
    overflow: TextOverflow = TextOverflow.Ellipsis,
    textAlign: TextAlign? = null,
    softWrap: Boolean = true,
    letterSpacing: TextUnit = style.letterSpacing,
    lineHeight: TextUnit = style.lineHeight,
    textDecoration: TextDecoration? = null,
    fontStyle: FontStyle? = null,
) {
    val styleWithColor = style.copy(
        color = color,
        textAlign = textAlign ?: style.textAlign,
        letterSpacing = letterSpacing,
        lineHeight = lineHeight,
        textDecoration = textDecoration ?: style.textDecoration,
        fontStyle = fontStyle ?: style.fontStyle,
    )
    BasicText(
        text = text,
        modifier = modifier,
        style = styleWithColor,
        maxLines = maxLines,
        minLines = minLines,
        overflow = overflow,
        softWrap = softWrap,
    )
}

@Composable
fun TntText(
    text: AnnotatedString,
    modifier: Modifier = Modifier,
    style: TextStyle = TntType.body,
    color: Color = LocalTntColors.current.textPrimary,
    maxLines: Int = Int.MAX_VALUE,
    overflow: TextOverflow = TextOverflow.Ellipsis,
    textAlign: TextAlign? = null,
) {
    BasicText(
        text = text,
        modifier = modifier,
        style = style.copy(color = color, textAlign = textAlign ?: style.textAlign),
        maxLines = maxLines,
        overflow = overflow,
    )
}

@Composable
fun modifierRipple(): androidx.compose.foundation.Indication = LocalIndication.current

@Composable
fun Modifier.linkClickable(
    enabled: Boolean = true,
    onClick: () -> Unit,
): Modifier {
    val interaction = remember { MutableInteractionSource() }
    val indication = modifierRipple()
    return this.clickable(
        interactionSource = interaction,
        indication = indication,
        enabled = enabled,
        onClick = onClick,
    )
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
fun Modifier.linkCombinedClickable(
    onClick: () -> Unit,
    onLongClick: () -> Unit,
): Modifier {
    val interaction = remember { MutableInteractionSource() }
    val indication = modifierRipple()
    return this.combinedClickable(
        interactionSource = interaction,
        indication = indication,
        onClick = onClick,
        onLongClick = onLongClick,
    )
}

@Composable
fun TntDivider(modifier: Modifier = Modifier, color: Color = LocalTntColors.current.divider) {
    Box(modifier.fillMaxWidth().height(1.dp).background(color))
}

@Composable
fun TntSpacer(width: Dp = 0.dp, height: Dp = 0.dp) {
    Spacer(Modifier.width(width).height(height))
}

enum class TntButtonStyle { Primary, Secondary, Danger, Ghost, Warning }

@Composable
fun TntButton(
    text: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    style: TntButtonStyle = TntButtonStyle.Primary,
    enabled: Boolean = true,
    leadingIcon: String? = null,
    height: Dp = 40.dp,
) {
    val colors = LocalTntColors.current
    val background = when (style) {
        TntButtonStyle.Primary -> colors.accent
        TntButtonStyle.Secondary -> colors.surface
        TntButtonStyle.Danger -> colors.danger
        TntButtonStyle.Ghost -> Color.Transparent
        TntButtonStyle.Warning -> colors.warning
    }
    val content = when (style) {
        TntButtonStyle.Primary, TntButtonStyle.Danger, TntButtonStyle.Warning -> colors.onAccent
        TntButtonStyle.Secondary, TntButtonStyle.Ghost -> colors.textPrimary
    }
    val interaction = remember { MutableInteractionSource() }
    val indication = modifierRipple()
    Box(
        modifier = modifier
            .height(height)
            .clip(RoundedCornerShape(10.dp))
            .background(background.copy(alpha = if (enabled) 1f else 0.4f))
            .clickable(
                interactionSource = interaction,
                indication = indication,
                enabled = enabled,
                onClick = onClick,
            )
            .padding(horizontal = 16.dp),
        contentAlignment = Alignment.Center,
    ) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.Center) {
            if (leadingIcon != null) {
                TntIcon(leadingIcon, size = 16.dp, tint = if (style == TntButtonStyle.Ghost) colors.accent else content)
                TntSpacer(width = 8.dp)
            }
            TntText(text = text, style = TntType.button, color = content.copy(alpha = if (enabled) 1f else 0.6f), maxLines = 1)
        }
    }
}

@Composable
fun TntTextButton(
    text: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    color: Color = LocalTntColors.current.accent,
    enabled: Boolean = true,
) {
    val interaction = remember { MutableInteractionSource() }
    val indication = modifierRipple()
    Box(
        modifier = modifier
            .clip(RoundedCornerShape(8.dp))
            .clickable(interactionSource = interaction, indication = indication, enabled = enabled, onClick = onClick)
            .padding(horizontal = 10.dp, vertical = 8.dp),
        contentAlignment = Alignment.Center,
    ) {
        TntText(text = text, style = TntType.button, color = if (enabled) color else color.copy(alpha = 0.4f), maxLines = 1)
    }
}

@Composable
fun TntIconButton(
    icon: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    contentDescription: String? = null,
    size: Dp = 36.dp,
    iconSize: Dp = 16.dp,
    background: Color = Color.Transparent,
    tint: Color? = null,
    enabled: Boolean = true,
) {
    val interaction = remember { MutableInteractionSource() }
    val indication = modifierRipple()
    Box(
        modifier = modifier
            .size(size)
            .clip(CircleShape)
            .background(background)
            .clickable(interactionSource = interaction, indication = indication, enabled = enabled, onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        TntIcon(icon, size = iconSize, tint = tint, contentDescription = contentDescription)
    }
}

@Composable
fun TntToggle(
    checked: Boolean,
    onCheckedChange: (Boolean) -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
) {
    val colors = LocalTntColors.current
    val trackColor by animateColorAsState(if (checked) colors.accent else colors.toggleOff, animationSpec = tween(160), label = "toggleTrack")
    val thumbOffset by animateDpAsState(if (checked) 20.dp else 3.dp, animationSpec = tween(160), label = "toggleThumb")
    val interaction = remember { MutableInteractionSource() }
    val indication = modifierRipple()
    Box(
        modifier = modifier
            .size(width = 44.dp, height = 26.dp)
            .clip(RoundedCornerShape(13.dp))
            .background(if (enabled) trackColor else trackColor.copy(alpha = 0.5f))
            .clickable(
                interactionSource = interaction,
                indication = indication,
                enabled = enabled,
                onClick = { onCheckedChange(!checked) },
            )
            .padding(3.dp),
        contentAlignment = Alignment.CenterStart,
    ) {
        Box(
            Modifier
                .padding(start = thumbOffset - 3.dp)
                .size(20.dp)
                .clip(CircleShape)
                .background(Color.White),
        )
    }
}

@Composable
fun TntSegmented(
    options: List<String>,
    selectedIndex: Int,
    onSelect: (Int) -> Unit,
    modifier: Modifier = Modifier,
    height: Dp = TntDimens.segmentedHeight,
) {
    val colors = LocalTntColors.current
    Row(
        modifier = modifier
            .height(height)
            .clip(RoundedCornerShape(50))
            .background(colors.surface)
            .border(0.5.dp, colors.divider, RoundedCornerShape(50))
            .padding(4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        options.forEachIndexed { index, label ->
            val selected = index == selectedIndex
            val interaction = remember { MutableInteractionSource() }
            val indication = modifierRipple()
            Box(
                modifier = Modifier
                    .weight(1f)
                    .height(height - 8.dp)
                    .clip(RoundedCornerShape(50))
                    .background(if (selected) colors.surfaceRaised else Color.Transparent)
                    .clickable(interactionSource = interaction, indication = indication) { onSelect(index) }
                    .padding(horizontal = 8.dp),
                contentAlignment = Alignment.Center,
            ) {
                TntText(
                    text = label,
                    style = TntType.label,
                    color = if (selected) colors.textPrimary else colors.textSecondary,
                    maxLines = 1,
                    textAlign = TextAlign.Center,
                )
            }
        }
    }
}

@Composable
fun TntChip(
    text: String,
    modifier: Modifier = Modifier,
    icon: String? = null,
    selected: Boolean = false,
    onClick: (() -> Unit)? = null,
    trailingIcon: String? = null,
    height: Dp = 28.dp,
    background: Color? = null,
    selectedBackground: Color? = null,
) {
    val colors = LocalTntColors.current
    val bg = if (selected) (selectedBackground ?: colors.surfaceRaised) else (background ?: colors.surface)
    val interaction = remember { MutableInteractionSource() }
    val indication = modifierRipple()
    val base = modifier
        .height(height)
        .clip(TntShapes.chip)
        .background(bg)
        .border(if (selected) 1.dp else 0.dp, if (selected) colors.accent else Color.Transparent, TntShapes.chip)
    val clickModifier = if (onClick != null) base.clickable(interactionSource = interaction, indication = indication, onClick = onClick) else base
    Row(
        modifier = clickModifier.padding(horizontal = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (icon != null) {
            TntIcon(icon, size = 14.dp)
            TntSpacer(width = 4.dp)
        }
        TntText(text = text, style = TntType.chip, color = colors.textPrimary, maxLines = 1)
        if (trailingIcon != null) {
            TntSpacer(width = 4.dp)
            TntIcon(trailingIcon, size = 12.dp, tint = colors.textSecondary)
        }
    }
}

@Composable
fun TntAvatar(
    initials: String,
    modifier: Modifier = Modifier,
    size: Dp = TntDimens.avatar,
    progress: Float = 0.42f,
    showRing: Boolean = true,
    onClick: (() -> Unit)? = null,
) {
    val colors = LocalTntColors.current
    val interaction = remember { MutableInteractionSource() }
    val indication = modifierRipple()
    Box(
        modifier = modifier
            .size(size + 8.dp)
            .then(if (onClick != null) Modifier.clip(CircleShape).clickable(interactionSource = interaction, indication = indication, onClick = onClick) else Modifier),
        contentAlignment = Alignment.Center,
    ) {
        if (showRing) {
            androidx.compose.foundation.Canvas(Modifier.fillMaxSize()) {
                val stroke = 2.5.dp.toPx()
                val inset = stroke / 2f
                val arcSize = androidx.compose.ui.geometry.Size(this.size.width - stroke, this.size.height - stroke)
                drawArc(
                    color = colors.surfaceRaised,
                    startAngle = -90f,
                    sweepAngle = 360f,
                    useCenter = false,
                    topLeft = androidx.compose.ui.geometry.Offset(inset, inset),
                    size = arcSize,
                    style = androidx.compose.ui.graphics.drawscope.Stroke(width = stroke),
                )
                drawArc(
                    color = colors.avatarRing,
                    startAngle = -90f,
                    sweepAngle = 360f * progress.coerceIn(0f, 1f),
                    useCenter = false,
                    topLeft = androidx.compose.ui.geometry.Offset(inset, inset),
                    size = arcSize,
                    style = androidx.compose.ui.graphics.drawscope.Stroke(width = stroke, cap = androidx.compose.ui.graphics.StrokeCap.Round),
                )
            }
        }
        Box(
            Modifier
                .size(size)
                .clip(CircleShape)
                .background(colors.avatarBackground)
                .then(if (showRing) Modifier else Modifier.border(0.5.dp, colors.divider, CircleShape)),
            contentAlignment = Alignment.Center,
        ) {
            TntText(
                text = initials.take(2).uppercase(),
                style = TntType.label,
                color = colors.textPrimary,
                maxLines = 1,
            )
        }
    }
}

@Composable
fun AgentAvatar(
    icon: String,
    modifier: Modifier = Modifier,
    size: Dp = 28.dp,
    background: Color = LocalTntColors.current.surfaceRaised,
    onClick: (() -> Unit)? = null,
    contentDescription: String? = null,
) {
    val interaction = remember { MutableInteractionSource() }
    val indication = modifierRipple()
    Box(
        modifier = modifier
            .size(size)
            .clip(CircleShape)
            .background(background)
            .then(if (onClick != null) Modifier.clickable(interactionSource = interaction, indication = indication, onClick = onClick) else Modifier),
        contentAlignment = Alignment.Center,
    ) {
        TntIcon(icon, size = size * 0.58f, contentDescription = contentDescription)
    }
}

@Composable
fun TntTopBar(
    title: String,
    modifier: Modifier = Modifier,
    subtitle: String? = null,
    onBack: (() -> Unit)? = null,
    backIcon: String = "chevron_left",
    backContentDescription: String? = null,
    actions: @Composable RowScope.() -> Unit = {},
    titleContent: (@Composable () -> Unit)? = null,
) {
    val colors = LocalTntColors.current
    Row(
        modifier = modifier
            .fillMaxWidth()
            .height(TntDimens.topBarHeight)
            .padding(horizontal = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (onBack != null) {
            TntIconButton(icon = backIcon, onClick = onBack, contentDescription = backContentDescription, size = 40.dp, iconSize = 20.dp)
        } else {
            TntSpacer(width = 8.dp)
        }
        Box(Modifier.weight(1f).padding(horizontal = 4.dp), contentAlignment = if (onBack != null) Alignment.CenterStart else Alignment.CenterStart) {
            if (titleContent != null) {
                titleContent()
            } else {
                Column {
                    TntText(text = title, style = TntType.topBarTitle, color = colors.textPrimary, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    if (subtitle != null) {
                        TntText(text = subtitle, style = TntType.labelSmall, color = colors.textSecondary, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                }
            }
        }
        Row(verticalAlignment = Alignment.CenterVertically, content = actions)
    }
}

@Composable
fun TntSectionHeader(text: String, modifier: Modifier = Modifier, color: Color = LocalTntColors.current.textTertiary) {
    TntText(
        text = text,
        modifier = modifier.padding(horizontal = 16.dp, vertical = 6.dp),
        style = TntType.sectionHeader,
        color = color,
        maxLines = 1,
    )
}

@Composable
fun TntEmptyState(
    icon: String,
    title: String,
    message: String,
    modifier: Modifier = Modifier,
    actionLabel: String? = null,
    onAction: (() -> Unit)? = null,
    iconSize: Dp = 64.dp,
) {
    val colors = LocalTntColors.current
    Column(
        modifier = modifier.fillMaxWidth().padding(horizontal = 32.dp, vertical = 32.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Box(
            Modifier.size(96.dp).clip(CircleShape).background(colors.surface),
            contentAlignment = Alignment.Center,
        ) {
            TntIcon(icon, size = 40.dp, tint = colors.iconMuted)
        }
        TntSpacer(height = 16.dp)
        TntText(text = title, style = TntType.bodyMedium.copy(fontSize = 15.sp), color = colors.textPrimary, textAlign = TextAlign.Center)
        TntSpacer(height = 6.dp)
        TntText(text = message, style = TntType.bodySmall, color = colors.textSecondary, textAlign = TextAlign.Center)
        if (actionLabel != null && onAction != null) {
            TntSpacer(height = 16.dp)
            TntButton(text = actionLabel, onClick = onAction, style = TntButtonStyle.Secondary)
        }
    }
}

@Composable
fun TntSnackbarHost(
    text: String,
    modifier: Modifier = Modifier,
    actionLabel: String? = null,
    onAction: (() -> Unit)? = null,
) {
    val colors = LocalTntColors.current
    Row(
        modifier = modifier
            .fillMaxWidth()
            .padding(horizontal = 12.dp)
            .shadow(10.dp, RoundedCornerShape(14.dp))
            .clip(RoundedCornerShape(14.dp))
            .background(colors.surface)
            .border(0.5.dp, colors.inputBorder, RoundedCornerShape(14.dp))
            .padding(horizontal = 16.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.size(18.dp).clip(CircleShape).background(colors.danger.copy(alpha = 0.16f)), contentAlignment = Alignment.Center) {
            TntIcon(name = "error_outline", size = 12.dp, tint = colors.danger)
        }
        TntSpacer(width = 10.dp)
        TntText(text = text, style = TntType.bodySmall, color = colors.textPrimary, modifier = Modifier.weight(1f), maxLines = 3)
        if (actionLabel != null && onAction != null) {
            TntSpacer(width = 8.dp)
            Row(
                Modifier
                    .height(30.dp)
                    .clip(RoundedCornerShape(50))
                    .background(colors.accent.copy(alpha = 0.14f))
                    .linkClickable(onClick = onAction)
                    .padding(horizontal = 12.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                TntText(text = actionLabel, style = TntType.label, color = colors.accent, maxLines = 1)
            }
        }
    }
}

@Composable
fun TntDialogCard(
    title: String,
    message: String? = null,
    confirmLabel: String,
    onConfirm: () -> Unit,
    onDismiss: () -> Unit,
    cancelLabel: String? = "Cancel",
    danger: Boolean = false,
    content: (@Composable ColumnScope.() -> Unit)? = null,
) {
    val colors = LocalTntColors.current
    Dialog(onDismissRequest = onDismiss) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .clip(TntShapes.dialog)
                .background(colors.surface)
                .padding(20.dp),
        ) {
            TntText(text = title, style = TntType.bodyMedium.copy(fontSize = 16.sp), color = colors.textPrimary)
            if (!message.isNullOrBlank()) {
                TntSpacer(height = 8.dp)
                TntText(text = message, style = TntType.bodySmall, color = colors.textSecondary)
            }
            if (content != null) {
                TntSpacer(height = 12.dp)
                content()
            }
            TntSpacer(height = 16.dp)
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End, verticalAlignment = Alignment.CenterVertically) {
                if (cancelLabel != null) {
                    TntTextButton(text = cancelLabel, onClick = onDismiss, color = colors.textSecondary)
                    TntSpacer(width = 4.dp)
                }
                TntTextButton(text = confirmLabel, onClick = onConfirm, color = if (danger) colors.danger else colors.accent)
            }
        }
    }
}

@Composable
fun TntSheetLayout(
    title: String,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
    onBack: (() -> Unit)? = null,
    fillHeight: Boolean = false,
    titleAction: (@Composable RowScope.() -> Unit)? = null,
    content: @Composable ColumnScope.() -> Unit,
) {
    val colors = LocalTntColors.current
    var sheetDragOffset by remember { mutableFloatStateOf(0f) }
    Box(Modifier.fillMaxSize()) {
        Box(
            Modifier
                .fillMaxSize()
                .background(colors.scrim)
                .clickable(interactionSource = remember { MutableInteractionSource() }, indication = null, onClick = onDismiss),
        )
        Column(
            modifier = modifier
                .fillMaxWidth()
                .align(Alignment.BottomCenter)
                .then(if (fillHeight) Modifier.heightIn(min = 560.dp).fillMaxHeight(0.94f) else Modifier)
                .graphicsLayer { translationY = sheetDragOffset }
                .clip(TntShapes.sheet)
                .background(colors.background)
                .clickable(interactionSource = remember { MutableInteractionSource() }, indication = null) {},
        ) {
            Box(
                Modifier
                    .fillMaxWidth()
                    .height(28.dp)
                    .pointerInput(Unit) {
                        detectVerticalDragGestures(
                            onVerticalDrag = { change, dragAmount ->
                                change.consume()
                                sheetDragOffset = (sheetDragOffset + dragAmount).coerceAtLeast(0f)
                            },
                            onDragEnd = {
                                if (sheetDragOffset > 160f) {
                                    sheetDragOffset = 0f
                                    onDismiss()
                                } else {
                                    sheetDragOffset = 0f
                                }
                            },
                            onDragCancel = { sheetDragOffset = 0f },
                        )
                    },
                contentAlignment = Alignment.Center,
            ) {
                Box(Modifier.size(width = 36.dp, height = 4.dp).clip(CircleShape).background(colors.textTertiary))
            }
            Box(Modifier.fillMaxWidth().height(TntDimens.sheetTitleBar)) {
                if (onBack != null) {
                    TntIconButton(
                        icon = "chevron_left",
                        onClick = onBack,
                        modifier = Modifier.align(Alignment.CenterStart).padding(start = 8.dp),
                        size = 36.dp,
                        iconSize = 18.dp,
                    )
                } else {
                    TntIconButton(
                        icon = "close",
                        onClick = onDismiss,
                        modifier = Modifier.align(Alignment.CenterStart).padding(start = 8.dp),
                        size = 36.dp,
                        iconSize = 16.dp,
                    )
                }
                TntText(
                    text = title,
                    modifier = Modifier.align(Alignment.Center),
                    style = TntType.topBarTitle,
                    color = colors.textPrimary,
                    maxLines = 1,
                )
                if (titleAction != null) {
                    Row(Modifier.align(Alignment.CenterEnd).padding(end = 8.dp), verticalAlignment = Alignment.CenterVertically, content = titleAction)
                }
            }
            content()
        }
    }
}

@Composable
fun TntSheetHandleSpacer() {
    TntSpacer(height = 4.dp)
}

// ---------------------------------------------------------------------------
// Markdown
// ---------------------------------------------------------------------------

private val inlinePattern = Regex("(\\*\\*[^*]+\\*\\*|`[^`]+`|\\[[^\\]]+\\]\\([^)]+\\)|\\*[^*\\n]+\\*)")

@Composable
fun inlineAnnotated(text: String): AnnotatedString {
    val colors = LocalTntColors.current
    return remember(text, colors) {
        buildAnnotatedString {
            var last = 0
            for (match in inlinePattern.findAll(text)) {
                if (match.range.first > last) append(text.substring(last, match.range.first))
                val token = match.value
                when {
                    token.startsWith("*") && token.endsWith("*") && !token.startsWith("**") -> {
                        withStyle(SpanStyle(fontStyle = FontStyle.Italic)) {
                            append(token.substring(1, token.length - 1))
                        }
                    }
                    token.startsWith("**") && token.endsWith("**") -> {
                        withStyle(SpanStyle(fontWeight = FontWeight.SemiBold, color = colors.textPrimary)) {
                            append(token.substring(2, token.length - 2))
                        }
                    }
                    token.startsWith("`") -> {
                        val codeText = token.substring(1, token.length - 1)
                        val start = length
                        withStyle(
                            SpanStyle(
                                fontFamily = TntType.mono.fontFamily,
                                color = colors.inlineCode,
                                fontSize = 13.5.sp,
                            ),
                        ) {
                            append(codeText)
                        }
                        // 看起来像文件路径/文件名的行内代码，点击可直接打开文件。
                        if (looksLikeFileTarget(codeText)) {
                            addStringAnnotation("link", codeText, start, length)
                        }
                    }
                    token.startsWith("[") -> {
                        val close = token.indexOf(']')
                        val label = token.substring(1, close)
                        val url = token.substringAfter("](", "").substringBeforeLast(")", "")
                        val start = length
                        withStyle(SpanStyle(color = colors.link, textDecoration = TextDecoration.Underline)) {
                            append(label)
                        }
                        if (url.isNotBlank()) addStringAnnotation("link", url, start, length)
                    }
                    else -> append(token)
                }
                last = match.range.last + 1
            }
            if (last < text.length) append(text.substring(last))
        }
    }
}

/** 判断行内代码是否像文件路径/文件名（用于点击打开文件）。 */
private fun looksLikeFileTarget(text: String): Boolean {
    val t = text.trim()
    if (t.isEmpty() || t.contains(" ")) return false
    if (t.startsWith("http://") || t.startsWith("https://")) return true
    if (t.contains("/")) return true
    return Regex("^[\\w.-]+\\.[A-Za-z0-9]{1,8}$").matches(t)
}

/** 支持点击注解链接（文件 / URL）的文本组件。 */
@Composable
fun TntLinkText(
    text: AnnotatedString,
    modifier: Modifier = Modifier,
    style: TextStyle = TntType.body,
    color: Color = LocalTntColors.current.textPrimary,
    onOpenLink: ((String) -> Unit)? = null,
) {
    val layout = remember { mutableStateOf<androidx.compose.ui.text.TextLayoutResult?>(null) }
    BasicText(
        text = text,
        modifier = modifier.then(
            if (onOpenLink != null) {
                Modifier.pointerInput(text) {
                    detectTapGestures { pos ->
                        val result = layout.value ?: return@detectTapGestures
                        val offset = result.getOffsetForPosition(pos)
                        val ann = text.getStringAnnotations("link", offset, offset).firstOrNull()
                        if (ann != null) onOpenLink(ann.item)
                    }
                }
            } else Modifier,
        ),
        style = style.copy(color = color),
        onTextLayout = { layout.value = it },
    )
}

@Composable
fun TntMarkdown(
    content: String,
    modifier: Modifier = Modifier,
    textColor: Color = LocalTntColors.current.textPrimary,
    onOpenLink: ((String) -> Unit)? = null,
) {
    val colors = LocalTntColors.current
    val blocks = remember(content) { parseMarkdownBlocks(content) }
    Column(modifier = modifier, verticalArrangement = Arrangement.spacedBy(6.dp)) {
        blocks.forEach { block ->
            when (block) {
                is MdBlock.Code -> {
                    if (block.language.equals("mermaid", ignoreCase = true)) {
                        MermaidDiagram(block.text)
                    } else {
                        val clipboard = androidx.compose.ui.platform.LocalClipboardManager.current
                        var copied by remember(block.text) { mutableStateOf(false) }
                        Column(
                            Modifier
                                .fillMaxWidth()
                                .clip(RoundedCornerShape(8.dp))
                                .background(colors.snippetBackground)
                                .border(1.dp, colors.divider, RoundedCornerShape(8.dp)),
                        ) {
                            Row(
                                Modifier
                                    .fillMaxWidth()
                                    .padding(start = 12.dp, end = 6.dp, top = 4.dp, bottom = 0.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                TntText(
                                    text = block.language.lowercase().ifBlank { "text" },
                                    style = TntType.labelSmall,
                                    color = colors.textTertiary,
                                    maxLines = 1,
                                    modifier = Modifier.weight(1f),
                                )
                                TntIconButton(
                                    icon = if (copied) "checkmark" else "copy",
                                    onClick = {
                                        clipboard.setText(androidx.compose.ui.text.AnnotatedString(block.text))
                                        copied = true
                                    },
                                    size = 30.dp,
                                    iconSize = 16.dp,
                                    tint = colors.textSecondary,
                                    contentDescription = "Copy code",
                                )
                            }
                            TntText(
                                text = block.text,
                                style = TntType.monoCode,
                                color = colors.codeText,
                                softWrap = true,
                                modifier = Modifier.padding(start = 12.dp, end = 12.dp, bottom = 12.dp, top = 2.dp),
                            )
                        }
                    }
                }
                is MdBlock.Heading -> {
                    if (containsMath(block.text)) {
                        LatexView(block.text)
                    } else {
                        TntLinkText(
                            text = inlineAnnotated(block.text),
                            style = if (block.level == 1) TntType.listTitle else TntType.bodyMedium,
                            color = textColor,
                            onOpenLink = onOpenLink,
                        )
                    }
                }
                is MdBlock.Quote -> {
                    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.Top) {
                        Box(
                            Modifier
                                .padding(end = 10.dp)
                                .width(2.dp)
                                .height(18.dp)
                                .background(colors.divider),
                        )
                        if (containsMath(block.text)) {
                            Box(Modifier.weight(1f)) { LatexView(block.text) }
                        } else {
                            TntLinkText(
                                text = inlineAnnotated(block.text),
                                style = TntType.body,
                                color = colors.textSecondary,
                                modifier = Modifier.weight(1f),
                                onOpenLink = onOpenLink,
                            )
                        }
                    }
                }
                is MdBlock.Bullet -> {
                    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.Top) {
                        if (block.marker == "•") {
                            Box(
                                Modifier
                                    .padding(top = 7.dp, end = 8.dp)
                                    .size(4.dp)
                                    .clip(CircleShape)
                                    .background(colors.textTertiary),
                            )
                        } else {
                            TntText(
                                text = block.marker,
                                style = TntType.body,
                                color = colors.textTertiary,
                                modifier = Modifier.padding(end = 6.dp),
                            )
                        }
                        if (containsMath(block.text)) {
                            Box(Modifier.weight(1f)) { LatexView(block.text) }
                        } else {
                            TntLinkText(
                                text = inlineAnnotated(block.text),
                                style = TntType.body,
                                color = textColor,
                                modifier = Modifier.weight(1f),
                                onOpenLink = onOpenLink,
                            )
                        }
                    }
                }
                is MdBlock.Paragraph -> {
                    if (containsMath(block.text)) {
                        LatexView(block.text)
                    } else {
                        TntLinkText(
                            text = inlineAnnotated(block.text),
                            style = TntType.body,
                            color = textColor,
                            onOpenLink = onOpenLink,
                        )
                    }
                }
            }
        }
    }
}

sealed interface MdBlock {
    data class Paragraph(val text: String) : MdBlock
    data class Heading(val level: Int, val text: String) : MdBlock
    data class Bullet(val text: String, val marker: String = "•") : MdBlock
    data class Quote(val text: String) : MdBlock
    data class Code(val language: String, val text: String) : MdBlock
}

fun parseMarkdownBlocks(content: String): List<MdBlock> {
    val result = mutableListOf<MdBlock>()
    val lines = content.split("\n")
    var i = 0
    val paragraph = StringBuilder()

    fun flushParagraph() {
        if (paragraph.isNotEmpty()) {
            result.add(MdBlock.Paragraph(paragraph.toString().trim()))
            paragraph.clear()
        }
    }

    while (i < lines.size) {
        val line = lines[i]
        val trimmed = line.trim()
        if (trimmed.startsWith("```")) {
            flushParagraph()
            val language = trimmed.removePrefix("```").trim()
            val code = StringBuilder()
            i++
            while (i < lines.size && !lines[i].trim().startsWith("```")) {
                if (code.isNotEmpty()) code.append('\n')
                code.append(lines[i])
                i++
            }
            result.add(MdBlock.Code(language, code.toString()))
            i++
            continue
        }
        if (trimmed.startsWith("#")) {
            flushParagraph()
            val level = trimmed.takeWhile { it == '#' }.length
            result.add(MdBlock.Heading(level, trimmed.drop(level).trim()))
            i++
            continue
        }
        if (trimmed.startsWith("- ") || trimmed.startsWith("* ")) {
            flushParagraph()
            result.add(MdBlock.Bullet(trimmed.substring(2).trim()))
            i++
            continue
        }
        val ordered = Regex("^(\\d+)\\.\\s+(.*)$").find(trimmed)
        if (ordered != null) {
            flushParagraph()
            result.add(MdBlock.Bullet(ordered.groupValues[2].trim(), ordered.groupValues[1] + "."))
            i++
            continue
        }
        if (trimmed.startsWith(">")) {
            flushParagraph()
            result.add(MdBlock.Quote(trimmed.removePrefix(">").trim()))
            i++
            continue
        }
        if (trimmed.isEmpty()) {
            flushParagraph()
            i++
            continue
        }
        if (paragraph.isNotEmpty()) paragraph.append('\n')
        paragraph.append(trimmed)
        i++
    }
    flushParagraph()
    return result
}

// ---------------------------------------------------------------------------
// Diff & attachments
// ---------------------------------------------------------------------------

@Composable
fun TntDiffView(
    file: ChangedFile,
    modifier: Modifier = Modifier,
    showLineNumbers: Boolean = true,
    softWrap: Boolean = true,
) {
    val colors = LocalTntColors.current
    val lines = file.diff
    Column(modifier = modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp)).background(colors.codeSurface)) {
        if (lines.isEmpty()) {
            TntText(
                text = file.path,
                modifier = Modifier.padding(12.dp),
                style = TntType.monoCode,
                color = colors.textTertiary,
            )
        } else {
            lines.forEachIndexed { index, line ->
                val bg = when (line.kind) {
                    DiffKind.Added -> colors.diffAddedBackground
                    DiffKind.Removed -> colors.diffRemovedBackground
                    else -> Color.Transparent
                }
                val prefix = when (line.kind) {
                    DiffKind.Added -> "+"
                    DiffKind.Removed -> "-"
                    DiffKind.Hunk -> ""
                    DiffKind.Context -> " "
                }
                val prefixColor = when (line.kind) {
                    DiffKind.Added -> colors.diffAdded
                    DiffKind.Removed -> colors.diffRemoved
                    DiffKind.Hunk -> colors.textTertiary
                    DiffKind.Context -> colors.textTertiary
                }
                val textColor = when (line.kind) {
                    DiffKind.Hunk -> colors.textTertiary
                    else -> colors.codeText
                }
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .background(bg)
                        .padding(vertical = 2.dp),
                    verticalAlignment = Alignment.Top,
                ) {
                    if (showLineNumbers) {
                        TntText(
                            text = line.oldLine?.toString() ?: "",
                            modifier = Modifier.width(32.dp).padding(start = 6.dp),
                            style = TntType.monoSmall.copy(fontSize = 11.sp),
                            color = colors.textTertiary,
                            maxLines = 1,
                            textAlign = TextAlign.End,
                        )
                        TntText(
                            text = line.newLine?.toString() ?: "",
                            modifier = Modifier.width(32.dp).padding(end = 4.dp),
                            style = TntType.monoSmall.copy(fontSize = 11.sp),
                            color = colors.textTertiary,
                            maxLines = 1,
                            textAlign = TextAlign.End,
                        )
                    }
                    TntText(
                        text = if (line.kind == DiffKind.Hunk) line.content else "$prefix ${line.content}",
                        modifier = Modifier.weight(1f).padding(end = 8.dp),
                        style = TntType.monoCode,
                        color = if (line.kind == DiffKind.Hunk) colors.textTertiary else textColor,
                        softWrap = softWrap,
                        maxLines = if (softWrap) Int.MAX_VALUE else 1,
                    )
                }
            }
        }
    }
}

@Composable
fun TntChangedFileCard(
    file: ChangedFile,
    modifier: Modifier = Modifier,
    onClick: (() -> Unit)? = null,
) {
    val colors = LocalTntColors.current
    val base = modifier
        .fillMaxWidth()
        .clip(TntShapes.card)
        .background(colors.surface)
    val clickMod = if (onClick != null) base.linkClickable(onClick = onClick) else base
    Row(
        modifier = clickMod.padding(horizontal = 12.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(
            Modifier.size(36.dp).clip(RoundedCornerShape(8.dp)).background(colors.surfaceRaised),
            contentAlignment = Alignment.Center,
        ) {
            TntIcon(fileTypeIcon(file.path), size = 20.dp)
        }
        TntSpacer(width = 10.dp)
        Column(Modifier.weight(1f)) {
            TntText(text = file.name, style = TntType.bodyMedium, color = colors.textPrimary, maxLines = 1)
            if (file.dir.isNotBlank()) {
                TntText(text = file.dir, style = TntType.labelSmall, color = colors.textSecondary, maxLines = 1)
            }
        }
        StatsLabel(added = file.added, removed = file.removed)
    }
}

@Composable
fun StatsLabel(added: Int?, removed: Int?, modifier: Modifier = Modifier) {
    val colors = LocalTntColors.current
    if (added == null && removed == null) return
    val a = added ?: 0
    val r = removed ?: 0
    Row(modifier = modifier, verticalAlignment = Alignment.CenterVertically) {
        if (a > 0) {
            TntText(text = "+$a", style = TntType.monoSmall, color = colors.successText, maxLines = 1)
        }
        if (a > 0 && r > 0) TntSpacer(width = 6.dp)
        if (r > 0) {
            TntText(text = "\u2212$r", style = TntType.monoSmall, color = colors.dangerText, maxLines = 1)
        }
    }
}

@Composable
fun AttachmentChip(
    attachment: Attachment,
    modifier: Modifier = Modifier,
    onRemove: (() -> Unit)? = null,
) {
    val colors = LocalTntColors.current
    Row(
        modifier = modifier
            .clip(RoundedCornerShape(10.dp))
            .background(colors.surface)
            .padding(start = 8.dp, end = if (onRemove != null) 4.dp else 10.dp, top = 6.dp, bottom = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(
            Modifier.size(28.dp).clip(RoundedCornerShape(6.dp)).background(colors.surfaceRaised),
            contentAlignment = Alignment.Center,
        ) {
            TntIcon(if (attachment.isImage) "file_types_image" else "ai_file", size = 16.dp)
        }
        TntSpacer(width = 8.dp)
        TntText(
            text = attachment.name,
            style = TntType.labelSmall.copy(fontSize = 12.sp),
            color = colors.textPrimary,
            maxLines = 1,
            modifier = Modifier.widthIn(max = 160.dp),
        )
        if (onRemove != null) {
            TntSpacer(width = 4.dp)
            TntIconButton(icon = "close_small", onClick = onRemove, size = 24.dp, iconSize = 12.dp)
        }
    }
}

@Composable
fun Spinner(
    modifier: Modifier = Modifier,
    size: Dp = 14.dp,
    color: Color = LocalTntColors.current.accent,
) {
    val transition = androidx.compose.animation.core.rememberInfiniteTransition(label = "spinner")
    val angle by transition.animateFloat(
        initialValue = 0f,
        targetValue = 360f,
        animationSpec = androidx.compose.animation.core.infiniteRepeatable(
            animation = tween(durationMillis = 900, easing = androidx.compose.animation.core.LinearEasing),
        ),
        label = "spinnerAngle",
    )
    Box(
        modifier = modifier.size(size).rotate(angle),
        contentAlignment = Alignment.Center,
    ) {
        TntIcon("progress", size = size, tint = color)
    }
}

@Composable
fun TypingDots(modifier: Modifier = Modifier) {
    val colors = LocalTntColors.current
    val transition = rememberInfiniteTransition(label = "typing")
    Row(modifier = modifier.height(20.dp), verticalAlignment = Alignment.CenterVertically) {
        repeat(3) { index ->
            val alpha by transition.animateFloat(
                initialValue = 0.25f,
                targetValue = 1f,
                animationSpec = infiniteRepeatable(
                    animation = tween(durationMillis = 560, delayMillis = index * 130),
                    repeatMode = RepeatMode.Reverse,
                ),
                label = "typingDot",
            )
            Box(
                Modifier
                    .padding(end = 4.dp)
                    .size(6.dp)
                    .clip(CircleShape)
                    .background(colors.textSecondary.copy(alpha = alpha)),
            )
        }
    }
}
