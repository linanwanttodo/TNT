package com.barezen.tnt.ui.screens

// 反馈页面：填写并提交用户反馈，提交后展示成功状态。

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.barezen.tnt.R
import com.barezen.tnt.store.TntStore
import com.barezen.tnt.ui.TntIcon
import com.barezen.tnt.ui.components.TntButton
import com.barezen.tnt.ui.components.TntSpacer
import com.barezen.tnt.ui.components.TntText
import com.barezen.tnt.ui.components.TntTopBar
import com.barezen.tnt.ui.theme.TntType
import com.barezen.tnt.ui.theme.LocalTntColors
import kotlinx.coroutines.launch

@Composable
/** 反馈表单页：输入反馈文本并发送，展示发送中、成功或仅本地保存状态。 */
fun FeedbackScreen(store: TntStore) {
    val colors = LocalTntColors.current
    val scope = rememberCoroutineScope()
    // 本地表单状态：输入内容、发送中、已发送以及是否仅本地保存。
    var comment by rememberSaveable { mutableStateOf("") }
    var sending by remember { mutableStateOf(false) }
    var sent by remember { mutableStateOf(false) }
    var localOnly by remember { mutableStateOf(false) }

    // 页面布局：顶部栏 + 成功页或表单。
    Column(Modifier.fillMaxSize()) {
        TntTopBar(
            title = stringResource(R.string.send_feedback_title),
            onBack = { store.back() },
            backContentDescription = stringResource(R.string.page_header_back),
        )
        // 已发送后显示成功提示、本地保存提示和关闭按钮。
        if (sent) {
            Column(
                Modifier
                    .weight(1f)
                    .fillMaxWidth()
                    .padding(horizontal = 24.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.Center,
            ) {
                Box(
                    Modifier
                        .clip(RoundedCornerShape(50))
                        .background(colors.successSoft)
                        .padding(16.dp),
                ) {
                    TntIcon("checkmark", size = 28.dp, tint = colors.success)
                }
                TntSpacer(height = 16.dp)
                TntText(
                    text = stringResource(R.string.send_feedback_host_sent),
                    style = TntType.bodyMedium,
                    color = colors.textPrimary,
                    textAlign = TextAlign.Center,
                )
                if (localOnly) {
                    TntSpacer(height = 8.dp)
                    TntText(
                        text = stringResource(R.string.feedback_saved_locally),
                        style = TntType.bodySmall,
                        color = colors.textSecondary,
                        textAlign = TextAlign.Center,
                    )
                }
                TntSpacer(height = 20.dp)
                TntButton(
                    text = stringResource(R.string.send_feedback_close),
                    onClick = { store.back() },
                    style = com.barezen.tnt.ui.components.TntButtonStyle.Secondary,
                )
            }
        // 未发送时显示可滚动的反馈输入表单。
        } else {
            Column(
                Modifier
                    .weight(1f)
                    .fillMaxWidth()
                    .verticalScroll(rememberScrollState())
                    .padding(horizontal = 16.dp, vertical = 12.dp),
            ) {
                TntText(
                    text = stringResource(R.string.send_feedback_hint),
                    style = TntType.bodyMedium,
                    color = colors.textPrimary,
                )
                TntSpacer(height = 10.dp)
                Box(
                    Modifier
                        .fillMaxWidth()
                        .heightIn(min = 160.dp)
                        .clip(RoundedCornerShape(12.dp))
                        .background(colors.surface)
                        .border(1.dp, colors.inputBorder, RoundedCornerShape(12.dp))
                        .padding(12.dp),
                ) {
                    // 多行反馈输入框，空时显示占位提示。
                    BasicTextField(
                        value = comment,
                        onValueChange = { comment = it },
                        textStyle = TntType.bodySmall.copy(color = colors.textPrimary),
                        cursorBrush = SolidColor(colors.accent),
                        modifier = Modifier.fillMaxWidth().heightIn(min = 136.dp),
                        decorationBox = { inner ->
                            Box {
                                if (comment.isEmpty()) {
                                    TntText(
                                        text = stringResource(R.string.feedback_comment_hint),
                                        style = TntType.bodySmall,
                                        color = colors.textTertiary,
                                    )
                                }
                                inner()
                            }
                        },
                    )
                }
                TntSpacer(height = 16.dp)
                // 发送按钮：校验非空且未在发送中，协程调用状态存储提交反馈。
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End) {
                    TntButton(
                        text = stringResource(if (sending) R.string.feedback_sending else R.string.feedback_send),
                        onClick = {
                            val text = comment.trim()
                            if (text.isEmpty() || sending) return@TntButton
                            sending = true
                            // 根据发送结果显示仅本地保存提示。
                            scope.launch {
                                val ok = store.sendFeedback(text)
                                sending = false
                                localOnly = !ok
                                sent = true
                            }
                        },
                        enabled = comment.isNotBlank() && !sending,
                    )
                }
                TntSpacer(height = 16.dp)
                TntText(
                    text = stringResource(R.string.send_feedback_legal_system_information),
                    style = TntType.labelSmall,
                    color = colors.textTertiary,
                )
            }
        }
    }
}
