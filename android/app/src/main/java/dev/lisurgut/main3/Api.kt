package dev.lisurgut.main3

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.net.Uri
import android.provider.OpenableColumns
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.AtomicFile
import com.google.crypto.tink.HybridDecrypt
import com.google.crypto.tink.HybridEncrypt
import com.google.crypto.tink.InsecureSecretKeyAccess
import com.google.crypto.tink.KeysetHandle
import com.google.crypto.tink.PublicKeySign
import com.google.crypto.tink.PublicKeyVerify
import com.google.crypto.tink.TinkProtoKeysetFormat
import com.google.crypto.tink.hybrid.HybridConfig
import com.google.crypto.tink.hybrid.PredefinedHybridParameters
import com.google.crypto.tink.signature.PredefinedSignatureParameters
import com.google.crypto.tink.signature.SignatureConfig
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.FileNotFoundException
import java.io.InputStream
import java.io.OutputStream
import java.net.HttpURLConnection
import java.net.URL
import java.security.KeyStore
import java.util.Base64
import java.util.Locale
import java.util.UUID
import javax.crypto.Cipher
import javax.crypto.CipherInputStream
import javax.crypto.CipherOutputStream
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec
import kotlin.math.max
import org.json.JSONArray
import org.json.JSONObject

internal val server = "https://main.ctrlfr.ee"
private const val protocol = "main-hpke-v3"
internal val handlePattern = Regex("[a-z0-9_]{3,32}")
internal fun normalize(name: String) = name.trim().removePrefix("@").lowercase(Locale.ROOT)
internal fun json(vararg values: Pair<String, Any?>) = JSONObject().apply { values.forEach { (name, value) -> put(name, value ?: JSONObject.NULL) } }
private fun JSONObject.node(name: String): JSONObject = optJSONObject(name) ?: JSONObject().also { put(name, it) }
private fun JSONObject.items(name: String): JSONArray = optJSONArray(name) ?: JSONArray().also { put(name, it) }
private fun JSONArray.objects() = (0 until length()).mapNotNull { optJSONObject(it) }
private fun InputStream.limited(max: Int): ByteArray = ByteArrayOutputStream().use { output ->
    val buffer = ByteArray(8192)
    while (true) {
        val n = read(buffer)
        if (n < 0) break
        require(output.size() + n <= max) { "Файл слишком большой" }
        output.write(buffer, 0, n)
    }
    output.toByteArray()
}

private fun copyLimited(input: InputStream, output: OutputStream, limit: Long): Long {
    val buffer = ByteArray(64 * 1024)
    var total = 0L
    while (true) {
        val count = input.read(buffer)
        if (count < 0) break
        total += count
        require(total <= limit) { "Можно отправить файл размером до 80 МБ." }
        output.write(buffer, 0, count)
    }
    return total
}

internal data class Person(val username: String, val id: Int, val nickname: String, val online: Boolean?, val chat: Boolean, val showOnline: Boolean, val hasPassword: Boolean, val avatar: Boolean, val background: Boolean = false, val status: String = "offline", val statusEmoji: String = "", val avatarX: Float = .5f, val avatarY: Float = .34f, val nameX: Float = .5f, val nameY: Float = .66f, val usernameX: Float = .5f, val usernameY: Float = .78f) {
    val title get() = nickname.ifBlank { "@$username" }
    companion object {
        fun read(v: JSONObject) = Person(
            v.getString("username"), v.optInt("id"), v.optString("nickname"), if (v.isNull("online")) null else v.getBoolean("online"),
            v.optBoolean("has_chat"), v.optBoolean("show_online"), v.optBoolean("has_password"), !v.isNull("avatar_url"), !v.isNull("background_url"),
            v.optString("status","offline"),v.optString("status_emoji"),v.optDouble("avatar_x",.5).toFloat(),v.optDouble("avatar_y",.34).toFloat(),v.optDouble("name_x",.5).toFloat(),v.optDouble("name_y",.66).toFloat(),v.optDouble("username_x",.5).toFloat(),v.optDouble("username_y",.78).toFloat(),
        )
    }
}
internal data class Message(val seq: Long, val id: String, val text: String, val time: Long, val mine: Boolean, val version: Int, val edited: Boolean, val pending: Boolean, val media: JSONObject? = null, val replyTo: Long = 0)
internal data class Conversation(val username: String, val latest: Message, val contact: Person?, val pinned: Boolean = false, val archived: Boolean = false, val unread: Int = 0, val readByPeer: Long = 0, val readByMe: Long = 0, val profileId: Int = 0)
internal data class Reaction(val emoji: String, val mine: Boolean)
internal data class ChatDetails(val peer: String, val pin: Long, val reactions: Map<Long, List<Reaction>>)
internal data class AccountView(
    val me: Person, val chats: List<Conversation>, val history: Map<String,List<Message>>,
    val people: Map<String,Person>, val recent: List<Person> = emptyList(),
    val chatDetails: ChatDetails? = null, val chatStateAvailable: Boolean = false,
    val folders: MainFolders = MainFolders(), val foldersAvailable: Boolean = false,
)
internal data class Enrollment(val name: String, val ticket: String, val key: String, val uri: String)
internal data class LoginStep(val challenge: String?, val account: AccountView?)
internal class Failure(val status: Int, val code: String, override val message: String): Exception(message)

