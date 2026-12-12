package ru.atlas404.pcblock.proto

import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import ru.atlas404.pcblock.store.RulesBook
import java.io.File

/**
 * Экран «Лимиты и запретные часы» (FR-48, D-122, протокол 1.6, раздел 5е; UX-сценарии 4, 5): правки,
 * проверки теми же правилами и текстами, что окно родителя, сборка rulesSet, ответы ok/changed/invalid.
 */
class RulesModelTest {
    private val week = (1..7).map { Proto.RuleLimit(it, 120, false, 60, false, 0, true) }
    private val rules = Proto.Rules(3, "L1", week, "F1", listOf(Proto.RuleInterval(5, 1260, 420)))
    private val ts = 1763490000000

    private fun loaded() = RulesModel.loaded(RulesModel.open(3, null), rules, ts)

    @Test
    fun openShowsStoredUntilLoaded() {
        val s0 = RulesModel.open(3, null)
        assertNull(s0.base)
        assertFalse(RulesModel.dirty(s0))
        val s = RulesModel.open(3, RulesBook.Entry(rules, ts))
        assertEquals(rules, s.base)
        assertEquals(ts, s.asOfMs)
        assertEquals("2", s.days[0].total.h)
        assertEquals("00", s.days[0].total.m)
        assertFalse(RulesModel.dirty(s))
    }

    /** Ловит: «Как в понедельник» не трогает пятницу или задевает субботу; «Как в субботу» не копирует флаги. */
    @Test
    fun copyMondayAndSaturday() {
        var s = loaded()
        s = RulesModel.setCell(s, 1, RulesModel.Col.TOTAL, "1", "30")
        s = RulesModel.setUnlimited(s, 1, RulesModel.Col.GAMES, true)
        s = RulesModel.copyMonday(s)
        for (wd in 2..5) {
            assertEquals("$wd", 90, RulesModel.wire(s)!![wd - 1].totalMin)
            assertTrue("$wd", RulesModel.wire(s)!![wd - 1].gamesUnlimited)
        }
        assertEquals(120, RulesModel.wire(s)!![5].totalMin) // суббота не тронута
        s = RulesModel.setUnlimited(s, 6, RulesModel.Col.TOTAL, true)
        s = RulesModel.copySaturday(s)
        assertTrue(RulesModel.wire(s)!![6].unlimited)
        assertFalse(RulesModel.wire(s)!![4].unlimited)
    }

    /** Ловит (S69): 25 ч уходит на компьютер или ошибка не у того поля. */
    @Test
    fun overDayIsFieldErrorAndNothingSent() {
        var s = RulesModel.setCell(loaded(), 1, RulesModel.Col.TOTAL, "25", "00")
        assertEquals(mapOf("limits.1" to RulesModel.Err.OVER_DAY), RulesModel.errors(s))
        assertTrue(RulesModel.dirty(s))
        assertNull(RulesModel.request(s))
        // 24 ч 00 мин — можно, 24 ч 01 мин — нельзя (как окно: больше 1440 минут).
        s = RulesModel.setCell(s, 1, RulesModel.Col.TOTAL, "24", "00")
        assertTrue(RulesModel.errors(s).isEmpty())
        s = RulesModel.setUnlimited(s, 3, RulesModel.Col.VIDEO, false)
        s = RulesModel.setCell(s, 3, RulesModel.Col.VIDEO, "24", "01")
        assertEquals(mapOf("video.3" to RulesModel.Err.OVER_DAY), RulesModel.errors(s))
        // «Без лимита» — минуты не проверяются и не уходят.
        s = RulesModel.setUnlimited(s, 3, RulesModel.Col.VIDEO, true)
        assertTrue(RulesModel.errors(s).isEmpty())
    }

    /** Минуты поля — только 0…59 (маска), часы — две цифры; пустое поле — 0. */
    @Test
    fun fieldInputs() {
        assertEquals("59", RulesModel.maskMinutes("75"))
        assertEquals("5", RulesModel.maskMinutes("5"))
        assertEquals("", RulesModel.maskMinutes("ab"))
        assertEquals("25", RulesModel.maskHours("257"))
        val s = RulesModel.setCell(loaded(), 2, RulesModel.Col.GAMES, "", "")
        assertEquals(0, RulesModel.wire(s)!![1].gamesMin)
    }

