package com.barezen.tnt.protocol

// 端到端加密实现：与 Go 端 `internal/e2ee` 一致的 Noise XX 握手与 ChaCha20-Poly1305 传输加密。

import java.io.InputStream
import java.io.OutputStream
import java.security.GeneralSecurityException
import java.security.KeyFactory
import java.security.KeyPair
import java.security.KeyPairGenerator
import java.security.MessageDigest
import java.security.PrivateKey
import java.security.PublicKey
import java.security.spec.X509EncodedKeySpec
import java.util.Base64
import javax.crypto.Cipher
import javax.crypto.KeyAgreement
import javax.crypto.Mac
import javax.crypto.spec.IvParameterSpec
import javax.crypto.spec.SecretKeySpec

/** 端到端加密异常。 */
class E2eeException(message: String, cause: Throwable? = null) : Exception(message, cause)

/** 自检结果：整体是否通过以及握手、传输、篡改检测各自结果与详情。 */
data class E2eeSelfTestResult(
    val ok: Boolean,
    val handshakeOk: Boolean,
    val transportOk: Boolean,
    val tamperDetected: Boolean,
    val detail: String,
)

/**
 * Noise XX 握手与传输加密，与 Go 端 `internal/e2ee` 包保持一致：
 * Noise_XX_25519_ChaChaPoly_SHA256，握手帧为两字节大端长度，传输帧为四字节大端长度。
 *
 * X25519 需要 API 31+（Android 12），ChaCha20-Poly1305 由 JCA 提供。
 */
/** 端到端加密入口：密钥生成、导入导出与自检。 */
object E2eeChannel {
    const val PROTOCOL_NAME = "Noise_XX_25519_ChaChaPoly_SHA256"
    const val MAX_HANDSHAKE_FRAME = 4096
    const val MAX_TRANSPORT_FRAME = 1 shl 20
    internal const val TAG_SIZE = 16

    private val X25519_SPKI_PREFIX = byteArrayOf(
        0x30, 0x2a, 0x30, 0x05, 0x06, 0x03, 0x2b, 0x65, 0x6e, 0x03, 0x21, 0x00,
    )

    /** 生成 X25519 临时密钥对。 */
    fun generateKeyPair(): KeyPair = try {
        KeyPairGenerator.getInstance("X25519").generateKeyPair()
    } catch (e: GeneralSecurityException) {
        throw E2eeException("X25519 key generation unavailable", e)
    }

    /** 从 X.509 SubjectPublicKeyInfo 编码中提取原始 32 字节 X25519 公钥。 */
    fun publicKeyRaw(publicKey: PublicKey): ByteArray {
        val encoded = publicKey.encoded
        if (encoded.size != X25519_SPKI_PREFIX.size + 32) {
            throw E2eeException("unexpected X25519 public key encoding (${encoded.size} bytes)")
        }
        for (i in X25519_SPKI_PREFIX.indices) {
            if (encoded[i] != X25519_SPKI_PREFIX[i]) {
                throw E2eeException("unexpected X25519 public key prefix")
            }
        }
        return encoded.copyOfRange(X25519_SPKI_PREFIX.size, encoded.size)
    }

    /** 将原始 32 字节 X25519 公钥包装为 [PublicKey]。 */
    fun importPublicKeyRaw(raw: ByteArray): PublicKey {
        if (raw.size != 32) throw E2eeException("X25519 public key must be 32 bytes")
        val encoded = X25519_SPKI_PREFIX + raw
        return try {
            KeyFactory.getInstance("X25519").generatePublic(X509EncodedKeySpec(encoded))
        } catch (e: GeneralSecurityException) {
            throw E2eeException("invalid X25519 public key", e)
        }
    }

    /** 将公钥编码为 Base64 字符串。 */
    fun publicKeyBase64(publicKey: PublicKey): String =
        Base64.getEncoder().encodeToString(publicKeyRaw(publicKey))

    /** 解析 Base64 公钥字符串。 */
    fun parsePublicKeyBase64(text: String): PublicKey {
        val raw = try {
            Base64.getDecoder().decode(text.trim())
        } catch (e: IllegalArgumentException) {
            throw E2eeException("invalid base64 public key", e)
        }
        return importPublicKeyRaw(raw)
    }

    /** 执行 X25519 密钥交换并返回共享密钥。 */
    internal fun dh(privateKey: PrivateKey, remotePublicRaw: ByteArray): ByteArray {
        val remote = importPublicKeyRaw(remotePublicRaw)
        return try {
            val agreement = KeyAgreement.getInstance("X25519")
            agreement.init(privateKey)
            agreement.doPhase(remote, true)
            agreement.generateSecret()
        } catch (e: GeneralSecurityException) {
            throw E2eeException("X25519 key agreement failed", e)
        }
    }

