package com.barezen.tnt.ui.components

import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.barezen.tnt.R
import com.barezen.tnt.store.TntStore
import com.barezen.tnt.ui.theme.TntType
import com.barezen.tnt.ui.theme.LocalTntColors
import kotlin.math.abs
import kotlin.math.sin

@Composable
fun VoiceCaptureRow(store: TntStore, modifier: Modifier = Modifier) {
    val voice = store.state.voice
    val colors = LocalTntColors.current
    if (voice.transcribing) {
        Row(
            modifier = modifier.fillMaxWidth().height(56.dp).padding(horizontal = 16.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Spinner(size = 16.dp, color = colors.accent)
            TntSpacer(width = 8.dp)
            TntText(
                text = stringResource(R.string.chat_input_transcribing),
                style = TntType.body,
                color = colors.textSecondary,
                modifier = Modifier.weight(1f),
                maxLines = 1,
            )
        }
        return
    }
    Row(
        modifier = modifier.fillMaxWidth().height(48.dp).padding(horizontal = 0.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        ComposerActionSlot(
            icon = "close",
            onClick = { store.cancelVoice() },
            background = colors.surfaceRaised,
            tint = colors.textPrimary,
            iconSize = 16.dp,
            contentDescription = stringResource(R.string.chat_input_buttons_discard_recording),
        )
        VoiceWaveform(Modifier.weight(1f).padding(horizontal = 4.dp))
        ComposerActionSlot(
            icon = "ai_stop",
            onClick = { store.stopVoice() },
            background = colors.surfaceRaised,
            tint = colors.textPrimary,
            iconSize = 16.dp,
            contentDescription = stringResource(R.string.chat_input_buttons_stop_recording),
        )
        ComposerActionSlot(
            icon = "arrow_up",
            onClick = { store.stopVoice() },
            background = colors.accent,
            tint = colors.onAccent,
            iconSize = 16.dp,
            contentDescription = stringResource(R.string.chat_input_buttons_send_voice),
        )
    }
}

@Composable
private fun VoiceWaveform(modifier: Modifier = Modifier) {
    val colors = LocalTntColors.current
    val transition = rememberInfiniteTransition(label = "voiceWave")
    val phase by transition.animateFloat(
        initialValue = 0f,
        targetValue = 1f,
        animationSpec = infiniteRepeatable(tween(durationMillis = 1400, easing = LinearEasing), RepeatMode.Restart),
        label = "phase",
    )
    Canvas(modifier.height(36.dp)) {
        val barWidth = 1.5.dp.toPx()
        val gap = 2.5.dp.toPx()
        val slot = barWidth + gap
        val count = ((size.width) / slot).toInt().coerceAtLeast(1)
        val centerY = size.height / 2f
        val maxHalf = size.height * 0.42f
        val mid = (count - 1) / 2f
        for (i in 0 until count) {
            val distance = abs(i - mid) / mid.coerceAtLeast(1f)
            val envelope = (1f - distance * 0.75f).coerceAtLeast(0.15f)
            val wobble = 0.35f + 0.65f * abs(sin((phase * 2f * Math.PI + i * 0.55f).toDouble()).toFloat())
            val half = maxHalf * envelope * wobble
            val x = i * slot
            drawRoundRect(
                color = colors.accent,
                topLeft = Offset(x, centerY - half),
                size = Size(barWidth, half * 2f),
                cornerRadius = CornerRadius(barWidth / 2f),
            )
        }
    }
}
