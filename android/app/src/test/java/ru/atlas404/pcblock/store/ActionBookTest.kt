package ru.atlas404.pcblock.store

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import ru.atlas404.pcblock.proto.ActMark
import ru.atlas404.pcblock.proto.ActReason
import ru.atlas404.pcblock.proto.Proto
import ru.atlas404.pcblock.proto.Strings
import java.time.ZoneOffset

/**
 * Список ждущих действий телефона (FR-49, протокол 5ж): «Ждёт: компьютер не в сети» с «Отменить»,
 * «Отменено» на секунду, «Уже у компьютера», итог из acts (главнее отмены и «компьютер не включали»),
 * выполненное пропадает через минуту, не выполненное — по «Убрать» или в следующую полночь.
 */
class ActionBookTest {
    private val zone = ZoneOffset.ofHours(2)

    // 18.11.2025 18:20 UTC = 20:20 по поясу телефона; срок — полночь UTC+2 (22:00 UTC).
    private val sent = 1763490000000
    private val exp = 1763503200000
    private val dayMs = 24 * 3600_000L

    private fun act(id: String, child: Long = 3, op: String = "extra", label: String = "+15 мин", sentAt: Long = sent, key: String = "") =
        SavedAction(id = id, holdId = "h-$id", child = child, op = op, label = label, sentAtMs = sentAt, expMs = exp, key = key)

    private fun status(id: String, state: Proto.ActState, child: Long = 3, op: String = "extra", message: String = "", error: String = "") =
        Proto.ActStatus(id, child, op, state, message, error, atMs = sent + 60_000)

    private fun book() = ActionBook(MapKv())

    private fun only(b: ActionBook, now: Long) = b.visible(now, zone).single()

    @Test
    fun keepsSentActionsInOrder() {
        val kv = MapKv()
        val b = ActionBook(kv)
        b.add(act("b", sentAt = sent + 1000))
        b.add(act("a"))
        assertEquals(listOf("a", "b"), ActionBook(kv).all().map { it.id })
        assertEquals("h-a", ActionBook(kv).all().first().holdId)
    }

    @Test
    fun waitingUntilMidnightThenNotRun() {
        val b = book()
        b.add(act("a"))
        val w = only(b, sent + 1000)
        assertEquals(ActMark.WAITING, w.mark)
        assertTrue(w.canCancel)
        assertFalse(w.canClose)
        val late = only(b, exp + 1)
        assertEquals(ActMark.NOT_RUN, late.mark)
        assertFalse(late.canCancel)
        assertTrue(late.canClose)
        // Гаснет в следующую полночь после срока.
        assertTrue(b.visible(exp + dayMs, zone).isEmpty())
    }

    @Test
    fun doneShowsMessageForAMinute() {
        val b = book()
        b.add(act("a"))
        val now = sent + 3600_000
        val changed = b.apply(listOf(status("a", Proto.ActState.DONE, message = "Добавлено 15 минут")), now)
        assertEquals(listOf("a"), changed.map { it.id })
        val v = only(b, now + 1000)
        assertEquals(ActMark.DONE, v.mark)
        assertEquals("Добавлено 15 минут", v.action.message)
        assertFalse(v.canCancel)
        assertTrue(b.visible(now + 60_001, zone).isEmpty())
        // Тот же итог второй раз — ничего не меняется.
        assertTrue(b.apply(listOf(status("a", Proto.ActState.DONE, message = "Добавлено 15 минут")), now + 2000).isEmpty())
    }

    /** Итог из acts главнее «Отменено» и «компьютер не включали» (FR-49, П6). */
    @Test
    fun resultBeatsCancelAndExpiry() {
        val b = book()
        b.add(act("a"))
        b.add(act("b", sentAt = sent + 1))
        b.cancelAnswer("a", canceled = true, nowMs = sent + 5000)
        assertEquals(ActMark.CANCELED, b.visible(sent + 5500, zone).first { it.action.id == "a" }.mark)
        val after = exp + 3600_000
        b.apply(listOf(status("a", Proto.ActState.DONE, message = "Добавлено 15 минут"), status("b", Proto.ActState.DONE, message = "Добавлено 15 минут")), after)
        val marks = b.visible(after + 1000, zone).associate { it.action.id to it.mark }
        assertEquals(mapOf("a" to ActMark.DONE, "b" to ActMark.DONE), marks)
    }

    @Test
    fun canceledShowsForASecond() {
        val b = book()
        b.add(act("a"))
        b.cancelAnswer("a", canceled = true, nowMs = sent + 5000)
        val v = only(b, sent + 5500)
        assertEquals(ActMark.CANCELED, v.mark)
        assertFalse(v.canCancel)
        assertTrue(b.visible(sent + 6001, zone).isEmpty())
    }

    /** Компьютер уже забрал: «Уже у компьютера», отменить нельзя, ждём итог. */
    @Test
    fun handedCannotBeCanceled() {
        val b = book()
        b.add(act("a"))
        b.cancelAnswer("a", canceled = false, nowMs = sent + 5000)
        val v = only(b, sent + 6000)
        assertEquals(ActMark.HANDED, v.mark)
        assertFalse(v.canCancel)
        assertFalse(v.canClose)
    }