    /**
     * 在内存中执行完整握手、双向加密消息往返，
     * 并验证被篡改的握手帧和传输帧会被拒绝。
     * 可在 JVM 单元测试或调试页面中安全调用。
     */
    fun selfTest(): E2eeSelfTestResult {
        var handshakeOk = false
        var transportOk = false
        var tamperDetected = false
        return try {
            // 生成双方静态密钥并完成 Noise XX 三步握手。
            val initiatorKey = generateKeyPair()
            val responderKey = generateKeyPair()

            val initiator = E2eeHandshake(initiatorKey, initiator = true)
            val responder = E2eeHandshake(responderKey, initiator = false)
            val m1 = initiator.write()
            responder.read(m1)
            val m2 = responder.write()
            initiator.read(m2)
            val m3 = initiator.write()
            responder.read(m3)

            val initiatorSession = initiator.toSession()
            val responderSession = responder.toSession()
            // 校验双方推导出的远端静态公钥一致。
            handshakeOk =
                initiatorSession.remoteStaticKey().contentEquals(publicKeyRaw(responderKey.public)) &&
                responderSession.remoteStaticKey().contentEquals(publicKeyRaw(initiatorKey.public))

            // 双向各加密一条消息并校验解密结果与 nonce 计数。
            val plaintext = "tnt e2ee self-test".toByteArray(Charsets.UTF_8)
            val ciphertext = initiatorSession.encrypt(plaintext)
            val decrypted = responderSession.decrypt(ciphertext)
            val replyText = "relay reply".toByteArray(Charsets.UTF_8)
            val replyCiphertext = responderSession.encrypt(replyText)
            val reply = initiatorSession.decrypt(replyCiphertext)
            transportOk =
                decrypted.contentEquals(plaintext) &&
                reply.contentEquals(replyText) &&
                initiatorSession.sendNonce == 1L &&
                initiatorSession.recvNonce == 1L &&
                responderSession.sendNonce == 1L &&
                responderSession.recvNonce == 1L

            // 翻转传输密文中的一个比特，确认解密会失败。
            val tampered = ciphertext.copyOf()
            tampered[tampered.size / 2] = (tampered[tampered.size / 2].toInt() xor 0x80).toByte()
            val transportTamperRejected = try {
                responderSession.decrypt(tampered)
                false
            } catch (e: E2eeException) {
                true
            }

            // 单独执行一次握手并篡改响应消息，确认握手校验失败。
            val tamperInitiator = E2eeHandshake(initiatorKey, initiator = true)
            val tamperResponder = E2eeHandshake(responderKey, initiator = false)
            tamperResponder.read(tamperInitiator.write())
            val badResponderMessage = tamperResponder.write()
            badResponderMessage[badResponderMessage.size - 1] =
                (badResponderMessage[badResponderMessage.size - 1].toInt() xor 0x01).toByte()
            val handshakeTamperRejected = try {
                tamperInitiator.read(badResponderMessage)
                false
            } catch (e: E2eeException) {
                true
            }
            tamperDetected = transportTamperRejected && handshakeTamperRejected

            // 汇总各项结果。
            val ok = handshakeOk && transportOk && tamperDetected
            E2eeSelfTestResult(
                ok = ok,
                handshakeOk = handshakeOk,
                transportOk = transportOk,
                tamperDetected = tamperDetected,
                detail = if (ok) "ok" else "handshake=$handshakeOk transport=$transportOk tamper=$tamperDetected",
            )
        // 出现异常时返回失败详情。
        } catch (e: Exception) {
            E2eeSelfTestResult(
                ok = false,
                handshakeOk = handshakeOk,
                transportOk = transportOk,
                tamperDetected = tamperDetected,
                detail = "${e.javaClass.simpleName}: ${e.message}",
            )
        }
    }
}

/** Noise 对称状态：维护握手哈希、链密钥、临时密钥与 nonce。 */
internal class SymmetricState {
    val h = ByteArray(32)
    val ck = ByteArray(32)
    private val k = ByteArray(32)
    private var hasKey = false
    private var n = 0L

    // 用协议名称初始化握手哈希和链密钥。
    init {
        val name = E2eeChannel.PROTOCOL_NAME.toByteArray(Charsets.US_ASCII)
        if (name.size <= 32) {
            name.copyInto(h)
        } else {
            sha256(name).copyInto(h)
        }
        h.copyInto(ck)
    }