private object Wire {
    fun request(method: String, path: String, token: String = "", data: ByteArray? = null, type: String = "application/json", max: Int = 8 shl 20): Pair<Int, ByteArray> {
        require(path.startsWith("/v1/"))
        val connection = URL(server + path).openConnection() as HttpURLConnection
        try {
            connection.instanceFollowRedirects = false
            connection.connectTimeout = 7000
            connection.readTimeout = 9000
            connection.requestMethod = method
            connection.setRequestProperty("Accept", "application/json, image/png")
            if (token.isNotEmpty()) connection.setRequestProperty("Authorization", "Bearer $token")
            if (data != null) {
                connection.doOutput = true
                connection.setRequestProperty("Content-Type", type)
                connection.setFixedLengthStreamingMode(data.size)
                connection.outputStream.use { it.write(data) }
            }
            val status = connection.responseCode
            val stream = if (status >= 400) connection.errorStream else connection.inputStream
            return status to (stream?.use { it.limited(max) } ?: ByteArray(0))
        } finally { connection.disconnect() }
    }

    fun api(method: String, path: String, token: String = "", body: JSONObject? = null): JSONObject {
        val (status, data) = request(method, path, token, body?.toString()?.toByteArray())
        val result = runCatching { JSONObject(data.decodeToString()) }.getOrElse { JSONObject() }
        if (status in 200..299) return result
        val code = result.optString("error")
        throw Failure(status, code, when (code) {
            "invalid_credentials" -> when (path) {
                "/v1/auth/login/start" -> "Проверь юзернейм и введи свежий код 2FA."
                "/v1/auth/login/password" -> "Облачный пароль неверный."
                else -> "Проверь данные и введи свежий код 2FA."
            }
            "login_step_expired" -> "Время ввода пароля истекло. Введи свежий код 2FA."
            "invalid_password_length" -> "Новый пароль должен содержать минимум 12 символов."
            "invalid_token" -> "Сессия истекла. Войди снова."
            "username_unavailable" -> "Этот юзернейм занят."
            "user_unavailable" -> "Пользователь не найден."
            "keys_unavailable" -> "Собеседнику нужно войти в новую версию main."
            "identity_locked" -> "Ключ этого аккаунта уже создан на другом устройстве."
            "message_revision_conflict" -> "Сообщение уже изменилось. Обнови чат."
            "message_unavailable" -> "Сообщение уже недоступно."
            "folder_revision_conflict" -> "Папки изменились на другом устройстве. Проверь актуальный список и повтори."
            "invalid_folders" -> "Проверь названия, порядок и состав папок."
            "rate_limited" -> "Слишком много попыток. Попробуй чуть позже."
            else -> if (status == 404 && path == "/v1/auth/login/start") "Для входа нужен сервер MAIN 0.3.0." else "Сервер ответил HTTP $status."
        })
    }

    fun upload(path: String, token: String, file: File): JSONObject {
        require(path.startsWith("/v1/") && file.length() in 1..(81L shl 20))
        val connection = URL(server + path).openConnection() as HttpURLConnection
        try {
            connection.instanceFollowRedirects = false
            connection.connectTimeout = 7000
            connection.readTimeout = 120_000
            connection.requestMethod = "POST"
            connection.doOutput = true
            connection.setRequestProperty("Authorization", "Bearer $token")
            connection.setRequestProperty("Content-Type", "application/octet-stream")
            connection.setFixedLengthStreamingMode(file.length())
            connection.outputStream.use { output -> file.inputStream().use { input -> input.copyTo(output) } }
            val status = connection.responseCode
            val stream = if (status >= 400) connection.errorStream else connection.inputStream
            val data = stream?.use { it.limited(8192) } ?: ByteArray(0)
            if (status in 200..299) return JSONObject(data.decodeToString())
            val error = runCatching { JSONObject(data.decodeToString()).optString("error") }.getOrDefault("")
            throw Failure(status, error, "Не удалось загрузить файл (HTTP $status).")
        } finally { connection.disconnect() }
    }

    fun download(path: String, token: String, destination: File) {
        require(path.startsWith("/v1/"))
        val connection = URL(server + path).openConnection() as HttpURLConnection
        try {
            connection.instanceFollowRedirects = false
            connection.connectTimeout = 7000
            connection.readTimeout = 120_000
            connection.requestMethod = "GET"
            connection.setRequestProperty("Authorization", "Bearer $token")
            val status = connection.responseCode
            if (status != 200) {
                val data = connection.errorStream?.use { it.limited(8192) } ?: ByteArray(0)
                throw Failure(status, runCatching { JSONObject(data.decodeToString()).optString("error") }.getOrDefault(""), "Файл недоступен (HTTP $status).")
            }
            connection.inputStream.use { input -> destination.outputStream().use { output -> input.copyTo(output) } }
        } finally { connection.disconnect() }
    }

