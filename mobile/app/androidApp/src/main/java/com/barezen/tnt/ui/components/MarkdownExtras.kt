package com.barezen.tnt.ui.components

import android.annotation.SuppressLint
import android.webkit.WebView
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.key
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import com.barezen.tnt.ui.theme.LocalTntColors
import com.barezen.tnt.ui.theme.TntType

/** 把文本转义成 HTML 安全内容。 */
private fun escapeHtml(text: String): String = text
    .replace("&", "&amp;")
    .replace("<", "&lt;")
    .replace(">", "&gt;")

/** Mermaid 图表：用 WebView 加载 mermaid.js 渲染。 */
@SuppressLint("SetJavaScriptEnabled")
@Composable
fun MermaidDiagram(code: String, modifier: Modifier = Modifier) {
    val colors = LocalTntColors.current
    val lines = code.trim().lines().size
    val height = (120 + lines * 22).coerceIn(140, 480).dp
    val html = """
        <html><head><meta name="viewport" content="width=device-width, initial-scale=1"></head>
        <body style="margin:0;background:transparent;">
        <pre class="mermaid" style="margin:0;background:transparent;">${escapeHtml(code)}</pre>
        <script src="https://cdn.jsdelivr.net/npm/mermaid@10/dist/mermaid.min.js"></script>
        <script>mermaid.initialize({startOnLoad:true, theme:'dark', securityLevel:'loose'});</script>
        </body></html>
    """.trimIndent()
    Box(
        Modifier
            .fillMaxWidth()
            .height(height)
            .clip(RoundedCornerShape(8.dp))
            .background(colors.snippetBackground)
            .border(1.dp, colors.divider, RoundedCornerShape(8.dp)),
    ) {
        key(code) {
            AndroidView(
                modifier = Modifier.fillMaxWidth().height(height),
                factory = { ctx ->
                    WebView(ctx).apply {
                        settings.javaScriptEnabled = true
                        settings.domStorageEnabled = true
                        setBackgroundColor(android.graphics.Color.TRANSPARENT)
                        loadDataWithBaseURL("https://cdn.jsdelivr.net", html, "text/html", "utf-8", null)
                    }
                },
            )
        }
    }
}

/** 数学公式：用 WebView 加载 KaTeX 自动渲染 $、$$ 定界符。 */
@SuppressLint("SetJavaScriptEnabled")
@Composable
fun LatexView(text: String, modifier: Modifier = Modifier) {
    val colors = LocalTntColors.current
    val html = """
        <html><head><meta name="viewport" content="width=device-width, initial-scale=1">
        <link rel="stylesheet" href="https://cdn.jsdelivr.net/npm/katex@0.16.9/dist/katex.min.css">
        <script defer src="https://cdn.jsdelivr.net/npm/katex@0.16.9/dist/katex.min.js"></script>
        <script defer src="https://cdn.jsdelivr.net/npm/katex@0.16.9/dist/contrib/auto-render.min.js"
          onload="renderMathInElement(document.body,{delimiters:[{left:'$$',right:'$$',display:true},{left:'\$',right:'\$',display:false},{left:'\\[',right:'\\]',display:true},{left:'\\(',right:'\\)',display:false}]});"></script>
        </head>
        <body style="margin:0;padding:4px;background:transparent;color:#E6E6E6;font-family:sans-serif;font-size:15px;line-height:1.5;">
        ${escapeHtml(text).replace("\n", "<br>")}
        </body></html>
    """.trimIndent()
    val height = (text.lines().size * 30 + 50).coerceIn(64, 420).dp
    key(text) {
        AndroidView(
            modifier = modifier.fillMaxWidth().height(height),
            factory = { ctx ->
                WebView(ctx).apply {
                    settings.javaScriptEnabled = true
                    setBackgroundColor(android.graphics.Color.TRANSPARENT)
                    loadDataWithBaseURL("https://cdn.jsdelivr.net", html, "text/html", "utf-8", null)
                }
            },
        )
    }
}

/** 判断文本里是否包含数学公式定界符。 */
fun containsMath(text: String): Boolean =
    text.contains("$$") || Regex("(?<!\\$)\\$[^$\\n]+\\$").containsMatchIn(text) ||
        text.contains("\\(") || text.contains("\\[")