    /** 将数据混入握手哈希。 */
    fun mixHash(data: ByteArray) {
        val digest = MessageDigest.getInstance("SHA-256")
        digest.update(h)
        digest.update(data)
        digest.digest().copyInto(h)
    }

    /** 通过 HKDF 从链密钥派生新的链密钥与加密密钥并重置 nonce。 */
    fun mixKey(ikm: ByteArray) {
        val (t1, t2) = hkdf2(ck, ikm)
        t1.copyInto(ck)
        t2.copyInto(k)
        hasKey = true
        n = 0L
    }

    /** 有密钥时 AEAD 加密并递增 nonce，然后更新握手哈希。 */
    fun encryptAndHash(plaintext: ByteArray): ByteArray {
        val ciphertext = if (hasKey) {
            if (n == -1L) throw E2eeException("nonce exhausted")
            aeadEncrypt(k, nonceBytes(n), h, plaintext).also { n++ }
        } else {
            plaintext.copyOf()
        }
        mixHash(ciphertext)
        return ciphertext
    }

    /** 有密钥时 AEAD 解密并递增 nonce，失败时抛出异常，然后更新握手哈希。 */
    fun decryptAndHash(ciphertext: ByteArray): ByteArray {
        val plaintext = if (hasKey) {
            if (n == -1L) throw E2eeException("nonce exhausted")
            if (ciphertext.size < E2eeChannel.TAG_SIZE) throw E2eeException("decryption failed")
            aeadDecrypt(k, nonceBytes(n), h, ciphertext).also { n++ }
        } else {
            ciphertext.copyOf()
        }
        mixHash(ciphertext)
        return plaintext
    }
}

/** Noise XX 握手状态机（发起方或响应方）。 */
class E2eeHandshake(private val local: KeyPair, val initiator: Boolean) {
    // 本地密钥、对称状态以及远端临时/静态公钥等握手中间状态。
    private val sym = SymmetricState()
    private val localPublic = E2eeChannel.publicKeyRaw(local.public)
    private var ephemeral: KeyPair? = null
    private var remoteEphemeral = ByteArray(0)
    private var remoteStatic: ByteArray? = null
    private var outgoing = 0
    private var incoming = 0

    /** 握手是否已完成（双向消息数满足要求）。 */
    val isComplete: Boolean
        get() = if (initiator) outgoing == 2 && incoming == 1 else outgoing == 1 && incoming == 2

    /** 返回远端静态公钥副本，未获取时抛出异常。 */
    fun remoteStaticKey(): ByteArray =
        (remoteStatic ?: throw E2eeException("remote static key not available")).copyOf()

    /** 生成下一条握手消息并推进状态机。 */
    fun write(): ByteArray {
        if (isComplete) throw E2eeException("handshake already complete")
        if (initiator) {
            // 发起方：先发送临时公钥，再发送加密后的静态公钥。
            return when (outgoing) {
                0 -> {
                    val pair = E2eeChannel.generateKeyPair()
                    ephemeral = pair
                    val e = E2eeChannel.publicKeyRaw(pair.public)
                    sym.mixHash(e)
                    outgoing = 1
                    e
                }
                1 -> {
                    if (incoming != 1) throw E2eeException("handshake out of order")
                    if (ephemeral == null) throw E2eeException("missing ephemeral key")
                    val encrypted = sym.encryptAndHash(localPublic)
                    val se = E2eeChannel.dh(local.private, remoteEphemeral)
                    sym.mixKey(se)
                    outgoing = 2
                    encrypted
                }
                else -> throw E2eeException("unexpected initiator handshake message")
            }
        }
        // 响应方：发送临时公钥与加密后的静态公钥，并混合 ee/es 密钥。
        return when (outgoing) {
            0 -> {
                if (remoteEphemeral.isEmpty()) throw E2eeException("handshake out of order")
                val pair = E2eeChannel.generateKeyPair()
                ephemeral = pair
                val e = E2eeChannel.publicKeyRaw(pair.public)
                sym.mixHash(e)
                val ee = E2eeChannel.dh(pair.private, remoteEphemeral)
                sym.mixKey(ee)
                val encrypted = sym.encryptAndHash(localPublic)
                val es = E2eeChannel.dh(local.private, remoteEphemeral)
                sym.mixKey(es)
                outgoing = 1
                e + encrypted
            }
            else -> throw E2eeException("unexpected responder handshake message")
        }
    }

