package ru.atlas404.pcblock.store

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Test
import ru.atlas404.pcblock.proto.Problem
import ru.atlas404.pcblock.proto.Proto
import ru.atlas404.pcblock.proto.Strings

/**
 * Повтор ждущего действия после обрыва (протокол 5ж, PL-83 «двойное применение»): сервер мог принять
 * действие, а ответ не дошёл (таймаут чтения). Повтор того же действия до срока уходит теми же байтами data
 * с тем же exp и id — компьютер отсечёт его по id; запись живёт в настройках и переживает перезапуск.
 */
class HoldRetryTest {
    // 18.11.2025 18:20 UTC; срок — полночь UTC+2 (22:00 UTC).
    private val now = 1763490000000
    private val exp = 1763503200000

    /** Ключ действия — data без seq, ts, exp и id: как его строит AppViewModel.sendCommand. */
    private fun key(child: Long, delta: Int) = String(Proto.commandData("pc1", "ph1", 0, 0, child, delta), Charsets.UTF_8)

    private class Fresh(private val child: Long, private val delta: Int) {
        var calls = 0
        fun make(seq: Long, ts: Long): HoldRetry.Sent {
            calls++
            // Новое действие — срок по ближайшей полуночи после ts (после полуночи — следующие сутки).
            val e = if (ts < 1763503200000) 1763503200000 else 1763503200000 + 24 * 3600_000L
            val h = Proto.Hold(e, "id$calls-$seq")
            return HoldRetry.Sent(h, Proto.commandData("pc1", "ph1", seq, ts, child, delta, h), ts)
        }
    }

    /** Ловит: каждый повтор строит новый Hold (новый id) — «+15» после таймаута выполнится дважды (+30). */
    @Test
    fun lostAnswerRetrySameActionSendsSameIdAndBytes() {
        val kv = MapKv()
        val f = Fresh(3, 15)
        val first = HoldRetry(kv).take(key(3, 15), now) { f.make(31, now) }
        // sendHeld бросил RelayException (таймаут чтения ~10 с) — answered() не вызывался.
        // Приложение перезапущено: новая запись из тех же настроек.
        val second = HoldRetry(kv).take(key(3, 15), now + 30_000) { f.make(32, now + 30_000) }
        assertEquals(1, f.calls)
        assertEquals(Proto.Hold(exp, "id1-31"), second.hold)
        assertEquals(first.hold, second.hold)
        assertArrayEquals(first.data, second.data)
        assertArrayEquals(Proto.commandData("pc1", "ph1", 31, now, 3, 15, Proto.Hold(exp, "id1-31")), second.data)
        assertEquals(now, second.sentAtMs)
    }

    /** Ловит: повтор узнаётся только по op — «+30» после неотвеченного «+15» ушло бы байтами «+15». */
    @Test
    fun otherArgumentsOrChildGetNewId() {
        val kv = MapKv()
        val r = HoldRetry(kv)
        val a = r.take(key(3, 15), now) { Fresh(3, 15).make(31, now) }
        val b = r.take(key(3, 30), now + 1000) { Fresh(3, 30).make(32, now + 1000) }
        assertNotEquals(a.hold.id, b.hold.id)
        assertArrayEquals(Proto.commandData("pc1", "ph1", 32, now + 1000, 3, 30, b.hold), b.data)
        val c = r.take(key(4, 30), now + 2000) { HoldRetry.Sent(Proto.Hold(exp, "other"), Proto.commandData("pc1", "ph1", 33, now + 2000, 4, 30, Proto.Hold(exp, "other")), now + 2000) }
        assertEquals("other", c.hold.id)
    }

    /** Ловит: запись не снимается после ответа — следующее такое же действие отсекается компьютером как повтор. */
    @Test
    fun answeredClearsRecord() {
        val kv = MapKv()
        val f = Fresh(3, 15)
        val r = HoldRetry(kv)
        val a = r.take(key(3, 15), now) { f.make(31, now) }
        r.answered()
        val b = HoldRetry(kv).take(key(3, 15), now + 5000) { f.make(32, now + 5000) }
        assertEquals(2, f.calls)
        assertNotEquals(a.hold.id, b.hold.id)
        assertEquals(now + 5000, b.sentAtMs)
    }

    /** Ловит: после полуночи уходит вчерашний exp — сервер ответит bad_request, компьютер expired. */
    @Test
    fun pastExpiryBuildsNewHold() {
        val kv = MapKv()
        val f = Fresh(3, 15)
        HoldRetry(kv).take(key(3, 15), now) { f.make(31, now) }
        val b = HoldRetry(kv).take(key(3, 15), exp) { f.make(32, exp) }
        assertEquals(2, f.calls)
        assertEquals(Proto.Hold(exp + 24 * 3600_000L, "id2-32"), b.hold)
    }

    /** Ловит: испорченная запись в настройках роняет отправку вместо нового действия. */
    @Test
    fun brokenRecordIsIgnored() {
        val kv = MapKv()
        kv.putString(HoldRetry.KEY, "{not json")
        val f = Fresh(3, 15)
        val a = HoldRetry(kv).take(key(3, 15), now) { f.make(31, now) }
        assertEquals("id1-31", a.hold.id)
    }

    /** Ловит: при обрыве ждущего действия родитель видит «Нет связи» и не знает, что повтор безопасен. */
    @Test
    fun lostHeldActionText() {
        assertEquals(Problem.HELD_LOST, Problem.fromRelayHeld("network"))
        assertEquals(Problem.HELD_LOST, Problem.fromRelayHeld("bad_response"))
        assertEquals(Problem.BUSY, Problem.fromRelayHeld("busy"))
        assertEquals(Problem.NOT_PAIRED, Problem.fromRelayHeld("unauthorized"))
        assertEquals(
            "Не удалось связаться. Повторите: если действие уже дошло до сервера, оно не выполнится дважды",
            Strings[Problem.HELD_LOST.resName],
        )
    }
}