    fun avatar(username: String): Bitmap? {
        if (!handlePattern.matches(username)) return null
        return runCatching {
            val (status, bytes) = request("GET", "/v1/avatars/$username")
            if (status == 200) BitmapFactory.decodeByteArray(bytes, 0, bytes.size) else null
        }.getOrNull()
    }

    fun background(username: String): Bitmap? {
        if (!handlePattern.matches(username)) return null
        return runCatching {
            val (status, bytes) = request("GET", "/v1/profile-backgrounds/$username", max = 16 shl 20)
            if (status == 200) BitmapFactory.decodeByteArray(bytes, 0, bytes.size) else null
        }.getOrNull()
    }
}

internal fun loadAvatar(username: String) = Wire.avatar(username)
internal fun loadProfileBackground(username: String) = Wire.background(username)

private class Vault(context: Context) {
    private val file = AtomicFile(File(context.filesDir, "account-v3"))
    private val alias = "main.v3.vault"
    private fun key(): SecretKey {
        val store = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        return store.getKey(alias, null) as? SecretKey ?: KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore").run {
            init(KeyGenParameterSpec.Builder(alias, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                .setKeySize(256).setBlockModes(KeyProperties.BLOCK_MODE_GCM).setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).build())
            generateKey()
        }
    }

    fun read(): JSONObject {
        val bytes = try { file.readFully() } catch (_: FileNotFoundException) {
            if (file.baseFile.exists()) throw IllegalStateException("Данные приложения недоступны.")
            return JSONObject()
        }
        check(bytes.size > 28 && bytes[0] == 1.toByte())
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.DECRYPT_MODE, key(), GCMParameterSpec(128, bytes.copyOfRange(1, 13)))
        return JSONObject(cipher.doFinal(bytes, 13, bytes.size - 13).decodeToString())
    }

    fun save(data: JSONObject) {
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.ENCRYPT_MODE, key())
        check(cipher.iv.size == 12)
        val output = file.startWrite()
        try {
            output.write(1); output.write(cipher.iv); output.write(cipher.doFinal(data.toString().toByteArray()))
            output.fd.sync()
            file.finishWrite(output)
        } catch (error: Exception) {
            file.failWrite(output)
            throw error
        }
    }
}

private object Encryption {
    init { HybridConfig.register(); SignatureConfig.register() }
    private fun encode(bytes: ByteArray) = Base64.getEncoder().encodeToString(bytes)
    private fun decode(text: String) = Base64.getDecoder().decode(text)
    private val access get() = InsecureSecretKeyAccess.get()
    fun fresh(): JSONObject {
        val encrypt = KeysetHandle.generateNew(PredefinedHybridParameters.HPKE_X25519_HKDF_SHA256_AES_128_GCM)
        val signature = KeysetHandle.generateNew(PredefinedSignatureParameters.ED25519)
        return json("enc" to encode(TinkProtoKeysetFormat.serializeKeyset(encrypt, access)),
            "sig" to encode(TinkProtoKeysetFormat.serializeKeyset(signature, access)),
            "encryption_key" to encode(TinkProtoKeysetFormat.serializeKeysetWithoutSecret(encrypt.publicKeysetHandle)),
            "signature_key" to encode(TinkProtoKeysetFormat.serializeKeysetWithoutSecret(signature.publicKeysetHandle)))
    }

    fun seal(keys: JSONObject, peer: JSONObject, sender: String, recipient: String, id: String, revision: Int, text: String, format: String = protocol): String {
        val context = "$format\n$sender\n$recipient\n$id\n$revision"
        val remote = TinkProtoKeysetFormat.parseKeysetWithoutSecret(decode(peer.getString("encryption_key")))
        val signer = TinkProtoKeysetFormat.parseKeyset(decode(keys.getString("sig")), access).getPrimitive(PublicKeySign::class.java)
        val cipher = encode(remote.getPrimitive(HybridEncrypt::class.java).encrypt(text.toByteArray(), context.toByteArray()))
        val signature = encode(signer.sign("$context\n$cipher".toByteArray()))
        return encode(json("v" to format, "ciphertext" to cipher, "signature" to signature).toString().toByteArray())
    }