    @Test
    fun failedReasons() {
        val b = book()
        b.add(act("r", op = "rulesSet", label = "Лимиты"))
        b.add(act("d", child = 0, op = "decide", key = "k1"))
        b.add(act("p", child = 0, op = "promoDelete"))
        b.add(act("c", child = 0, op = "promoCreate"))
        b.add(act("i", op = "rulesSet"))
        b.add(act("u", op = "bankAdd"))
        b.add(act("e"))
        b.add(act("n", child = 9))
        val now = sent + 3600_000
        b.apply(
            listOf(
                status("r", Proto.ActState.FAILED, op = "rulesSet", error = "changed"),
                status("d", Proto.ActState.FAILED, child = 0, op = "decide", error = "not_found"),
                status("p", Proto.ActState.FAILED, child = 0, op = "promoDelete", error = "not_found"),
                status("c", Proto.ActState.FAILED, child = 0, op = "promoCreate", error = "promo_exists"),
                status("i", Proto.ActState.FAILED, op = "rulesSet", error = "invalid", message = "Не больше 24 ч"),
                status("u", Proto.ActState.UNKNOWN, op = "bankAdd"),
                status("e", Proto.ActState.FAILED, error = "expired"),
                status("n", Proto.ActState.FAILED, child = 9, error = "no_child"),
            ),
            now,
        )
        val v = b.visible(now + 1000, zone).associateBy { it.action.id }
        assertEquals(ActReason.CHANGED, v.getValue("r").reason)
        assertEquals(ActReason.DECIDED, v.getValue("d").reason)
        assertEquals(ActReason.PROMO_GONE, v.getValue("p").reason)
        assertEquals(ActReason.PROMO_EXISTS, v.getValue("c").reason)
        assertNull(v.getValue("i").reason) // своё сообщение компьютера
        assertEquals("Не больше 24 ч", v.getValue("i").action.message)
        assertEquals(ActMark.UNKNOWN, v.getValue("u").mark)
        assertEquals(ActReason.NOT_RUN, v.getValue("e").reason)
        assertEquals(ActReason.NO_CHILD, v.getValue("n").reason)
        for (x in v.values.filter { it.mark == ActMark.FAILED || it.mark == ActMark.UNKNOWN }) {
            assertTrue(x.action.id, x.canClose)
            assertFalse(x.action.id, x.canCancel)
        }
        // Не выполненное держится до следующей полуночи после итога.
        assertEquals(8, b.visible(exp - 1, zone).size)
        assertTrue(b.visible(exp + 1, zone).isEmpty())
    }

    @Test
    fun closeRemoves() {
        val b = book()
        b.add(act("a"))
        b.add(act("b", sentAt = sent + 1))
        b.close("a")
        assertEquals(listOf("b"), b.all().map { it.id })
    }

    /** Итог с тем же id, но про другого ребёнка — чужой: не применяется. */
    @Test
    fun foreignChildIgnored() {
        val b = book()
        b.add(act("a"))
        assertTrue(b.apply(listOf(status("a", Proto.ActState.DONE, child = 4)), sent + 1000).isEmpty())
        assertEquals(ActMark.WAITING, only(b, sent + 2000).mark)
    }

    @Test
    fun pruneDropsHiddenAndCaps() {
        val b = book()
        for (i in 0 until ActionBook.KEEP + 5) b.add(act("a$i", sentAt = sent + i))
        assertEquals(ActionBook.KEEP, b.all().size)
        assertEquals("a5", b.all().first().id)
        b.prune(exp + dayMs, zone)
        assertTrue(b.all().isEmpty())
    }

    @Test
    fun brokenStoreIsEmpty() {
        val kv = MapKv()
        kv.putString(ActionBook.KEY, "{oops")
        assertTrue(ActionBook(kv).all().isEmpty())
        kv.putString(ActionBook.KEY, "[1,{\"id\":\"\"},{\"id\":\"x\",\"holdId\":\"h\",\"child\":3,\"op\":\"extra\",\"label\":\"+15 мин\",\"sentAt\":5,\"exp\":9,\"phase\":\"weird\"}]")
        val list = ActionBook(kv).all()
        assertEquals(1, list.size)
        assertEquals(ActPhase.WAITING, list.single().phase)
    }

    /** Тексты FR-49 дословно; каждый resName есть в strings.xml. */
    @Test
    fun textsOfFr49() {
        for (m in ActMark.values()) assertTrue(m.resName, Strings.all.containsKey(m.resName))
        for (r in ActReason.values()) assertTrue(r.resName, Strings.all.containsKey(r.resName))
        assertEquals("Ждёт: компьютер не в сети", Strings[ActMark.WAITING.resName])
        assertEquals("Уже у компьютера", Strings[ActMark.HANDED.resName])
        assertEquals("Отменено", Strings[ActMark.CANCELED.resName])
        assertEquals("Выполнено: %1\$s", Strings[ActMark.DONE.resName])
        assertEquals("Не выполнено: %1\$s", Strings[ActMark.FAILED.resName])
        assertEquals("Итог неизвестен, проверьте на компьютере", Strings[ActMark.UNKNOWN.resName])
        assertEquals("Не выполнено: компьютер не включали", Strings[ActMark.NOT_RUN.resName])
        assertEquals("правила изменились на компьютере", Strings[ActReason.CHANGED.resName])
        assertEquals("решение уже принято", Strings[ActReason.DECIDED.resName])
        assertEquals("кода уже нет", Strings[ActReason.PROMO_GONE.resName])
        assertEquals("такой код уже есть", Strings[ActReason.PROMO_EXISTS.resName])
        assertEquals("ребёнок не найден", Strings[ActReason.NO_CHILD.resName])
        assertEquals("Отменить", Strings["act_cancel"])
        assertEquals("Ждёт компьютера", Strings["act_block_waiting"])
        assertEquals("Решение ждёт компьютер", Strings["act_decide_waiting"])
    }
}
