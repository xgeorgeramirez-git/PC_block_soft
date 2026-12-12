package ru.atlas404.pcblock.proto

import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test
import ru.atlas404.pcblock.net.RelayClient
import ru.atlas404.pcblock.net.RelayException
import ru.atlas404.pcblock.net.SendResult
import ru.atlas404.pcblock.store.Kv
import ru.atlas404.pcblock.store.NoteBook
import ru.atlas404.pcblock.store.SavedNote

/** Сообщение ждёт до конца дня (протокол 1.6, раздел 3 «Ждущие сообщения», 5а; FB-44, D-120, S68). */
class Note085Test {
    private val exp = 1763503200000L
    private val before = exp - 60_000
    private val after = exp + 1

    private fun mark(state: Proto.NoteState?, online: Boolean, now: Long, showSec: Int = 0, expMs: Long = exp) =
        NoteMark.of(state, showSec, online, nowMs = now, expMs = expMs)

    /** Отметки по протоколу 5а: «Ждёт…» → «Отправлено» → по состоянию; после exp без показа — «Не доставлено». */
    @Test
    fun marksAlongTheWay() {
        // Сервер ответил queued, компьютер не на связи, в отчёте id нет.
        assertEquals(NoteMark.WAITING_OFFLINE, mark(null, online = false, now = before))
        // П1-21: компьютер на связи, id в отчёте ещё нет — «Отправлено».
        assertEquals(NoteMark.SENT, mark(null, online = true, now = before))
        // Компьютер принял (queued в отчёте), ребёнок ещё не вошёл — «Отправлено», даже если компьютер снова не на связи.
        assertEquals(NoteMark.SENT, mark(Proto.NoteState.QUEUED, online = false, now = before))
        assertEquals(NoteMark.DELIVERED, mark(Proto.NoteState.SHOWN, online = true, now = before))
        assertEquals(NoteMark.READ, mark(Proto.NoteState.READ, online = true, now = before))
        assertEquals(NoteMark.NOT_DELIVERED, mark(Proto.NoteState.EXPIRED, online = true, now = before))
    }

    /**
     * Ловит: до полуночи компьютер так и не включили (или компьютер старше 0.8.5 отклонил ждущее
     * сообщение, и в отчёте id нет, П1-21) — отметка навсегда «Ждёт: компьютер не в сети».
     */
    @Test
    fun afterExpWithoutShowIsNotDelivered() {
        assertEquals(NoteMark.NOT_DELIVERED, mark(null, online = false, now = after))
        assertEquals(NoteMark.NOT_DELIVERED, mark(null, online = true, now = after))
        assertEquals(NoteMark.NOT_DELIVERED, mark(Proto.NoteState.QUEUED, online = true, now = after))
        // Показано или прочитано до полуночи — так и остаётся.
        assertEquals(NoteMark.DELIVERED, mark(Proto.NoteState.SHOWN, online = false, now = after))
        assertEquals(NoteMark.SHOWN, mark(Proto.NoteState.READ, online = false, now = after, showSec = 10))
        // Сообщение без срока (до 0.8.5) — прежние правила.
        assertEquals(NoteMark.WAITING_OFFLINE, mark(null, online = false, now = after, expMs = 0))
        assertEquals(NoteMark.SENT, mark(Proto.NoteState.QUEUED, online = true, now = after, expMs = 0))
    }

    private class MapKv : Kv {
        val m = HashMap<String, Any>()
        override fun getString(key: String): String? = m[key] as? String
        override fun putString(key: String, value: String?) {
            if (value == null) m.remove(key) else m[key] = value
        }
        override fun getInt(key: String, def: Int): Int = m[key] as? Int ?: def
        override fun putInt(key: String, value: Int) {
            m[key] = value
        }
    }

    /** Ловит: срок не сохраняется, и после перезапуска приложения «Не доставлено» не наступает. */
    @Test
    fun noteBookKeepsExp() {
        val kv = MapKv()
        NoteBook(kv).add(SavedNote("n1", 3, "Пора ужинать", 0, before, expMs = exp))
        NoteBook(kv).add(SavedNote("n0", 3, "Старое", 0, before - 1))
        val all = NoteBook(kv).all().associateBy { it.id }
        assertEquals(exp, all["n1"]!!.expMs)
        assertEquals(0L, all["n0"]!!.expMs)
        // Сохранённое 0.8.4 (поля exp нет) читается со сроком 0.
        kv.putString(NoteBook.NOTES, "[{\"id\":\"x\",\"child\":3,\"text\":\"t\",\"showSec\":0,\"sentAt\":5,\"state\":\"\"}]")
        assertEquals(0L, NoteBook(kv).all().single().expMs)
    }

    // ---------- ответ сервера на phone/send с holdUntilMs ----------

    /** Ловит: {"queued":true} принят за сбой ответа («Ответ компьютера не прошёл проверку»). */
    @Test
    fun sendReplyQueuedOrMsg() {
        assertEquals(SendResult.Queued(), RelayClient.parseSend(JSONObject("{\"queued\":true,\"serverNowMs\":5}")))
        val r = RelayClient.parseSend(JSONObject("{\"reply\":{\"id\":\"m1\",\"from\":\"pc\",\"kind\":\"noter\",\"body\":{\"data\":\"a\",\"sig\":\"b\"}}}"))
        assertTrue(r is SendResult.Reply)
        assertEquals("noter", (r as SendResult.Reply).msg.kind)
        for (bad in listOf("{}", "{\"queued\":false}", "{\"reply\":5}")) {
            try {
                RelayClient.parseSend(JSONObject(bad))
                fail("принят $bad")
            } catch (e: RelayException) {
                assertEquals(RelayClient.BAD_RESPONSE, e.code)
            }
        }
    }

    /** Тело phone/send сообщения: holdUntilMs рядом с kind и body (раздел 3), то же число, что exp. */
    @Test
    fun sendBodyHasHoldUntil() {
        val body = RelayClient.sendBody(Proto.KIND_NOTE, JSONObject().put("data", "a").put("sig", "b"), holdUntilMs = exp)
        assertEquals(exp, body.getLong("holdUntilMs"))
        assertEquals("note", body.getString("kind"))
        val plain = RelayClient.sendBody(Proto.KIND_CMD, JSONObject(), holdUntilMs = null)
        assertTrue(!plain.has("holdUntilMs"))
    }
}
