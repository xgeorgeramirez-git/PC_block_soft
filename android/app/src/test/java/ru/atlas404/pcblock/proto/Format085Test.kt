package ru.atlas404.pcblock.proto

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.time.LocalDateTime
import java.time.ZoneId

/**
 * Часы и минуты (ТЗ 8.0 п. 10, D-118, Ruling R-7): та же таблица, что у core.FormatDuration/FormatLimit
 * (Go) и formatDuration/formatLimit (окно); остаток игр и видео (D-121), статус питания (D-119), конец дня (D-120).
 */
class Format085Test {
    private fun dur(sec: Long) = Format.duration(sec, Strings["dur_min"], Strings["dur_hm"])
    private fun lim(min: Long) = Format.limit(min, Strings["dur_min"], Strings["dur_h"], Strings["dur_hm"])

    /** Ловит: «193 мин» вместо «3 ч 13 мин»; «1 ч 00 мин» у лимита вместо «1 ч». */
    @Test
    fun durationAndLimitTable() {
        val durations = listOf(0L to "0 мин", 45L to "45 мин", 59L to "59 мин", 60L to "1 ч 00 мин", 65L to "1 ч 05 мин", 193L to "3 ч 13 мин", 150L to "2 ч 30 мин")
        for ((m, want) in durations) assertEquals("$m", want, dur(m * 60))
        val limits = listOf(
            0L to "0 мин", 45L to "45 мин", 59L to "59 мин", 60L to "1 ч", 65L to "1 ч 05 мин", 90L to "1 ч 30 мин",
            120L to "2 ч", 150L to "2 ч 30 мин", 1440L to "24 ч", -5L to "0 мин",
        )
        for ((m, want) in limits) assertEquals("$m", want, lim(m))
    }

    /** Ловит (FB-42, П1-15): копилка «150 мин» вместо «2 ч 30 мин» на карточке, экране копилки и в подтверждении. */
    @Test
    fun bankTextsUseHoursAndMinutes() {
        assertEquals("2 ч 30 мин", lim(150))
        assertEquals("В копилке 2 ч 30 мин", Strings["card_bank_min_desc"].format(lim(150)))
        assertEquals("Обнулить копилку Миши? В ней 2 ч 30 мин, всё пропадёт", Strings["bank_clear_confirm"].format("Миши", lim(150)))
        assertEquals("Обнулить копилку Миши? В ней 45 мин, всё пропадёт", Strings["bank_clear_confirm"].format("Миши", lim(45)))
        assertEquals("45 мин", Strings["card_bank_min"].format(lim(45)))
        assertEquals("1 ч", Strings["bank_min"].format(lim(60)))
        assertEquals(
            "В копилке 2 ч 30 мин, всё пропадёт. Телефон спросит ещё раз, прежде чем обнулить.",
            Strings["bank_clear_text"].format(lim(150)),
        )
    }

    private val tpl by lazy {
        Category.Tpl(
            used = Strings["card_cat_used"],
            over = Strings["card_cat_over"],
            left = Strings["card_cat_left"],
            min = Strings["dur_min"],
            h = Strings["dur_h"],
            hm = Strings["dur_hm"],
        )
    }

    /**
     * Строка игр и видео (8.3.2 п. 3, D-121) — та же таблица, что categoryLine окна (T4): leftS < 0 —
     * потрачено, 0 — «время вышло» красным, иначе «осталось … из …».
     */
    @Test
    fun categoryLineTable() {
        data class Case(val label: String, val used: Long, val lim: Long, val left: Long, val text: String, val over: Boolean)
        val games = Strings["card_games_label"]
        val video = Strings["card_video_label"]
        val cases = listOf(
            Case(games, 193 * 60, -1, -1, "Игры 3 ч 13 мин", false),
            Case(games, 0, -1, -1, "Игры 0 мин", false),
            Case(games, 3600, 3600, 0, "Игры: время вышло", true),
            Case(games, 4200, 3600, 0, "Игры: время вышло", true),
            Case(games, 2400, 3600, 1200, "Игры: осталось 20 мин из 1 ч", false),
            Case(video, 600, 1800, 1200, "Видео и соцсети: осталось 20 мин из 30 мин", false),
            Case(video, 0, 1800, 1800, "Видео и соцсети: осталось 30 мин из 30 мин", false),
            Case(games, 600, 9000, 8400, "Игры: осталось 2 ч 20 мин из 2 ч 30 мин", false),
        )
        for (c in cases) {
            val l = Category.line(c.label, c.used, c.lim, c.left, tpl)
            assertEquals(c.text, c.text, l.text)
            assertEquals(c.text, c.over, l.over)
        }
    }

    // ---------- конец дня (D-120) ----------

    @Test
    fun endOfDayIsNextLocalMidnight() {
        val msk = ZoneId.of("Europe/Moscow")
        val at = LocalDateTime.of(2026, 11, 28, 19, 42).atZone(msk).toInstant().toEpochMilli()
        val midnight = LocalDateTime.of(2026, 11, 29, 0, 0).atZone(msk).toInstant().toEpochMilli()
        assertEquals(midnight, Format.endOfDay(at, msk))
        // Ровно полночь — следующая полночь (ts < exp).
        assertEquals(midnight + 24 * 3600_000L, Format.endOfDay(midnight, msk))
        // 23:59:59.999 — через миллисекунду.
        assertEquals(midnight, Format.endOfDay(midnight - 1, msk))
        // День перевода часов (25 ч) — всё равно ≤ ts + 26 ч.
        val berlin = ZoneId.of("Europe/Berlin")
        val dst = LocalDateTime.of(2026, 10, 25, 0, 0, 1).atZone(berlin).toInstant().toEpochMilli()
        val exp = Format.endOfDay(dst, berlin)
        assertEquals(LocalDateTime.of(2026, 10, 26, 0, 0).atZone(berlin).toInstant().toEpochMilli(), exp)
        assertTrue(exp - dst <= 26 * 3600_000L)
    }

    // ---------- статус компьютера (раздел 6, D-119) ----------

    private fun rep(power: Proto.Power?, powerMs: Long = 0, ts: Long = 100) = Proto.Report(ts, emptyList(), power = power, powerMs = powerMs)

    /** Ловит: «На связи» сразу после последнего отчёта (сервер ещё помнит опрос), а надо «Компьютер выключен в …». */
    @Test
    fun powerReportWinsOverLink() {
        assertEquals(Format.PcState.Off(5000), Format.pcState(Format.Link.Online, rep(Proto.Power.OFF, 5000)))
        assertEquals(Format.PcState.Sleep(5000), Format.pcState(Format.Link.Offline(4000), rep(Proto.Power.SLEEP, 5000)))
        // powerMs нет — время отчёта.
        assertEquals(Format.PcState.Off(100), Format.pcState(null, rep(Proto.Power.OFF)))
        assertEquals(Format.PcState.Online, Format.pcState(Format.Link.Online, rep(null)))
        assertEquals(Format.PcState.Offline(4000), Format.pcState(Format.Link.Offline(4000), rep(null)))
        assertEquals(Format.PcState.Offline(4000), Format.pcState(Format.Link.Offline(4000), null))
        assertEquals(Format.PcState.Checking, Format.pcState(null, null))
        assertEquals("Компьютер выключен в 21:05", Strings["pc_power_off"].format("21:05"))
        assertEquals("Компьютер спит с 21:05", Strings["pc_power_sleep"].format("21:05"))
        assertFalse(Format.pcState(Format.Link.Online, rep(Proto.Power.OFF, 1)).online)
        assertTrue(Format.pcState(Format.Link.Online, rep(null)).online)
    }
}
