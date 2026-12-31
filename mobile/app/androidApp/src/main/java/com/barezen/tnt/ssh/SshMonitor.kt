package com.barezen.tnt.ssh

// 手机本地 SSH 监控：主机配置与凭证只存在本机（凭证由 Android Keystore 加密），不经过 TNT 服务端。

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import com.jcraft.jsch.ChannelExec
import com.jcraft.jsch.JSch
import com.jcraft.jsch.Session
import kotlinx.serialization.Serializable
import kotlinx.serialization.decodeFromString
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import java.security.KeyStore
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/** 用户私有主机配置（不含凭证）。 */
@Serializable
data class SshHost(
    val id: String,
    val name: String,
    val host: String,
    val port: Int = 22,
    val username: String,
    val authType: String = "password",
)

/** 一次采集的结果。 */
data class SshMetrics(
    val os: String = "",
    val uptimeSecs: Long = 0L,
    val load1: Float = 0f,
    val load5: Float = 0f,
    val load15: Float = 0f,
    val memTotalKb: Long = 0L,
    val memUsedKb: Long = 0L,
    val diskTotalKb: Long = 0L,
    val diskUsedKb: Long = 0L,
    val netRxBytes: Long = 0L,
    val netTxBytes: Long = 0L,
    val cpuPercent: Float = 0f,
)

/** 一条历史采样：时间戳、CPU/内存/磁盘百分比与网络上下行速率（字节/秒）。 */
@Serializable
data class SshSample(
    val t: Long = 0L,
    val cpu: Float = 0f,
    val mem: Float = 0f,
    val disk: Float = 0f,
    val rx: Long = 0L,
    val tx: Long = 0L,
)

/** 单台主机保留的历史采样条数。 */
const val SSH_HISTORY_LIMIT = 60

/** 追加一条采样并只保留最近 [limit] 条。 */
fun appendSshHistory(existing: List<SshSample>, sample: SshSample, limit: Int = SSH_HISTORY_LIMIT): List<SshSample> =
    (existing + sample).takeLast(limit)

/** 主机在界面上的实时状态：最近一次指标、采样时间、网速、加载与错误。 */
data class SshHostData(
    val metrics: SshMetrics? = null,
    val sampledAt: Long = 0L,
    val rxRate: Long = 0L,
    val txRate: Long = 0L,
    val loading: Boolean = false,
    val error: String? = null,
)

/** 主机配置与凭证的本地存储：配置存偏好，凭证用 Keystore AES-GCM 加密后存储。 */
class SshHostRepository(context: Context) {
    private val prefs = context.applicationContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
    private val json = Json { ignoreUnknownKeys = true; encodeDefaults = true }

    fun list(): List<SshHost> {
        val raw = prefs.getString(KEY_HOSTS, null) ?: return emptyList()
        return runCatching { json.decodeFromString<List<SshHost>>(raw) }.getOrDefault(emptyList())
    }

    fun add(host: SshHost, secret: String) {
        val hosts = list() .filterNot { it.id == host.id } + host
        prefs.edit().putString(KEY_HOSTS, json.encodeToString(hosts)).apply()
        prefs.edit().putString(secretKey(host.id), encrypt(secret)).apply()
    }

    fun remove(hostId: String) {
        val hosts = list().filterNot { it.id == hostId }
        prefs.edit().putString(KEY_HOSTS, json.encodeToString(hosts)).apply()
        prefs.edit().remove(secretKey(hostId)).apply()
        prefs.edit().remove(historyKey(hostId)).apply()
    }

    /** 读取主机最近的历史采样。 */
    fun history(hostId: String): List<SshSample> {
        val raw = prefs.getString(historyKey(hostId), null) ?: return emptyList()
        return runCatching { json.decodeFromString<List<SshSample>>(raw) }.getOrDefault(emptyList())
    }

    /** 追加一条历史采样并返回更新后的列表。 */
    fun appendHistory(hostId: String, sample: SshSample): List<SshSample> {
        val updated = appendSshHistory(history(hostId), sample)
        prefs.edit().putString(historyKey(hostId), json.encodeToString(updated)).apply()
        return updated
    }