    /** 处理收到的一条握手消息并推进状态机。 */
    fun read(message: ByteArray) {
        if (isComplete) throw E2eeException("handshake already complete")
        // 发起方读取响应方的第二条消息：校验长度、混合密钥并解密静态公钥。
        if (initiator) {
            if (incoming != 0 || outgoing != 1) throw E2eeException("handshake out of order")
            if (message.size != 32 + 32 + E2eeChannel.TAG_SIZE) {
                throw E2eeException("invalid responder message length ${message.size}")
            }
            val eph = ephemeral ?: throw E2eeException("missing ephemeral key")
            val remoteE = message.copyOfRange(0, 32)
            val encryptedStatic = message.copyOfRange(32, message.size)
            sym.mixHash(remoteE)
            val ee = E2eeChannel.dh(eph.private, remoteE)
            sym.mixKey(ee)
            val staticPlain = sym.decryptAndHash(encryptedStatic)
            if (staticPlain.size != 32) throw E2eeException("invalid static key length")
            remoteStatic = staticPlain
            remoteEphemeral = remoteE
            val es = E2eeChannel.dh(eph.private, staticPlain)
            sym.mixKey(es)
            incoming = 1
            return
        }
        when (incoming) {
            // 响应方先读取发起方临时公钥，再读取并解密其静态公钥。
            0 -> {
                if (outgoing != 0) throw E2eeException("handshake out of order")
                if (message.size != 32) throw E2eeException("invalid initiator message length ${message.size}")
                sym.mixHash(message)
                remoteEphemeral = message.copyOf()
                incoming = 1
            }
            1 -> {
                if (outgoing != 1) throw E2eeException("handshake out of order")
                if (message.size != 32 + E2eeChannel.TAG_SIZE) {
                    throw E2eeException("invalid initiator static message length ${message.size}")
                }
                val eph = ephemeral ?: throw E2eeException("missing ephemeral key")
                val staticPlain = sym.decryptAndHash(message)
                if (staticPlain.size != 32) throw E2eeException("invalid static key length")
                remoteStatic = staticPlain
                val se = E2eeChannel.dh(eph.private, staticPlain)
                sym.mixKey(se)
                incoming = 2
            }
            else -> throw E2eeException("unexpected initiator handshake message")
        }
    }

    /** 以两字节大端帧写入下一条握手消息。 */
    fun writeFrame(out: OutputStream) {
        writeFrame2(out, write())
    }

    /** 读取一帧握手消息并处理。 */
    fun readFrame(input: InputStream) {
        read(readFrame2(input, E2eeChannel.MAX_HANDSHAKE_FRAME))
    }

    /** 握手完成后派生发送/接收密钥并生成传输会话（发起方与响应方密钥顺序相反）。 */
    fun toSession(): E2eeSession {
        if (!isComplete) throw E2eeException("handshake incomplete")
        val remote = remoteStatic ?: throw E2eeException("remote static key not available")
        val (k1, k2) = hkdf2(sym.ck, ByteArray(0))
        return if (initiator) {
            E2eeSession(k1, k2, remote)
        } else {
            E2eeSession(k2, k1, remote)
        }
    }
}

/** 传输会话：维护收发密钥与 nonce，按四字节大端帧加解密消息。 */
class E2eeSession internal constructor(
    private val sendKey: ByteArray,
    private val recvKey: ByteArray,
    private val remoteStatic: ByteArray,
) {
    var sendNonce: Long = 0L
        private set
    var recvNonce: Long = 0L
        private set

    /** 返回远端静态公钥的副本。 */
    fun remoteStaticKey(): ByteArray = remoteStatic.copyOf()

    /** 使用发送密钥加密明文并递增发送 nonce。 */
    fun encrypt(plaintext: ByteArray): ByteArray {
        if (sendNonce == -1L) throw E2eeException("nonce exhausted")
        val out = aeadEncrypt(sendKey, nonceBytes(sendNonce), ByteArray(0), plaintext)
        sendNonce++
        return out
    }

    /** 使用接收密钥解密密文并递增接收 nonce。 */
    fun decrypt(ciphertext: ByteArray): ByteArray {
        if (recvNonce == -1L) throw E2eeException("nonce exhausted")
        if (ciphertext.size < E2eeChannel.TAG_SIZE) throw E2eeException("decryption failed")
        val plain = aeadDecrypt(recvKey, nonceBytes(recvNonce), ByteArray(0), ciphertext)
        recvNonce++
        return plain
    }

    /** 加密写入一帧消息：四字节大端长度头 + 密文。 */
    fun writeMessage(out: OutputStream, plaintext: ByteArray) {
        val ciphertext = encrypt(plaintext)
        if (ciphertext.size > E2eeChannel.MAX_TRANSPORT_FRAME) throw E2eeException("message too large")
        val header = byteArrayOf(
            ((ciphertext.size ushr 24) and 0xff).toByte(),
            ((ciphertext.size ushr 16) and 0xff).toByte(),
            ((ciphertext.size ushr 8) and 0xff).toByte(),
            (ciphertext.size and 0xff).toByte(),
        )
        out.write(header)
        out.write(ciphertext)
        out.flush()
    }

    /** 读取一帧消息：解析四字节长度头并解密。 */
    fun readMessage(input: InputStream): ByteArray {
        val header = readExact(input, 4)
        val size = ((header[0].toInt() and 0xff) shl 24) or
            ((header[1].toInt() and 0xff) shl 16) or
            ((header[2].toInt() and 0xff) shl 8) or
            (header[3].toInt() and 0xff)
        if (size <= 0 || size > E2eeChannel.MAX_TRANSPORT_FRAME) throw E2eeException("invalid frame length $size")
        return decrypt(readExact(input, size))
    }
}