    /** Снятие «Без лимита» у дня без минут даёт шаблон, а не «компьютером нельзя» (как окно, toggleUnlimited). */
    @Test
    fun unlimitedOffFallback() {
        val zero = Proto.Rules(3, "L1", (1..7).map { Proto.RuleLimit(it, 0, true, 0, true, 0, true) }, "F1", emptyList())
        var s = RulesModel.loaded(RulesModel.open(3, null), zero, ts)
        s = RulesModel.setUnlimited(s, 1, RulesModel.Col.TOTAL, false)
        s = RulesModel.setUnlimited(s, 6, RulesModel.Col.TOTAL, false)
        s = RulesModel.setUnlimited(s, 1, RulesModel.Col.GAMES, false)
        val w = RulesModel.wire(s)!!
        assertEquals(120, w[0].totalMin)
        assertEquals(240, w[5].totalMin)
        assertEquals(60, w[0].gamesMin)
        assertFalse(w[0].gamesUnlimited)
    }

    /** Ловит: «Отменить изменения» оставляет «Сохранить»; одинаковое значение считается изменением. */
    @Test
    fun dirtyAndReset() {
        var s = loaded()
        s = RulesModel.setCell(s, 1, RulesModel.Col.TOTAL, "1", "30")
        assertTrue(RulesModel.dirty(s))
        s = RulesModel.reset(s)
        assertFalse(RulesModel.dirty(s))
        // Набрали то же самое другим видом («02» часов) — не изменение.
        s = RulesModel.setCell(s, 1, RulesModel.Col.TOTAL, "02", "0")
        assertFalse(RulesModel.dirty(s))
        // У «Без лимита» минуты не сравниваются.
        val u = RulesModel.setUnlimited(s, 2, RulesModel.Col.VIDEO, true)
        assertFalse(RulesModel.dirty(u))
    }

    /** Ловит (S69, раздел 5е): уходят обе части, хотя менялась одна, или часть без своей версии. */
    @Test
    fun requestSendsOnlyChangedParts() {
        val s0 = loaded()
        assertNull(RulesModel.request(s0))
        val lim = RulesModel.request(RulesModel.setCell(s0, 1, RulesModel.Col.TOTAL, "1", "30"))!!
        assertEquals("L1", lim.limits!!.ver)
        assertEquals(90, lim.limits!!.items[0].totalMin)
        assertNull(lim.forbid)
        val f = RulesModel.request(RulesModel.addInterval(s0, 1, 600, 660))!!
        assertNull(f.limits)
        assertEquals("F1", f.forbid!!.ver)
        assertEquals(listOf(Proto.RuleInterval(1, 600, 660), Proto.RuleInterval(5, 1260, 420)), f.forbid!!.items)
        // Байты команды собираются (вид раздела 5е верен).
        Proto.rulesSetData("p", "f", 1, 1, 3, limits = lim.limits, forbid = f.forbid)
    }

    /** Ловит (UX-сценарий 5): седьмой промежуток добавляется, или «Добавить» недоступна раньше времени. */
    @Test
    fun sixIntervalsPerDay() {
        var s = loaded()
        for (i in 0 until 6) {
            assertTrue(RulesModel.canAdd(s, 2))
            s = RulesModel.addInterval(s, 2, i * 60, i * 60 + 30)
        }
        assertFalse(RulesModel.canAdd(s, 2))
        assertEquals(6, RulesModel.dayIntervals(s, 2).size)
        assertEquals(s, RulesModel.addInterval(s, 2, 900, 930)) // не добавился
        assertTrue(RulesModel.canAdd(s, 3))
        // Правка и удаление по номеру в дне.
        s = RulesModel.replaceInterval(s, 2, 0, 30, 45)
        assertEquals(Proto.RuleInterval(2, 30, 45), RulesModel.dayIntervals(s, 2)[0])
        s = RulesModel.removeInterval(s, 2, 0)
        assertEquals(5, RulesModel.dayIntervals(s, 2).size)
        assertTrue(RulesModel.canAdd(s, 2))
    }

