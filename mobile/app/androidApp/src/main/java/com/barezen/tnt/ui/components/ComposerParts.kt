package com.barezen.tnt.ui.components

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntRect
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Popup
import androidx.compose.ui.window.PopupPositionProvider
import androidx.compose.ui.window.PopupProperties
import com.barezen.tnt.R
import com.barezen.tnt.store.TntStore
import com.barezen.tnt.store.ComposerTarget
import com.barezen.tnt.ui.TntIcon
import com.barezen.tnt.ui.theme.TntType
import com.barezen.tnt.ui.theme.LocalTntColors

@Composable
fun ComposerActionSlot(
    icon: String,
    onClick: () -> Unit,
    background: Color,
    tint: Color,
    contentDescription: String? = null,
    iconSize: Dp = 18.dp,
    enabled: Boolean = true,
) {
    Box(
        Modifier
            .size(48.dp)
            .clip(CircleShape)
            .linkClickable(enabled = enabled, onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        Box(
            Modifier
                .size(36.dp)
                .clip(CircleShape)
                .background(background),
            contentAlignment = Alignment.Center,
        ) {
            TntIcon(name = icon, size = iconSize, tint = tint, contentDescription = contentDescription)
        }
    }
}

class AboveLeftPopupProvider(private val gapPx: Int = 16) : PopupPositionProvider {
    override fun calculatePosition(
        anchorBounds: IntRect,
        windowSize: IntSize,
        layoutDirection: LayoutDirection,
        popupContentSize: IntSize,
    ): IntOffset {
        val x = anchorBounds.left.coerceIn(8, (windowSize.width - popupContentSize.width - 8).coerceAtLeast(8))
        val y = (anchorBounds.top - popupContentSize.height - gapPx).coerceAtLeast(8)
        return IntOffset(x, y)
    }
}

class BelowLeftPopupProvider(private val gapPx: Int = 12) : PopupPositionProvider {
    override fun calculatePosition(
        anchorBounds: IntRect,
        windowSize: IntSize,
        layoutDirection: LayoutDirection,
        popupContentSize: IntSize,
    ): IntOffset {
        val x = anchorBounds.left.coerceIn(8, (windowSize.width - popupContentSize.width - 8).coerceAtLeast(8))
        val y = (anchorBounds.bottom + gapPx).coerceIn(8, (windowSize.height - popupContentSize.height - 8).coerceAtLeast(8))
        return IntOffset(x, y)
    }
}

private data class AttachOption(val source: String, val label: String, val icon: String)

@Composable
fun AttachActionButton(store: TntStore, target: ComposerTarget, iconSize: Dp = 18.dp) {
    val colors = LocalTntColors.current
    var open by remember { mutableStateOf(false) }
    val options = listOf(
        AttachOption("camera", stringResource(R.string.chat_input_image_sources_camera), "ai_snapshot"),
        AttachOption("photos", stringResource(R.string.chat_input_image_sources_photos), "image_outline"),
        AttachOption("files", stringResource(R.string.chat_input_image_sources_files), "ai_file_attachment"),
    )
    Box {
        ComposerActionSlot(
            icon = "add",
            onClick = { open = !open },
            background = colors.surfaceRaised,
            tint = colors.textPrimary,
            iconSize = iconSize,
            contentDescription = stringResource(R.string.chat_input_image_sources_files),
        )
        if (open) {
            Popup(
                popupPositionProvider = remember { AboveLeftPopupProvider() },
                onDismissRequest = { open = false },
                properties = PopupProperties(focusable = true),
            ) {
                Column(
                    Modifier
                        .width(176.dp)
                        .shadow(12.dp, RoundedCornerShape(12.dp))
                        .clip(RoundedCornerShape(12.dp))
                        .background(colors.surface)
                        .border(0.5.dp, colors.divider, RoundedCornerShape(12.dp)),
                ) {
                    options.forEach { option ->
                        Row(
                            Modifier
                                .fillMaxWidth()
                                .height(46.dp)
                                .linkClickable {
                                    open = false
                                    store.pickAttachmentFor(option.source, target)
                                }
                                .padding(horizontal = 16.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            TntIcon(name = option.icon, size = 20.dp, tint = colors.textPrimary)
                            Box(Modifier.width(12.dp))
                            TntText(
                                text = option.label,
                                style = TntType.body,
                                color = colors.textPrimary,
                                maxLines = 1,
                            )
                        }
                    }
                }
            }
        }
    }
}


private val SlashCommands = listOf(
    "/help" to "Show help",
    "/clear" to "Clear the conversation",
    "/compact" to "Compact conversation history",
    "/model" to "Switch model",
    "/agent" to "Switch agent",
    "/status" to "Show session status",
    "/stop" to "Stop the current turn",
    "/review" to "Review pending changes",
)

@Composable
fun SlashCommandPanel(draft: String, onPick: (String) -> Unit, modifier: Modifier = Modifier) {
    val colors = LocalTntColors.current
    if (!draft.startsWith("/") || draft.contains(" ") || draft.contains("\n")) return
    val query = draft.removePrefix("/").lowercase()
    val matches = SlashCommands.filter { it.first.removePrefix("/").startsWith(query) }
    if (matches.isEmpty()) return
    Column(
        modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(16.dp))
            .background(colors.surface)
            .border(0.5.dp, colors.inputBorder, RoundedCornerShape(16.dp))
            .heightIn(max = 152.dp)
            .verticalScroll(androidx.compose.foundation.rememberScrollState())
            .padding(6.dp),
    ) {
        matches.forEach { (cmd, desc) ->
            Row(
                Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(10.dp))
                    .linkClickable { onPick("$cmd ") }
                    .padding(horizontal = 12.dp, vertical = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                TntText(text = cmd, style = TntType.monoSmall, color = colors.textPrimary)
                Box(Modifier.width(10.dp))
                TntText(
                    text = desc,
                    style = TntType.bodySmall,
                    color = colors.textSecondary,
                    modifier = Modifier.weight(1f),
                    maxLines = 1,
                )
            }
        }
    }
}