/** 将计数器编码为 12 字节 ChaCha20 nonce（前 4 字节为 0，后 8 字节大端）。 */
internal fun nonceBytes(n: Long): ByteArray {
    val nonce = ByteArray(12)
    for (i in 0 until 8) {
        nonce[4 + i] = ((n ushr (8 * i)) and 0xffL).toByte()
    }
    return nonce
}

/** 计算 SHA-256 摘要。 */
internal fun sha256(data: ByteArray): ByteArray = MessageDigest.getInstance("SHA-256").digest(data)

/** 计算 HMAC-SHA256。 */
internal fun hmacSha256(key: ByteArray, data: ByteArray): ByteArray {
    val mac = Mac.getInstance("HmacSHA256")
    mac.init(SecretKeySpec(key, "HmacSHA256"))
    return mac.doFinal(data)
}

/** 简化版 HKDF：使用 salt 与输入密钥材料派生两段 32 字节密钥。 */
internal fun hkdf2(salt: ByteArray, ikm: ByteArray): Pair<ByteArray, ByteArray> {
    val prk = hmacSha256(salt, ikm)
    val t1 = hmacSha256(prk, byteArrayOf(0x01))
    val t2 = hmacSha256(prk, t1 + byteArrayOf(0x02))
    return t1 to t2
}

/** 使用 ChaCha20-Poly1305 进行 AEAD 加密。 */
internal fun aeadEncrypt(key: ByteArray, nonce: ByteArray, ad: ByteArray, plaintext: ByteArray): ByteArray {
    return try {
        val cipher = Cipher.getInstance("ChaCha20-Poly1305")
        cipher.init(Cipher.ENCRYPT_MODE, SecretKeySpec(key, "ChaCha20"), IvParameterSpec(nonce))
        cipher.updateAAD(ad)
        cipher.doFinal(plaintext)
    } catch (e: GeneralSecurityException) {
        throw E2eeException("encryption failed", e)
    }
}

/** 使用 ChaCha20-Poly1305 进行 AEAD 解密，认证失败时抛出异常。 */
internal fun aeadDecrypt(key: ByteArray, nonce: ByteArray, ad: ByteArray, ciphertext: ByteArray): ByteArray {
    return try {
        val cipher = Cipher.getInstance("ChaCha20-Poly1305")
        cipher.init(Cipher.DECRYPT_MODE, SecretKeySpec(key, "ChaCha20"), IvParameterSpec(nonce))
        cipher.updateAAD(ad)
        cipher.doFinal(ciphertext)
    } catch (e: GeneralSecurityException) {
        throw E2eeException("decryption failed", e)
    }
}

/** 写入两字节大端长度的握手帧。 */
internal fun writeFrame2(out: OutputStream, payload: ByteArray) {
    if (payload.size > E2eeChannel.MAX_HANDSHAKE_FRAME) throw E2eeException("handshake message too large")
    out.write((payload.size ushr 8) and 0xff)
    out.write(payload.size and 0xff)
    out.write(payload)
    out.flush()
}

/** 读取两字节大端长度的握手帧并校验长度上限。 */
internal fun readFrame2(input: InputStream, max: Int): ByteArray {
    val header = readExact(input, 2)
    val size = ((header[0].toInt() and 0xff) shl 8) or (header[1].toInt() and 0xff)
    if (size <= 0 || size > max) throw E2eeException("invalid frame length $size")
    return readExact(input, size)
}

/** 读取恰好指定字节数，遇到流结束抛出异常。 */
internal fun readExact(input: InputStream, size: Int): ByteArray {
    val buffer = ByteArray(size)
    var offset = 0
    while (offset < size) {
        val read = input.read(buffer, offset, size - offset)
        if (read < 0) throw E2eeException("unexpected end of stream")
        offset += read
    }
    return buffer
}
