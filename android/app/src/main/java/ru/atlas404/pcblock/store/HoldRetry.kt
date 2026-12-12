package ru.atlas404.pcblock.store

import org.json.JSONException
import org.json.JSONObject
import ru.atlas404.pcblock.proto.B64
import ru.atlas404.pcblock.proto.Proto
import ru.atlas404.pcblock.proto.ProtoException

/**
 * Повтор ждущего действия после обрыва (протокол 5ж; тот же приём, что NoteRetry у сообщений 5а): если на
 * отправку не пришёл ответ сервера (таймаут чтения, обрыв, ответ не разобран), сервер мог уже принять действие.
 * Повтор того же действия (тот же op, аргументы, ребёнок, привязка) до срока уходит теми же байтами data с
 * тем же exp и id: компьютер выполнит id один раз. Ответ (queued, cmdr — принято или отказ) снимает запись,
 * следующее действие получает новый id. Запись одна и лежит в настройках: переживает перезапуск приложения.
 */
class HoldRetry(private val kv: Kv) {
    /** Отправленное ждущее действие: hold — exp и id из data, sentAtMs — ts из data (время первой отправки). */
    class Sent(val hold: Proto.Hold, val data: ByteArray, val sentAtMs: Long)

    /**
     * Что отправлять. key — data действия без seq, ts, exp и id (build(peer, 0, 0, null)). Неотвеченное
     * такое же действие, срок которого не прошёл, — его Sent; иначе fresh(), запоминается до ответа.
     */
    fun take(key: String, nowMs: Long, fresh: () -> Sent): Sent {
        load()?.let { (k, s) -> if (k == key && nowMs < s.hold.exp) return s }
        val s = fresh()
        kv.putString(
            KEY,
            JSONObject()
                .put("key", key)
                .put("exp", s.hold.exp)
                .put("id", s.hold.id)
                .put("data", B64.enc(s.data))
                .put("sentAt", s.sentAtMs)
                .toString(),
        )
        return s
    }

    /** Сервер ответил (держит действие или передал ответ компьютера): повторять не нужно. */
    fun answered() = kv.putString(KEY, null)

    private fun load(): Pair<String, Sent>? {
        val raw = kv.getString(KEY) ?: return null
        return try {
            val o = JSONObject(raw)
            val id = o.getString("id")
            Pair(o.getString("key"), Sent(Proto.Hold(o.getLong("exp"), id), B64.dec(o.getString("data")), o.getLong("sentAt")))
        } catch (e: JSONException) {
            null
        } catch (e: ProtoException) {
            null
        }
    }

    companion object {
        const val KEY = "holdRetry"
    }
}