    fun secret(hostId: String): String? {
        val stored = prefs.getString(secretKey(hostId), null) ?: return null
        return runCatching { decrypt(stored) }.getOrNull()
    }

    private fun encrypt(plain: String): String {
        val cipher = Cipher.getInstance(TRANSFORMATION)
        cipher.init(Cipher.ENCRYPT_MODE, androidKey())
        val iv = cipher.iv
        val body = cipher.doFinal(plain.toByteArray(Charsets.UTF_8))
        return Base64.encodeToString(iv + body, Base64.NO_WRAP)
    }

    private fun decrypt(encoded: String): String {
        val blob = Base64.decode(encoded, Base64.NO_WRAP)
        val cipher = Cipher.getInstance(TRANSFORMATION)
        cipher.init(Cipher.DECRYPT_MODE, androidKey(), GCMParameterSpec(128, blob, 0, IV_SIZE))
        return String(cipher.doFinal(blob, IV_SIZE, blob.size - IV_SIZE), Charsets.UTF_8)
    }

    @Synchronized
    private fun androidKey(): SecretKey {
        val keyStore = KeyStore.getInstance(ANDROID_KEYSTORE).apply { load(null) }
        (keyStore.getKey(KEY_ALIAS, null) as? SecretKey)?.let { return it }
        val generator = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, ANDROID_KEYSTORE)
        generator.init(
            KeyGenParameterSpec.Builder(KEY_ALIAS, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                .build(),
        )
        return generator.generateKey()
    }

    private fun secretKey(hostId: String) = "secret_$hostId"

    private fun historyKey(hostId: String) = "history_$hostId"

    companion object {
        private const val PREFS_NAME = "tnt_ssh"
        private const val KEY_HOSTS = "hosts"
        private const val ANDROID_KEYSTORE = "AndroidKeyStore"
        private const val KEY_ALIAS = "tnt_ssh_credentials"
        private const val TRANSFORMATION = "AES/GCM/NoPadding"
        private const val IV_SIZE = 12
    }
}

/** 通过 SSH 在远端执行一条采集脚本并解析指标。 */
object SshCollector {
    // 单次执行同时取 uptime、负载、内存、根分区磁盘、网络计数与 0.2s CPU 采样。
    private const val SCRIPT =
        "u=\$(cut -d' ' -f1 /proc/uptime); " +
            "l=\$(cut -d' ' -f1-3 /proc/loadavg); " +
            "mt=\$(awk '/^MemTotal:/{print \$2}' /proc/meminfo); " +
            "ma=\$(awk '/^MemAvailable:/{print \$2}' /proc/meminfo); " +
            "mf=\$(awk '/^MemFree:/{print \$2}' /proc/meminfo); " +
            "d=\$(df -kP / | awk 'NR==2{print \$2\" \"\$3}'); " +
            "rx=\$(awk -F'[: ]+' 'NR>2{s+=\$2} END{print s+0}' /proc/net/dev); " +
            "tx=\$(awk -F'[: ]+' 'NR>2{s+=\$10} END{print s+0}' /proc/net/dev); " +
            "c1=\$(awk '/^cpu /{print \$2+\$3+\$4+\$5+\$6+\$7+\$8, \$5+\$6}' /proc/stat); " +
            "sleep 0.2; " +
            "c2=\$(awk '/^cpu /{print \$2+\$3+\$4+\$5+\$6+\$7+\$8, \$5+\$6}' /proc/stat); " +
            "os=\$(uname -sr); " +
            "echo \"uptime=\$u\"; echo \"load=\$l\"; echo \"mem_total=\$mt\"; echo \"mem_avail=\$ma\"; " +
            "echo \"mem_free=\$mf\"; echo \"disk=\$d\"; echo \"net_rx=\$rx\"; echo \"net_tx=\$tx\"; " +
            "echo \"cpu1=\$c1\"; echo \"cpu2=\$c2\"; echo \"os=\$os\""