    fun packet(encoded: String, format: String) = runCatching { JSONObject(decode(encoded).decodeToString()) }.getOrNull()?.takeIf { it.optString("v") == format }
    fun open(keys: JSONObject, peer: JSONObject, sender: String, recipient: String, id: String, revision: Int, packet: JSONObject): String {
        val context = "${packet.getString("v")}\n$sender\n$recipient\n$id\n$revision"
        val verify = TinkProtoKeysetFormat.parseKeysetWithoutSecret(decode(peer.getString("signature_key"))).getPrimitive(PublicKeyVerify::class.java)
        val decrypt = TinkProtoKeysetFormat.parseKeyset(decode(keys.getString("enc")), access).getPrimitive(HybridDecrypt::class.java)
        val cipher = packet.getString("ciphertext")
        verify.verify(decode(packet.getString("signature")), "$context\n$cipher".toByteArray())
        return decrypt.decrypt(decode(cipher), context.toByteArray()).decodeToString()
    }
}

internal class MainClient(private val context: Context) {
    private val vault = Vault(context)
    private val state by lazy { vault.read() }
    private val profiles get() = state.node("accounts")
    private val name get() = state.optString("active")
    private val account get() = profiles.getJSONObject(name)
    private val token get() = account.getString("token")
    private val contacts get() = account.node("contacts")
    private val peers get() = account.node("peers")
    private val keys get() = account.getJSONObject("keys")
    private fun save() = vault.save(state)
    private fun authorized(method: String, path: String, body: JSONObject? = null) = Wire.api(method, path, token, body)
    private var lastPresence = 0L
    private var chatDetails: ChatDetails? = null
    private var chatStateAvailable = false
    private var chatStateOwner = ""
    private var foldersAvailable = false

    @Synchronized fun restore(): AccountView? = if (name.isBlank()) null else snapshot()
    @Synchronized fun step(username: String, code: String): LoginStep {
        require(handlePattern.matches(username) && code.matches(Regex("[0-9]{6}"))) { "Введи юзернейм и шестизначный код." }
        val answer = Wire.api("POST", "/v1/auth/login/start", body = json("username" to username, "code" to code))
        return if (answer.optBoolean("requires_password")) LoginStep(answer.getString("ticket"), null) else LoginStep(null, session(answer))
    }

    @Synchronized fun password(ticket: String, password: String) =
        session(Wire.api("POST", "/v1/auth/login/password", body = json("ticket" to ticket, "password" to password)))

    @Synchronized fun enroll(username: String): Enrollment {
        require(handlePattern.matches(username)) { "Допустимы 3–32 латинских буквы, цифры и подчёркивания." }
        val reply = Wire.api("POST", "/v1/auth/enroll", body = json("username" to username))
        return Enrollment(username, reply.getString("ticket"), reply.getString("secret"), reply.getString("otpauth_uri"))
    }

    @Synchronized fun activate(enrollment: Enrollment, code: String) =
        session(Wire.api("POST", "/v1/auth/activate", body = json("ticket" to enrollment.ticket, "code" to code)))

    private fun session(answer: JSONObject): AccountView {
        val username = answer.getString("username")
        val profile = profiles.node(username)
        if (!profile.has("keys")) profile.put("keys", Encryption.fresh())
        profile.put("token", answer.getString("token"))
        state.put("active", username)
        save()
        ensureKeys()
        return updateSelf()
    }

    private fun ensureKeys() {
        if (account.optBoolean("published")) return
        authorized("PUT", "/v1/me/encryption-key/v3",
            json("encryption_key" to keys.getString("encryption_key"), "signature_key" to keys.getString("signature_key")))
        account.put("published", true)
        save()
    }

    @Synchronized fun updateSelf(): AccountView {
        account.put("me", authorized("GET", "/v1/me"))
        save()
        return snapshot()
    }

    @Synchronized fun logout(): AccountView? {
        authorized("POST", "/v1/auth/logout")
        account.remove("token"); state.remove("active"); save()
        return null
    }

    @Synchronized fun nickname(value: String): AccountView {
        authorized("PUT", "/v1/me/nickname", json("nickname" to value))
        return updateSelf()
    }

    @Synchronized fun replacePassword(code: String, old: String, new: String): AccountView {
        val reply = authorized("PUT", "/v1/auth/password", json("code" to code, "current_password" to old, "new_password" to new))
        account.put("token", reply.getString("token"))
        save()
        return updateSelf()
    }

    @Synchronized fun presence(visible: Boolean): AccountView {
        authorized("PUT", "/v1/me/privacy", json("show_online" to visible))
        lastPresence = 0
        return updateSelf()
    }

