package com.barezen.tnt.ui

import android.content.Context
import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.barezen.tnt.ui.theme.LocalTntDark

private val iconCache = mutableMapOf<String, Int>()

fun resolveIconId(context: Context, name: String, variant: String): Int {
    val key = "$name|$variant"
    iconCache[key]?.let { return it }
    val candidates = listOf("${name}_${variant}", "${name}_gray_${variant}", name)
    var id = 0
    for (candidate in candidates) {
        id = context.resources.getIdentifier(candidate, "drawable", context.packageName)
        if (id != 0) break
    }
    iconCache[key] = id
    return id
}

@Composable
fun TntIcon(
    name: String,
    modifier: Modifier = Modifier,
    size: Dp = 16.dp,
    tint: Color? = null,
    contentDescription: String? = null,
) {
    val context = LocalContext.current
    val dark = LocalTntDark.current
    val variant = if (dark) "dark" else "light"
    val resId = remember(name, variant) { resolveIconId(context, name, variant) }
    if (resId != 0) {
        Image(
            painter = painterResource(resId),
            contentDescription = contentDescription,
            modifier = modifier.size(size),
            colorFilter = tint?.takeIf { !name.startsWith("os_") }?.let { ColorFilter.tint(it) },
            contentScale = ContentScale.Fit,
        )
    }
}

fun fileTypeIcon(path: String): String {
    val ext = path.substringAfterLast('.', "").lowercase()
    return when (ext) {
        "kt", "kts" -> "file_types_kotlin"
        "java" -> "file_types_java"
        "md", "markdown" -> "file_types_markdown"
        "json" -> "file_types_json"
        "xml" -> "file_types_xml"
        "yml", "yaml" -> "file_types_yml"
        "toml" -> "file_types_toml"
        "gradle" -> "file_types_gradle"
        "py" -> "file_types_python"
        "js", "mjs" -> "file_types_javascript"
        "ts", "tsx" -> "file_types_typescript"
        "tsx" -> "file_types_react"
        "go" -> "file_types_go"
        "rs" -> "file_types_rust"
        "swift" -> "file_types_swift"
        "c" -> "file_types_c"
        "h", "hpp" -> "file_types_header"
        "cpp", "cc" -> "file_types_cpp"
        "cs" -> "file_types_c_sharp"
        "rb" -> "file_types_ruby"
        "php" -> "file_types_php"
        "sh", "bash", "zsh" -> "file_types_shell"
        "sql" -> "file_types_database"
        "diff", "patch" -> "file_types_diff"
        "html" -> "file_types_html"
        "css" -> "file_types_css"
        "scss" -> "file_types_sass"
        "png", "jpg", "jpeg", "gif", "webp", "svg" -> "file_types_image"
        "pdf" -> "file_types_pdf"
        "zip", "gz", "tar" -> "file_types_zip"
        "txt", "log" -> "file_types_text"
        else -> "file_types_text"
    }
}

fun agentIconName(agentId: String, agents: List<com.barezen.tnt.model.AgentInfo>): String {
    return agents.firstOrNull { it.id == agentId }?.icon ?: "ai_agent"
}
