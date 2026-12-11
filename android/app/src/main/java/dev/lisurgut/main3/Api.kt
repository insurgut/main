package dev.lisurgut.main3

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.net.Uri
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
import java.net.HttpURLConnection
import java.net.URL
import java.security.KeyStore
import java.util.Base64
import java.util.Locale
import java.util.UUID
import javax.crypto.Cipher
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

internal data class Person(val username: String, val id: Int, val nickname: String, val online: Boolean?, val chat: Boolean, val showOnline: Boolean, val hasPassword: Boolean, val avatar: Boolean) {
    val title get() = nickname.ifBlank { "@$username" }
    companion object {
        fun read(v: JSONObject) = Person(
            v.getString("username"), v.optInt("id"), v.optString("nickname"), if (v.isNull("online")) null else v.getBoolean("online"),
            v.optBoolean("has_chat"), v.optBoolean("show_online"), v.optBoolean("has_password"), !v.isNull("avatar_url"),
        )
    }
}
internal data class Message(val seq: Long, val id: String, val text: String, val time: Long, val mine: Boolean, val version: Int, val edited: Boolean, val pending: Boolean, val media: JSONObject? = null)
internal data class Conversation(val username: String, val latest: Message, val contact: Person?)
internal data class AccountView(val me: Person, val chats: List<Conversation>, val history: Map<String,List<Message>>, val people: Map<String,Person>)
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
            "rate_limited" -> "Слишком много попыток. Попробуй чуть позже."
            else -> if (status == 404 && path == "/v1/auth/login/start") "Для входа нужен сервер MAIN 0.3.0." else "Сервер ответил HTTP $status."
        })
    }

    fun avatar(username: String): Bitmap? {
        if (!handlePattern.matches(username)) return null
        return runCatching {
            val (status, bytes) = request("GET", "/v1/avatars/$username")
            if (status == 200) BitmapFactory.decodeByteArray(bytes, 0, bytes.size) else null
        }.getOrNull()
    }
}

internal fun loadAvatar(username: String) = Wire.avatar(username)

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

    @Synchronized fun lookup(identifier: String): Person {
        val target = normalize(identifier)
        require(handlePattern.matches(target)) { "Введи юзернейм или ID." }
        val path = if (target.matches(Regex("[1-9][0-9]{2}"))) "/v1/users/id/$target" else "/v1/users/$target"
        val data = authorized("GET", path)
        val person = Person.read(data)
        contacts.put(person.username, data)
        save()
        return person
    }

    private fun keyFor(peer: String): JSONObject {
        val data = peers.node(peer)
        data.optJSONObject("key")?.let { return it }
        return authorized("GET", "/v1/encryption-keys/v3/$peer").also { data.put("key", it) }
    }

    @Synchronized fun sendMedia(peer: String, uri: Uri): AccountView {
        require(handlePattern.matches(peer) && peer != name)
        val resolver = context.contentResolver
        val mime = resolver.getType(uri) ?: error("Не удалось определить формат файла.")
        require(mime.startsWith("image/") || mime.startsWith("video/") || mime.startsWith("audio/"))
        ensureKeys()
        keyFor(peer)
        val bytes = resolver.openInputStream(uri)?.use { it.limited(16 shl 20) } ?: error("Файл недоступен.")
        require(bytes.isNotEmpty())
        val key = ByteArray(32).also { java.security.SecureRandom().nextBytes(it) }
        val aes = Cipher.getInstance("AES/GCM/NoPadding")
        aes.init(Cipher.ENCRYPT_MODE, javax.crypto.spec.SecretKeySpec(key, "AES"))
        val (status, response) = Wire.request("POST", "/v1/files/$peer", token, aes.doFinal(bytes), "application/octet-stream")
        check(status == 201) { "Не удалось загрузить файл (HTTP $status)." }
        val id = JSONObject(response.decodeToString()).getString("attachment_id")
        val media = json("id" to id, "mime" to mime, "key" to Base64.getEncoder().encodeToString(key),
            "iv" to Base64.getEncoder().encodeToString(aes.iv))
        return send(peer, "", media)
    }

    fun openMedia(message: Message, file: File) {
        val media = requireNotNull(message.media)
        val id = media.getString("id")
        require(Regex("[A-Za-z0-9_-]{22}").matches(id))
        val access = synchronized(this) { token }
        val (status, bytes) = Wire.request("GET", "/v1/file/$id", access, max = (16 shl 20) + 32)
        check(status == 200) { "Медиа недоступно (HTTP $status)." }
        val decoder = Base64.getDecoder()
        val aes = Cipher.getInstance("AES/GCM/NoPadding")
        aes.init(Cipher.DECRYPT_MODE, javax.crypto.spec.SecretKeySpec(decoder.decode(media.getString("key")), "AES"),
            GCMParameterSpec(128, decoder.decode(media.getString("iv"))))
        file.writeBytes(aes.doFinal(bytes))
    }

    @Synchronized fun send(peer: String, text: String, media: JSONObject? = null): AccountView {
        require(handlePattern.matches(peer) && peer != name && (media != null || text.isNotBlank()) && text.toByteArray().size <= 8192) { "Сообщение пустое или слишком длинное." }
        ensureKeys()
        val id = UUID.randomUUID().toString()
        val sealed = Encryption.seal(keys, keyFor(peer), name, peer, id, 1, media?.toString() ?: text, if (media == null) protocol else "main-media-v1")
        val record = json("id" to id, "text" to text, "time" to System.currentTimeMillis()/1000, "mine" to true, "version" to 1, "pending" to true)
        peers.node(peer).node("history").put(id, record)
        val outgoing = json("recipient" to peer, "client_id" to id, "ciphertext" to sealed)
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
        history.put(id,json("media" to media,"id" to id,"seq" to item.getLong("seq"),"text" to if (media == null) plaintext else "Медиа","time" to item.getLong("created_at"),
            "mine" to false,"version" to version,"edited" to (version>1)))
    }

    @Synchronized fun poll(): AccountView {
        ensureKeys()
        if (account.optJSONObject("me")?.optBoolean("show_online") == true && System.currentTimeMillis()-lastPresence>20_000) {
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
        return snapshot()
    }

    private fun snapshot(): AccountView {
        val me=account.optJSONObject("me")?.let(Person::read) ?: Person(name,0,"",null,false,false,false,false)
        val people=contacts.keys().asSequence().associateWith { Person.read(contacts.getJSONObject(it)) }
        val history=peers.keys().asSequence().associateWith {
            peers.getJSONObject(it).node("history").keys().asSequence().mapNotNull { id ->
                val data=peers.getJSONObject(it).node("history").optJSONObject(id)
                data?.let { d -> Message(d.optLong("seq"), id, d.optString("text"), d.optLong("time"), d.optBoolean("mine"),
                    d.optInt("version",1),d.optBoolean("edited"),d.optBoolean("pending"), d.optJSONObject("media")) }
            }.sortedWith(compareBy<Message>{m->m.time}.thenBy{m->m.seq}).toList()
        }
        val chats=history.mapNotNull { (user,log)->log.lastOrNull()?.let { Conversation(user,it,people[user]) } }.sortedByDescending { it.latest.time }
        return AccountView(me,chats,history,people)
    }
}