    @Synchronized fun avatar(uri: Uri?): AccountView {
        if (uri == null) authorized("DELETE", "/v1/me/avatar")
        else {
            val bitmap = context.contentResolver.openInputStream(uri)?.use { stream ->
                val data = stream.limited(18 shl 20)
                val options = BitmapFactory.Options().apply { inJustDecodeBounds = true }
                BitmapFactory.decodeByteArray(data, 0, data.size, options)
                require(options.outWidth in 24..12000 && options.outHeight in 24..12000) { "Выбери обычное изображение." }
                options.inSampleSize = max(max(options.outWidth, options.outHeight) / 512, 1)
                options.inJustDecodeBounds = false
                BitmapFactory.decodeByteArray(data, 0, data.size, options)
            } ?: error("Изображение не открылось.")
            val minDimension = minOf(bitmap.width, bitmap.height)
            val square = Bitmap.createBitmap(bitmap, (bitmap.width-minDimension)/2, (bitmap.height-minDimension)/2, minDimension, minDimension)
            val scaled = Bitmap.createScaledBitmap(square, 384, 384, true)
            val bytes = ByteArrayOutputStream().use { output -> scaled.compress(Bitmap.CompressFormat.PNG, 100, output); output.toByteArray() }
            val (status, _) = Wire.request("PUT", "/v1/me/avatar", token, bytes, "image/png")
            check(status in 200..299) { "Сервер не принял аватарку." }
        }
        return updateSelf()
    }

    @Synchronized fun profileBackground(uri: Uri?): AccountView {
        if (uri == null) authorized("DELETE", "/v1/me/profile/background")
        else {
            val bitmap = context.contentResolver.openInputStream(uri)?.use { stream ->
                val data = stream.limited(24 shl 20)
                val options = BitmapFactory.Options().apply { inJustDecodeBounds = true }
                BitmapFactory.decodeByteArray(data, 0, data.size, options)
                require(options.outWidth in 128..16000 && options.outHeight in 128..16000) { "Выбери обычное изображение." }
                options.inSampleSize = max(max(options.outWidth, options.outHeight) / 1800, 1)
                options.inJustDecodeBounds = false
                BitmapFactory.decodeByteArray(data, 0, data.size, options)
            } ?: error("Изображение не открылось.")
            val scale = minOf(1f, 1800f / max(bitmap.width, bitmap.height))
            val scaled = if (scale < 1f) Bitmap.createScaledBitmap(bitmap, (bitmap.width*scale).toInt(), (bitmap.height*scale).toInt(), true) else bitmap
            val bytes = ByteArrayOutputStream().use { output -> scaled.compress(Bitmap.CompressFormat.JPEG, 90, output); output.toByteArray() }
            val (status, _) = Wire.request("PUT", "/v1/me/profile/background", token, bytes, "image/jpeg", max = 8192)
            check(status in 200..299) { "Сервер не принял фон профиля." }
        }
        return updateSelf()
    }

    @Synchronized fun profileLayout(ax:Float,ay:Float,nx:Float,ny:Float,ux:Float,uy:Float): AccountView {
        authorized("PUT", "/v1/me/profile/layout", json("avatar_x" to ax,"avatar_y" to ay,"name_x" to nx,"name_y" to ny,"username_x" to ux,"username_y" to uy))
        return updateSelf()
    }

    @Synchronized fun profileStatus(mode:String,emoji:String=""):AccountView {
        authorized("PUT","/v1/me/status",json("mode" to mode,"emoji" to emoji))
        return updateSelf()
    }

    @Synchronized fun username(value:String):AccountView {
        val next=normalize(value);val old=name
        authorized("PUT","/v1/me/username",json("username" to next))
        val data=profiles.remove(old) ?: error("Аккаунт недоступен.")
        profiles.put(next,data);state.put("active",next);save()
        return updateSelf()
    }

    @Synchronized fun lookup(identifier: String): Person {
        val target = normalize(identifier)
        require(handlePattern.matches(target)) { "Введи юзернейм или ID." }
        val path = if (target.matches(Regex("[1-9][0-9]{2}"))) "/v1/users/id/$target" else "/v1/users/$target"
        val data = authorized("GET", path)
        val person = Person.read(data)
        contacts.put(person.username, data)
        rememberRecent(person.username)
        save()
        return person
    }

    private fun rememberRecent(username: String) {
        val old = account.items("recent")
        val next = JSONArray().put(username)
        for (index in 0 until old.length()) {
            val value = old.optString(index)
            if (value.isNotBlank() && value != username && next.length() < 12) next.put(value)
        }
        account.put("recent", next)
    }

    @Synchronized fun rememberPerson(username: String): AccountView {
        if (handlePattern.matches(username) && contacts.has(username)) { rememberRecent(username); save() }
        return snapshot()
    }

    @Synchronized fun pinChat(peer: String, pinned: Boolean): AccountView {
        peers.node(peer).put("pinned", pinned); save(); return snapshot()
    }

    @Synchronized fun archiveChat(peer: String, archived: Boolean): AccountView {
        peers.node(peer).put("archived", archived)
        if (archived) peers.node(peer).put("pinned", false)
        save()
        return snapshot()
    }

    @Synchronized fun deleteChat(peer: String): AccountView {
        val history = peers.optJSONObject(peer)?.optJSONObject("history")
        var maxSeq = 0L
        history?.keys()?.asSequence()?.forEach { id -> maxSeq = max(maxSeq, history.optJSONObject(id)?.optLong("seq") ?: 0L) }
        account.node("hidden_chats").put(peer, maxSeq)
        peers.remove(peer); save(); return snapshot()
    }