    /** Ловит: «с 10:00 до 10:00» сохраняется; «25:00» принимается; ошибка не у того поля. */
    @Test
    fun intervalChecks() {
        assertEquals(1260, RulesModel.parseClock("21:00"))
        assertEquals(425, RulesModel.parseClock("7:05"))
        assertNull(RulesModel.parseClock("24:00"))
        assertNull(RulesModel.parseClock("21"))
        assertEquals("21:0", RulesModel.maskClock("210"))
        assertEquals("07:30", RulesModel.maskClock("730"))
        assertEquals(RulesModel.IvCheck(RulesModel.Err.SAME, "end"), RulesModel.checkInterval("10:00", "10:00"))
        assertEquals(RulesModel.IvCheck(RulesModel.Err.RANGE, "start"), RulesModel.checkInterval("", "10:00"))
        assertEquals(RulesModel.IvCheck(RulesModel.Err.RANGE, "end"), RulesModel.checkInterval("09:00", "9"))
        assertNull(RulesModel.checkInterval("21:00", "07:00"))
        assertEquals("21:00", RulesModel.clockText(1260))
        assertEquals("07:05", RulesModel.clockText(425))
        assertTrue(RulesModel.crossesMidnight(Proto.RuleInterval(5, 1260, 420)))
        assertFalse(RulesModel.crossesMidnight(Proto.RuleInterval(5, 600, 660)))
        assertEquals(6, RulesModel.nextDay(5))
        assertEquals(1, RulesModel.nextDay(7))
    }

    /** П1-25: тексты ошибок — дословно те же, что окно (internal/service/texts.go). */
    @Test
    fun errorTextsMatchWindow() {
        val go = goTexts()
        assertEquals(go.getValue("textLimitTooBig"), Strings[RulesModel.Err.OVER_DAY.resName])
        assertEquals(go.getValue("textLimitNegative"), Strings[RulesModel.Err.NEGATIVE.resName])
        assertEquals(go.getValue("textIntervalSame"), Strings[RulesModel.Err.SAME.resName])
        assertEquals(go.getValue("textIntervalRange"), Strings[RulesModel.Err.RANGE.resName])
        assertEquals(go.getValue("textSaved"), "Сохранено. Новые правила уже действуют")
        assertEquals("Не больше 6 промежутков в день", Strings[RulesModel.Err.DAY_FULL.resName])
    }

