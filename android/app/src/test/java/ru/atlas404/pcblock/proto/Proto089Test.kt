package ru.atlas404.pcblock.proto

import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import ru.atlas404.pcblock.net.RelayClient
import ru.atlas404.pcblock.net.SendResult
import ru.atlas404.pcblock.store.ActPhase
import ru.atlas404.pcblock.store.ActionBook
import ru.atlas404.pcblock.store.MapKv
import ru.atlas404.pcblock.store.SavedAction
import java.time.ZoneOffset

/** Раунд 0.8.9, протокол 1.8: перерывы с телефона (FB-55), «не в сети» только по правде (FB-57), два ребёнка (FB-56). */
class Proto089Test {
    private val zone = ZoneOffset.UTC
    private val now = 1763490000000

    private fun act(id: String, child: Long) =
        SavedAction(id = id, holdId = "h-$id", child = child, op = "extra", label = "+15 мин", sentAtMs = now, expMs = now + 3600_000)

    /** Ловит: «Ждёт: компьютер не в сети» про компьютер на связи — жалоба заказчика 29.12.2026. */
    @Test
    fun waitingSaysOfflineOnlyWhenOffline() {
        val on = ActionBook.view(act("a", 3), now + 1000, zone, pcOnline = true)!!
        assertEquals(ActMark.SENDING, on.mark)
        assertTrue("отмена ещё возможна", on.canCancel)
        assertEquals(ActMark.WAITING, ActionBook.view(act("a", 3), now + 1000, zone, pcOnline = false)!!.mark)
        assertEquals("Передаём на компьютер…", Strings["act_mark_sending"])
        assertEquals("Компьютер на связи и выполняет действие. Итог скоро появится", Strings["act_queued_online"])
        // Полночь прошла — «не включали» главнее связи.
        assertEquals(ActMark.NOT_RUN, ActionBook.view(act("a", 3), now + 3600_001, zone, pcOnline = true)!!.mark)
        assertEquals(ActMark.HANDED, ActionBook.view(act("a", 3).copy(phase = ActPhase.HANDED), now + 1000, zone, pcOnline = true)!!.mark)
    }

    /** Ловит: поля сервера 1.8 не читаются или без них (сервер 1.7) телефон считает компьютер не на связи. */
    @Test
    fun queuedCarriesPcState() {
        assertEquals(
            SendResult.Queued("h1", online = true, handed = false),
            RelayClient.parseSend(JSONObject("{\"queued\":true,\"holdId\":\"h1\",\"online\":true,\"handed\":false}")),
        )
        val old = RelayClient.parseSend(JSONObject("{\"queued\":true,\"holdId\":\"h1\"}")) as SendResult.Queued
        assertNull(old.online)
        assertNull(old.handed)
    }

    /** Ловит: компьютер проснулся и опрашивает сервер, а телефон до нового отчёта пишет «Компьютер спит». */
    @Test
    fun awakePcIsOnlineBeforeNewReport() {
        val rep = Proto.Report(100, emptyList(), power = Proto.Power.SLEEP, powerMs = 1_000_000)
        assertEquals(Format.PcState.Sleep(1_000_000), Format.pcState(Format.Link.Online, rep, lastSeenMs = 1_025_000))
        assertEquals(Format.PcState.Online, Format.pcState(Format.Link.Online, rep, lastSeenMs = 1_090_001))
        assertEquals(Format.PcState.Sleep(1_000_000), Format.pcState(Format.Link.Offline(1_090_001), rep, lastSeenMs = 1_090_001))
    }

    /** Ловит: команда не того вида или не ждёт выключенный компьютер. */
    @Test
    fun breakSetData() {
        assertEquals(
            "{\"v\":1,\"t\":\"cmd\",\"pc\":\"pc-vector\",\"phone\":\"phone-vector\",\"seq\":25,\"ts\":1763490000000,\"child\":3,\"op\":\"breakSet\",\"on\":false}",
            String(Proto.breakSetData("pc-vector", "phone-vector", 25, now, 3, false), Charsets.UTF_8),
        )
        assertTrue(Proto.heldOp(Proto.OP_BREAK_SET))
        assertEquals(Problem.PC_OLD_RULES, Problem.fromCmd("range", Proto.OP_BREAK_SET))
    }

    /** Ловит: кнопка «Убрать перерыв» во время самого перерыва или без объявленного. */
    @Test
    fun aheadRest() {
        val c = Proto.Child(3, "Миша", 0, 60, 0, false)
        assertNull(c.aheadRestAtMs)
        assertNull(c.breaksOn)
        assertEquals(5L, c.copy(restAtMs = 5).aheadRestAtMs)
        assertNull(c.copy(rest = Proto.Rest.ACTIVE, restAtMs = 5).aheadRestAtMs)
    }

    /** Ловит (FB-56): итог действия одного ребёнка закрывает строку другого. */
    @Test
    fun twoKidsKeepTheirOwnActions() {
        val b = ActionBook(MapKv())
        b.add(act("a", 3))
        b.add(act("b", 4))
        b.apply(listOf(Proto.ActStatus("b", 4, "extra", Proto.ActState.DONE, "Добавлено 15 минут", "", now)), now + 1000)
        val byChild = b.visible(now + 2000, zone, pcOnline = true).associate { it.action.child to it.mark }
        assertEquals(mapOf(3L to ActMark.SENDING, 4L to ActMark.DONE), byChild)
        // Чужой ребёнок с тем же id — не наш итог.
        b.apply(listOf(Proto.ActStatus("a", 4, "extra", Proto.ActState.DONE, "", "", now)), now + 3000)
        assertEquals(ActMark.SENDING, b.visible(now + 4000, zone, pcOnline = true).first { it.action.id == "a" }.mark)
    }
}