    private fun keyFor(peer: String): JSONObject {
        val data = peers.node(peer)
        data.optJSONObject("key")?.let { return it }
        return authorized("GET", "/v1/encryption-keys/v3/$peer").also { data.put("key", it) }
    }

    @Synchronized fun sendMedia(peer: String, uri: Uri, caption: String = "", replyTo: Long = 0): AccountView {
        require(handlePattern.matches(peer) && peer != name)
        val resolver = context.contentResolver
        val mime = resolver.getType(uri)?.take(120) ?: "application/octet-stream"
        var displayName = "Файл"
        var declaredSize = -1L
        resolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE), null, null, null)?.use { cursor ->
            if (cursor.moveToFirst()) {
                cursor.getColumnIndex(OpenableColumns.DISPLAY_NAME).takeIf { it >= 0 }?.let { displayName = cursor.getString(it) ?: displayName }
                cursor.getColumnIndex(OpenableColumns.SIZE).takeIf { it >= 0 && !cursor.isNull(it) }?.let { declaredSize = cursor.getLong(it) }
            }
        }
        require(declaredSize <= (80L shl 20)) { "Можно отправить файл размером до 80 МБ." }
        ensureKeys()
        keyFor(peer)
        val key = ByteArray(32).also { java.security.SecureRandom().nextBytes(it) }
        val aes = Cipher.getInstance("AES/GCM/NoPadding")
        aes.init(Cipher.ENCRYPT_MODE, javax.crypto.spec.SecretKeySpec(key, "AES"))
        val encrypted = File.createTempFile("main-upload-", ".bin", context.cacheDir)
        try {
            var total = 0L
            resolver.openInputStream(uri)?.use { input -> CipherOutputStream(encrypted.outputStream(), aes).use { output -> total = copyLimited(input, output, 80L shl 20) } } ?: error("Файл недоступен.")
            require(total > 0) { "Файл пуст." }
            val id = Wire.upload("/v1/files/$peer", token, encrypted).getString("attachment_id")
            val safeName = displayName.replace(Regex("[\\r\\n\\u0000-\\u001f]"), " ").take(160).ifBlank { "Файл" }
            val media = json("id" to id, "mime" to mime, "name" to safeName, "size" to total, "caption" to caption.take(2048),
                "key" to Base64.getEncoder().encodeToString(key), "iv" to Base64.getEncoder().encodeToString(aes.iv))
            return send(peer, caption.take(2048), media, replyTo)
        } finally { encrypted.delete() }
    }

    fun openMedia(message: Message, file: File) {
        val media = requireNotNull(message.media)
        val id = media.getString("id")
        require(Regex("[A-Za-z0-9_-]{22}").matches(id))
        val access = synchronized(this) { token }
        val encrypted = File.createTempFile("main-download-", ".bin", context.cacheDir)
        val decoder = Base64.getDecoder()
        val aes = Cipher.getInstance("AES/GCM/NoPadding")
        aes.init(Cipher.DECRYPT_MODE, javax.crypto.spec.SecretKeySpec(decoder.decode(media.getString("key")), "AES"),
            GCMParameterSpec(128, decoder.decode(media.getString("iv"))))
        try {
            Wire.download("/v1/file/$id", access, encrypted)
            CipherInputStream(encrypted.inputStream(), aes).use { input -> file.outputStream().use { output -> copyLimited(input, output, 80L shl 20) } }
        } finally { encrypted.delete() }
    }

    fun mediaThumbnail(message: Message): Bitmap? {
        val media = message.media ?: return null
        if (!media.optString("mime").startsWith("image/")) return null
        val file = File.createTempFile("main-thumb-", ".img", context.cacheDir)
        return try {
            openMedia(message, file)
            val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
            BitmapFactory.decodeFile(file.absolutePath, bounds)
            val longest = maxOf(bounds.outWidth, bounds.outHeight)
            BitmapFactory.decodeFile(file.absolutePath, BitmapFactory.Options().apply { inSampleSize = (longest / 1200).coerceAtLeast(1) })
        } finally { file.delete() }
    }

    @Synchronized fun send(peer: String, text: String, media: JSONObject? = null, replyTo: Long = 0): AccountView {
        require(handlePattern.matches(peer) && peer != name && (media != null || text.isNotBlank()) && text.toByteArray().size <= 8192) { "Сообщение пустое или слишком длинное." }
        ensureKeys()
        account.node("hidden_chats").remove(peer)
        val id = UUID.randomUUID().toString()
        val sealed = Encryption.seal(keys, keyFor(peer), name, peer, id, 1, media?.toString() ?: text, if (media == null) protocol else "main-media-v1")
        val record = json("id" to id, "text" to text, "time" to System.currentTimeMillis()/1000, "mine" to true, "version" to 1, "pending" to true, "reply_to" to replyTo)
        peers.node(peer).node("history").put(id, record)
        val outgoing = json("recipient" to peer, "client_id" to id, "ciphertext" to sealed)
        if (replyTo > 0) outgoing.put("reply_to", replyTo)
        if (media != null) {
            record.put("media", media)
            outgoing.put("attachment_id", media.getString("id"))
        }
        account.items("outbox").put(outgoing)
        save()
        flush()
        return snapshot()
    }

    private fun flush() {
        val pending = account.items("outbox")
        while (pending.length() > 0) {
            val next = pending.getJSONObject(0)
            val reply = authorized("POST", "/v1/messages", next)
            val local = peers.node(next.getString("recipient")).node("history").getJSONObject(next.getString("client_id"))
            local.put("seq", reply.getLong("seq")).put("time", reply.getLong("created_at")).put("pending",false)
            pending.remove(0)
            save()
        }
    }

    @Synchronized fun edit(peer: String, message: Message, text: String): AccountView {
        require(message.mine && message.seq > 0 && text.isNotBlank() && text.toByteArray().size <= 8192)
        val sealed = Encryption.seal(keys, keyFor(peer), name, peer, message.id, message.version+1, text)
        val answer = authorized("POST", "/v1/messages/${message.seq}/edit", json("revision" to message.version, "ciphertext" to sealed))
        peers.node(peer).node("history").getJSONObject(message.id).put("text",text).put("version",answer.getInt("revision")).put("edited",true)
        save()
        return snapshot()
    }

    @Synchronized fun delete(peer: String, message: Message): AccountView {
        require(message.mine && message.seq > 0)
        authorized("DELETE", "/v1/messages/${message.seq}")
        peers.node(peer).node("history").remove(message.id)
        save()
        return snapshot()
    }

    private fun ingest(item: JSONObject) {
        val sender=item.getString("sender"); val recipient=item.getString("recipient")
        if (sender!=name && recipient!=name) return
        val remote=if (sender==name) recipient else sender
        val hidden = account.node("hidden_chats")
        val itemSeq = item.optLong("seq")
        if (itemSeq <= hidden.optLong(remote, -1L)) return
        if (hidden.has(remote)) hidden.remove(remote)
        val id=item.getString("client_id")
        val history=peers.node(remote).node("history")
        val old=history.optJSONObject(id)
        if (item.optBoolean("deleted")) { history.remove(id); return }
        val version=max(item.optInt("revision",1),1)
        if (sender==name || (old!=null && old.optInt("version")>=version)) return
        val attachment = item.optString("attachment_id")
        val packet=Encryption.packet(item.optString("ciphertext"), if (attachment.isEmpty()) protocol else "main-media-v1") ?: return
        val theirKey = try { keyFor(remote) } catch (error: Failure) {
            if (error.code == "keys_unavailable") return
            throw error
        }
        val plaintext = runCatching { Encryption.open(keys, theirKey, sender, recipient, id, version, packet) }.getOrNull() ?: return
        val media = if (attachment.isEmpty()) null else runCatching { JSONObject(plaintext) }.getOrNull()
            ?.takeIf { it.optString("id") == attachment } ?: return
        history.put(id,json("media" to media,"id" to id,"seq" to item.getLong("seq"),"reply_to" to item.optLong("reply_to"),"text" to if (media == null) plaintext else media.optString("caption"),"time" to item.getLong("created_at"),
            "mine" to false,"version" to version,"edited" to (version>1)))
    }

    @Synchronized fun changeReaction(peer: String, seq: Long, emoji: String): AccountView {
        authorized("PUT", "/v1/messages/$seq/reaction", json("emoji" to emoji))
        syncChatState(peer)
        return snapshot()
    }

    @Synchronized fun pinMessage(peer: String, seq: Long, pinned: Boolean): AccountView {
        authorized("PUT", "/v1/messages/$seq/pin", json("pinned" to pinned))
        syncChatState(peer)
        return snapshot()
    }

    @Synchronized fun markRead(peer: String, seq: Long): AccountView {
        val reads = account.node("read_mine")
        if (seq <= reads.optLong(peer)) return snapshot()
        authorized("PUT", "/v1/chats/$peer/read", json("seq" to seq))
        reads.put(peer, seq)
        save()
        return snapshot()
    }

    @Synchronized fun saveFolders(settings: MainFolders): AccountView {
        val answer = authorized("PUT", "/v1/me/chat-folders", settings.encode())
        account.put("chat_folders", answer)
        save()
        return snapshot()
    }

    @Synchronized fun markFoldersRead(chats: List<String>): AccountView {
        val seqs = chats.distinct().mapNotNull { peer ->
            val log = peers.optJSONObject(peer)?.optJSONObject("history")
            log?.keys()?.asSequence()?.mapNotNull(log::optJSONObject)
                ?.filter { !it.optBoolean("mine") }?.maxOfOrNull { it.optLong("seq") }?.takeIf { it > 0 }
        }
        if (seqs.isNotEmpty()) {
            authorized("PUT", "/v1/me/chat-reads", json("seqs" to JSONArray(seqs)))
            syncChatState(null)
        }
        return snapshot()
    }

    private fun syncChatState(peer: String?) {
        val selected = peer?.takeIf { handlePattern.matches(it) && it != name }
        val result = try {
            authorized("GET", "/v1/chats/state" + if (selected == null) "" else "?peer=$selected")
        } catch (error: Failure) {
            if (error.status != 404 || error.code.isNotEmpty()) throw error
            chatStateAvailable = false
            foldersAvailable = false
            chatDetails = null
            return
        }
        chatStateOwner = name
        chatStateAvailable = true
        var dirty = false
        val folders = result.optJSONObject("chat_folders")
        foldersAvailable = folders != null
        if (folders != null && account.optJSONObject("chat_folders")?.optLong("revision") != folders.optLong("revision")) {
            account.put("chat_folders", folders)
            dirty = true
        }
        result.optJSONObject("chat_peer_ids")?.let { ids ->
            val current = account.node("chat_peer_ids")
            ids.keys().forEach { handle ->
                val id = ids.optInt(handle)
                if (id > 0 && current.optInt(handle) != id) {
                    current.put(handle,id)
                    dirty = true
                }
            }
        }
        for (row in result.items("reads").objects()) {
            val marks = account.node(if (row.optBoolean("mine")) "read_mine" else "read_remote")
            val username = row.getString("peer")
            val seq = row.getLong("seq")
            if (seq > marks.optLong(username)) {
                marks.put(username, seq)
                dirty = true
            }
        }
        if (dirty) save()
        chatDetails = selected?.let {
            val reactions = result.items("reactions").objects().groupBy(
                { reaction -> reaction.getLong("seq") },
                { reaction -> Reaction(reaction.getString("emoji"), reaction.optBoolean("mine")) },
            )
            ChatDetails(it, result.optLong("pinned"), reactions)
        }
    }

    @Synchronized fun poll(openChat: String? = null): AccountView {
        ensureKeys()
        if (System.currentTimeMillis()-lastPresence>20_000) {
            authorized("POST","/v1/me/presence")
            lastPresence=System.currentTimeMillis()
        }
        flush()
        for (changes in listOf(false,true)) {
            val cursor=if(changes) "edits_after" else "after"
            val path=if(changes) "/v1/messages/changes" else "/v1/messages"
            for (page in 1..4) {
                val response=authorized("GET","$path?after=${account.optLong(cursor)}")
                val batch=response.getJSONArray("items").objects()
                batch.forEach(::ingest)
                if(batch.isNotEmpty()) {
                    account.put(cursor,response.getLong("next_after"))
                    save()
                }
                if (!response.optBoolean("has_more")) break
            }
        }
        syncChatState(openChat)
        return snapshot()
    }

    private fun snapshot(): AccountView {
        val me=account.optJSONObject("me")?.let(Person::read) ?: Person(name,0,"",null,false,false,false,false)
        val people=contacts.keys().asSequence().associateWith { Person.read(contacts.getJSONObject(it)) }
        val history=peers.keys().asSequence().associateWith {
            peers.getJSONObject(it).node("history").keys().asSequence().mapNotNull { id ->
                val data=peers.getJSONObject(it).node("history").optJSONObject(id)
                data?.let { d -> Message(d.optLong("seq"), id, d.optString("text"), d.optLong("time"), d.optBoolean("mine"),
                    d.optInt("version",1),d.optBoolean("edited"),d.optBoolean("pending"), d.optJSONObject("media"), d.optLong("reply_to")) }
            }.sortedWith(compareBy<Message>{m->m.time}.thenBy{m->m.seq}).toList()
        }
        val chats=history.mapNotNull { (user,log)->log.lastOrNull()?.let {
            Conversation(
                user,
                it,
                people[user],
                peers.optJSONObject(user)?.optBoolean("pinned") == true,
                peers.optJSONObject(user)?.optBoolean("archived") == true,
                if (chatStateAvailable && chatStateOwner == name) log.count { msg -> !msg.mine && msg.seq > account.node("read_mine").optLong(user) } else 0,
                account.node("read_remote").optLong(user),
                account.node("read_mine").optLong(user),
                account.node("chat_peer_ids").optInt(user,people[user]?.id ?: 0),
            )
        } }.sortedWith(compareByDescending<Conversation>{it.pinned}.thenByDescending{it.latest.time})
        val recentPeople = (0 until account.items("recent").length()).mapNotNull { index -> people[account.items("recent").optString(index)] }
        return AccountView(me,chats,history,people,recentPeople,
            chatDetails.takeIf { chatStateOwner == name }, chatStateAvailable && chatStateOwner == name,
            account.optJSONObject("chat_folders")?.let { runCatching { MainFolders.read(it) }.getOrNull() } ?: MainFolders(),
            foldersAvailable && chatStateOwner == name)
    }
}


