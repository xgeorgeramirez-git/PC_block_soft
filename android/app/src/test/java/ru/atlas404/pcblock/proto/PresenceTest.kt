package ru.atlas404.pcblock.proto

import org.junit.Assert.assertEquals
import org.junit.Test

/**
 * Строка присутствия на карточке и в «Статистике за сегодня» (FR-43, FB-48, D-125, R-7): сидит — «За компьютером
 * с <первый вход>», не сидит — «Не за компьютером с <встал>»; последний отчёт перед выключением или сном —
 * сидевший встал в момент powerMs, даже если компьютер до 0.8.7 прислал nowAt:true.
 */
class PresenceTest {
    private val first = 1763463600000
    private val since = 1763485200000
    private val power = 1763490016000
    private val ts = 1763490020000

    private fun today(nowAt: Boolean, sinceMs: Long = since) = Proto.Today(
        firstMs = first, nowAt = nowAt, sinceMs = sinceMs, usedSec = 0, leftSec = 0, gamesSec = 0, studySec = 0,
        videoSec = 0, programs = emptyList(), sites = emptyList(), morePrograms = 0, moreSites = 0, violations = 0,
        bypass = 0, asOfMs = ts,
    )

    private fun child(t: Proto.Today?) = Proto.Child(3, "Миша", 0, 0, 0, false, today = t)

    private fun report(c: Proto.Child, p: Proto.Power? = null, pMs: Long = 0) = Proto.Report(ts, listOf(c), power = p, powerMs = pMs)

    @Test
    fun ordinaryReport() {
        assertEquals(Presence.AtSince(since), Presence.of(child(today(true)), report(child(today(true)))))
        assertEquals(Presence.AwaySince(since), Presence.of(child(today(false)), report(child(today(false)))))
        assertEquals(Presence.Away, Presence.of(child(today(false, 0)), report(child(today(false, 0)))))
        // Статистики нет (компьютер до 0.8.2) — «данные на» время отчёта.
        assertEquals(Presence.DataAt(ts), Presence.of(child(null), report(child(null))))
    }

    /** Ловит FB-48: после выключения телефон писал «За компьютером с 18:20» до следующего включения. */
    @Test
    fun powerReportSatDownChildStoodUp() {
        for (p in Proto.Power.values()) {
            val c = child(today(true))
            assertEquals(p.name, Presence.AwaySince(power), Presence.of(c, report(c, p, power)))
            // powerMs нет — время отчёта.
            assertEquals(p.name, Presence.AwaySince(ts), Presence.of(c, report(c, p, 0)))
        }
    }

    /** Не сидевший к выключению — прежнее «Не за компьютером с» (раздел 6: у остальных sinceMs прежний). */
    @Test
    fun powerReportKeepsAwaySince() {
        val c = child(today(false))
        assertEquals(Presence.AwaySince(since), Presence.of(c, report(c, Proto.Power.OFF, power)))
        val none = child(null)
        assertEquals(Presence.DataAt(ts), Presence.of(none, report(none, Proto.Power.OFF, power)))
    }
}