    fun collect(host: SshHost, secret: String): SshMetrics {
        val jsch = JSch()
        if (host.authType == "key") {
            jsch.addIdentity("tnt-key", secret.toByteArray(Charsets.UTF_8), null, null)
        }
        val session: Session = jsch.getSession(host.username, host.host, host.port)
        if (host.authType != "key") {
            session.setPassword(secret)
        }
        // shortcut: 首次连接不校验主机指纹，后续可加入 known_hosts 固定指纹校验
        session.setConfig("StrictHostKeyChecking", "no")
        session.setConfig(
            "PreferredAuthentications",
            if (host.authType == "key") "publickey" else "password,keyboard-interactive",
        )
        session.timeout = CONNECT_TIMEOUT_MS
        session.connect(CONNECT_TIMEOUT_MS)
        var channel: ChannelExec? = null
        try {
            channel = session.openChannel("exec") as ChannelExec
            channel.setCommand(SCRIPT)
            channel.setInputStream(null)
            val err = java.io.ByteArrayOutputStream()
            channel.setErrStream(err)
            val input = channel.inputStream
            channel.connect(CONNECT_TIMEOUT_MS)
            val output = input.bufferedReader().use { it.readText() }
            if (channel.exitStatus != 0 && output.isBlank()) {
                throw IllegalStateException(err.toString(Charsets.UTF_8.name()).trim().ifBlank { "SSH command failed" })
            }
            return parseSshMetrics(output)
        } finally {
            runCatching { channel?.disconnect() }
            runCatching { session.disconnect() }
        }
    }

    private const val CONNECT_TIMEOUT_MS = 10_000
}

/** 解析采集脚本输出的 key=value 文本。 */
fun parseSshMetrics(output: String): SshMetrics {
    val values = output.lineSequence().mapNotNull { line ->
        val sep = line.indexOf('=')
        if (sep <= 0) null else line.substring(0, sep).trim() to line.substring(sep + 1).trim()
    }.toMap()
    fun number(key: String): Long = values[key]?.trim()?.toLongOrNull() ?: 0L
    val load = values["load"]?.split(' ')?.mapNotNull { it.toFloatOrNull() }.orEmpty()
    val disk = values["disk"]?.split(' ')?.mapNotNull { it.toLongOrNull() }.orEmpty()
    val memTotal = number("mem_total")
    val memAvail = number("mem_avail").takeIf { it > 0 } ?: number("mem_free")
    val (cpuTotal1, cpuIdle1) = parseCpuSample(values["cpu1"])
    val (cpuTotal2, cpuIdle2) = parseCpuSample(values["cpu2"])
    val totalDelta = cpuTotal2 - cpuTotal1
    val idleDelta = cpuIdle2 - cpuIdle1
    val cpu = if (totalDelta > 0) ((totalDelta - idleDelta).toDouble() / totalDelta * 100.0).toFloat().coerceIn(0f, 100f) else 0f
    return SshMetrics(
        os = values["os"].orEmpty(),
        uptimeSecs = values["uptime"]?.toDoubleOrNull()?.toLong() ?: 0L,
        load1 = load.getOrElse(0) { 0f },
        load5 = load.getOrElse(1) { 0f },
        load15 = load.getOrElse(2) { 0f },
        memTotalKb = memTotal,
        memUsedKb = (memTotal - memAvail).coerceAtLeast(0L),
        diskTotalKb = disk.getOrElse(0) { 0L },
        diskUsedKb = disk.getOrElse(1) { 0L },
        netRxBytes = number("net_rx"),
        netTxBytes = number("net_tx"),
        cpuPercent = cpu,
    )
}

private fun parseCpuSample(raw: String?): Pair<Long, Long> {
    val parts = raw?.trim()?.split(' ', '\t')?.filter { it.isNotBlank() }.orEmpty()
    return (parts.getOrNull(0)?.toLongOrNull() ?: 0L) to (parts.getOrNull(1)?.toLongOrNull() ?: 0L)
}