    private fun goTexts(): Map<String, String> {
        val f = listOf("../../internal/service/texts.go", "../internal/service/texts.go", "internal/service/texts.go")
            .map(::File).firstOrNull { it.exists() } ?: error("texts.go не найден")
        val re = Regex("""^\s*(text\w+)\s*=\s*"([^"]*)"""", RegexOption.MULTILINE)
        return re.findAll(f.readText(Charsets.UTF_8)).associate { it.groupValues[1] to it.groupValues[2] }
    }

    // ---------- ответы компьютера ----------

    private fun reply(ok: Boolean, error: String = "", rules: Proto.Rules? = null, field: String = "", idx: Int? = null, msg: String = "") =
        Proto.CmdReply(ok, msg, error, null, null, ts = ts + 60_000, rules = rules, field = field, forbidIdx = idx)

    /** ok — экран берёт правила ответа: изменений нет, «данные на» — время ответа. */
    @Test
    fun okReplyTakesRules() {
        val edited = RulesModel.setCell(loaded(), 1, RulesModel.Col.TOTAL, "1", "30")
        val saved = rules.copy(limitsVer = "L2", limits = week.map { if (it.weekday == 1) it.copy(totalMin = 90) else it })
        val s = RulesModel.onReply(edited, reply(true, rules = saved, msg = "Сохранено. Новые правила уже действуют"))
        assertFalse(RulesModel.dirty(s))
        assertEquals("L2", s.base!!.limitsVer)
        assertEquals(ts + 60_000, s.asOfMs)
        assertFalse(s.changed)
    }

    /** Ловит (UX-сценарий 4): changed молча заменяет правки родителя свежими правилами. */
    @Test
    fun changedKeepsEditsUntilReload() {
        val edited = RulesModel.setCell(loaded(), 1, RulesModel.Col.TOTAL, "1", "30")
        val fresh = rules.copy(limitsVer = "L9", limits = week.map { it.copy(totalMin = 200) })
        val s = RulesModel.onReply(edited, reply(false, "changed", rules = fresh))
        assertTrue(s.changed)
        assertEquals("1", s.days[0].total.h)
        assertEquals("30", s.days[0].total.m)
        assertNull(RulesModel.request(s)) // пока не загрузил заново, повторно не шлём со старой версией
        val r = RulesModel.reload(s)
        assertFalse(r.changed)
        assertEquals("L9", r.base!!.limitsVer)
        assertEquals("3", r.days[0].total.h)
        assertEquals("20", r.days[0].total.m)
        assertFalse(RulesModel.dirty(r))
    }

    /** invalid — текст компьютера у поля; у промежутка — по forbidIdx отправленного списка. */
    @Test
    fun invalidReplyMarksField() {
        val edited = RulesModel.addInterval(loaded(), 1, 600, 660)
        val s = RulesModel.onReply(edited, reply(false, "invalid", field = "end", idx = 1, msg = "Начало и конец совпадают"))
        assertEquals("Начало и конец совпадают", s.pc?.message)
        assertEquals("end", s.pc?.field)
        // Отправлено [пн 10:00-11:00, пт 21:00-07:00]: номер 1 — пятничный.
        assertEquals(Proto.RuleInterval(5, 1260, 420), s.pc?.interval)
        assertTrue(RulesModel.dirty(s))
        // Правка снимает отметку компьютера.
        val e = RulesModel.setCell(s, 1, RulesModel.Col.TOTAL, "3", "00")
        assertNull(e.pc)
        val lim = RulesModel.onReply(edited, reply(false, "invalid", field = "games.2", msg = "Не больше 24 ч"))
        assertEquals("games.2", lim.pc?.field)
        assertNull(lim.pc?.interval)
    }

    // ---------- хранение последних правил ----------

    private class MapKv : ru.atlas404.pcblock.store.Kv {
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

    /** Ловит: без связи нечего показать (правила не сохранились) или правила одного ребёнка затирают другого. */
    @Test
    fun rulesBookKeepsPerChild() {
        val kv = MapKv()
        RulesBook(kv).save(rules, ts)
        RulesBook(kv).save(rules.copy(child = 4, limitsVer = "L4"), ts + 1)
        val e = RulesBook(kv).get(3)
        assertNotNull(e)
        assertEquals(rules, e!!.rules)
        assertEquals(ts, e.ts)
        assertEquals("L4", RulesBook(kv).get(4)!!.rules.limitsVer)
        assertNull(RulesBook(kv).get(5))
        kv.putString(RulesBook.KEY, "мусор")
        assertNull(RulesBook(kv).get(3))
        // JSON правил — того же вида, что поле rules протокола.
        val o = JSONObject(Proto.rulesJson(rules))
        assertEquals(7, o.getJSONArray("limits").length())
        assertEquals(rules, Proto.parseRulesJson(Proto.rulesJson(rules)))
    }
    /**
     * Ловит (ревью 0.8.5, п. 2): экран открыли без связи или первая загрузка не удалась (stale, 504) —
     * компьютер вернулся на связь, а rulesGet так и не ушёл (экран навсегда «только для чтения»);
     * открыли, пока шла другая команда, — загрузка молча потерялась; неудачный ответ повторяется сам
     * по кругу (тратит seq); загружено — шлёт снова.
     */
    @Test
    fun loaderRetriesOnReconnectAndAfterBusy() {
        fun step(l: RulesModel.Loader, fresh: Boolean, online: Boolean, busy: Boolean) = RulesModel.tick(l, fresh, online, busy)

        // Открыли без связи: не шлём, пока нет связи; связь вернулась — шлём один раз.
        var (l, send) = step(RulesModel.Loader(want = true, wasOnline = false), false, false, false)
        assertFalse(send)
        step(l, false, false, false).also { l = it.first; assertFalse(it.second) }
        step(l, false, true, false).also { l = it.first; assertTrue("связь вернулась — rulesGet", it.second) }
        // Ответ не пришёл (504, stale): занятость снялась, связь та же — сами не повторяем.
        step(l, false, true, true).also { l = it.first; assertFalse(it.second) }
        step(l, false, true, false).also { l = it.first; assertFalse("неудачный ответ повторён сам", it.second) }
        // Связь пропала и вернулась — снова загружаем.
        step(l, false, false, false).also { l = it.first; assertFalse(it.second) }
        step(l, false, true, false).also { l = it.first; assertTrue("после возврата связи — rulesGet", it.second) }

        // Открыли, пока шла другая команда: ждём её конца и загружаем.
        var b = RulesModel.Loader(want = true, wasOnline = true)
        step(b, false, true, true).also { b = it.first; assertFalse(it.second) }
        step(b, false, true, false).also { b = it.first; assertTrue("после другой команды — rulesGet", it.second) }

        // Загружено: ни возврат связи, ни конец команды не шлют повторно.
        var f = RulesModel.Loader(want = false, wasOnline = false)
        step(f, true, true, false).also { f = it.first; assertFalse(it.second) }
        assertFalse(RulesModel.tick(RulesModel.Loader(want = true, wasOnline = true), true, true, false).second)
    }

    /** Ловит: без свежих правил на связи нет ни пояснения, ни кнопки «Загрузить заново». */
    @Test
    fun loadHintExplainsReadOnly() {
        assertEquals(RulesModel.LoadHint.NONE, RulesModel.loadHint(fresh = true, changed = false, online = true, busy = false))
        assertEquals(RulesModel.LoadHint.NONE, RulesModel.loadHint(fresh = false, changed = true, online = true, busy = false))
        assertEquals(RulesModel.LoadHint.LOADING, RulesModel.loadHint(fresh = false, changed = false, online = true, busy = true))
        assertEquals(RulesModel.LoadHint.OFFLINE, RulesModel.loadHint(fresh = false, changed = false, online = false, busy = false))
        assertEquals(RulesModel.LoadHint.RETRY, RulesModel.loadHint(fresh = false, changed = false, online = true, busy = false))
    }

    /**
     * Сохранение ждёт компьютер (FR-48, FR-49): черновик становится «отправленным» — не dirty, уход с экрана
     * не спрашивает, а версии остаются прежними (повторное сохранение до итога шлёт те же версии, и компьютер
     * ответит changed, а не перезапишет). Ловит: версии подменены, правки потеряны, черновик остался dirty.
     */
    @Test
    fun queuedSaveKeepsDraftAndVersions() {
        var s = RulesModel.setCell(loaded(), 1, RulesModel.Col.TOTAL, "1", "30")
        s = RulesModel.removeInterval(s, 5, 0)
        assertTrue(RulesModel.dirty(s))
        val q = RulesModel.queued(s)
        assertFalse(RulesModel.dirty(q))
        assertNull(RulesModel.request(q))
        assertEquals("L1", q.base!!.limitsVer)
        assertEquals("F1", q.base!!.forbidVer)
        assertEquals(90, q.base!!.limits[0].totalMin)
        assertTrue(q.base!!.forbid.isEmpty())
        assertEquals(s.days, q.days)
        // Новая правка после ожидания уходит с прежней версией.
        val again = RulesModel.setCell(q, 2, RulesModel.Col.TOTAL, "3", "00")
        assertEquals("L1", RulesModel.request(again)!!.limits!!.ver)
        // С ошибкой в поле — не «отправлено».
        val bad = RulesModel.setCell(loaded(), 1, RulesModel.Col.TOTAL, "25", "00")
        assertEquals(bad, RulesModel.queued(bad))
    }
}
