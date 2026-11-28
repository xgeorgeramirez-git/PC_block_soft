package ru.atlas404.pcblock.proto

import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test

/**
 * Протокол 1.6 на телефоне (раздел 5а — exp, 5б — endBreak, 5е — rulesGet/rulesSet, 6 — остаток игр
 * и видео, перерыв, power; раздел 8 — совместимость со старым компьютером).
 */
class Proto085Test {
    private val peer = Vectors.peer()

    private fun pcSigned(json: String) = Crypto.seal(SoftSigner.pc(), json.toByteArray(Charsets.UTF_8))

    private fun report(body: String, ts: Long = 1763490012000) =
        "{\"v\":1,\"t\":\"report\",\"pc\":\"pc-vector\",\"phone\":\"phone-vector\",\"ts\":$ts,$body}"

    private fun cmdr(data: ByteArray, tail: String) =
        "{\"v\":1,\"t\":\"cmdr\",\"pc\":\"pc-vector\",\"phone\":\"phone-vector\",\"seq\":24," +
            "\"cmd\":\"${Crypto.hashData(data)}\",\"ts\":1763490013000,$tail}"

    private fun refuses(block: () -> Unit) {
        try {
            block()
            fail("ожидался отказ")
        } catch (e: IllegalArgumentException) {
            // ожидаемо
        }
    }

    // ---------- сообщение с exp (5а) ----------

    /** Ловит: exp не в том месте (Go пишет его сразу после ts) или не уходит совсем. */
    @Test
    fun noteDataCarriesExpRightAfterTs() {
        val s = String(
            Proto.noteData(Vectors.PC, Vectors.PHONE, 18, 1763490000000, 3, "AAECAwQFBgcICQoLDA0ODw", "Иди ужинать", 0, "033", 2, exp = 1763503200000),
            Charsets.UTF_8,
        )
        assertEquals(
            "{\"v\":1,\"t\":\"note\",\"pc\":\"pc-vector\",\"phone\":\"phone-vector\",\"seq\":18,\"ts\":1763490000000," +
                "\"exp\":1763503200000,\"child\":3,\"id\":\"AAECAwQFBgcICQoLDA0ODw\",\"text\":\"Иди ужинать\"," +
                "\"showSec\":0,\"sticker\":\"033\",\"sound\":2}",
            s,
        )
        // Без exp — байты прежние (векторы 0.8.3 сходятся, раздел 8).
        assertFalse(
            String(Proto.noteData(Vectors.PC, Vectors.PHONE, 18, 1, 3, "id", "Текст", 0, "", 1), Charsets.UTF_8).contains("exp"),
        )
    }

    /** Ловит: телефон шлёт exp, который компьютер отклонит range (ts < exp ≤ ts + 26 ч). */
    @Test
    fun noteDataRefusesExpOutsideWindow() {
        val ts = 1763490000000
        refuses { Proto.noteData("p", "f", 1, ts, 3, "id", "Текст", 0, "", 1, exp = ts) }
        refuses { Proto.noteData("p", "f", 1, ts, 3, "id", "Текст", 0, "", 1, exp = ts + 26 * 3600_000L + 1) }
        Proto.noteData("p", "f", 1, ts, 3, "id", "Текст", 0, "", 1, exp = ts + 26 * 3600_000L)
    }

    // ---------- команды 1.6: endBreak, rulesGet, rulesSet ----------

    @Test
    fun endBreakDataLikeNoForbidden() {
        assertEquals(
            "{\"v\":1,\"t\":\"cmd\",\"pc\":\"pc-vector\",\"phone\":\"phone-vector\",\"seq\":25,\"ts\":1763490000000,\"child\":3,\"op\":\"endBreak\"}",
            String(Proto.endBreakData(Vectors.PC, Vectors.PHONE, 25, 1763490000000, 3), Charsets.UTF_8),
        )
    }

    @Test
    fun rulesGetData() {
        assertEquals(
            "{\"v\":1,\"t\":\"cmd\",\"pc\":\"pc-vector\",\"phone\":\"phone-vector\",\"seq\":23,\"ts\":1763490000000,\"child\":3,\"op\":\"rulesGet\"}",
            String(Proto.rulesGetData(Vectors.PC, Vectors.PHONE, 23, 1763490000000, 3), Charsets.UTF_8),
        )
    }

    private val week = (1..7).map { Proto.RuleLimit(it, 90, false, 60, false, 0, true) }

    /** Ловит: часть без версии, лишняя часть, неверные имена или JSON-типы полей (компьютер ответит range). */
    @Test
    fun rulesSetDataBothParts() {
        val s = String(
            Proto.rulesSetData(
                Vectors.PC, Vectors.PHONE, 24, 1763490000000, 3,
                limits = Proto.RulesPart("L1", week),
                forbid = Proto.RulesPart("F1", listOf(Proto.RuleInterval(5, 1260, 420))),
            ),
            Charsets.UTF_8,
        )
        val day = "{\"weekday\":1,\"totalMin\":90,\"unlimited\":false,\"gamesMin\":60,\"gamesUnlimited\":false,\"videoMin\":0,\"videoUnlimited\":true}"
        assertTrue(s, s.startsWith("{\"v\":1,\"t\":\"cmd\",\"pc\":\"pc-vector\",\"phone\":\"phone-vector\",\"seq\":24,\"ts\":1763490000000,\"child\":3,\"op\":\"rulesSet\","))
        assertTrue(s, s.contains("\"limitsVer\":\"L1\",\"limits\":[$day,"))
        assertTrue(s, s.endsWith(",\"forbidVer\":\"F1\",\"forbid\":[{\"weekday\":5,\"startMin\":1260,\"endMin\":420}]}"))
        val o = JSONObject(s)
        assertEquals(7, o.getJSONArray("limits").length())
        assertEquals(7, o.getJSONArray("limits").getJSONObject(6).getInt("weekday"))
    }

    @Test
    fun rulesSetDataOnePart() {
        val onlyForbid = JSONObject(String(Proto.rulesSetData("p", "f", 1, 1, 3, forbid = Proto.RulesPart("F1", emptyList())), Charsets.UTF_8))
        assertFalse(onlyForbid.has("limits") || onlyForbid.has("limitsVer"))
        assertEquals(0, onlyForbid.getJSONArray("forbid").length()) // пустой список — [], не null
        val onlyLimits = JSONObject(String(Proto.rulesSetData("p", "f", 1, 1, 3, limits = Proto.RulesPart("L1", week)), Charsets.UTF_8))
        assertFalse(onlyLimits.has("forbid") || onlyLimits.has("forbidVer"))
        refuses { Proto.rulesSetData("p", "f", 1, 1, 3) }
        refuses { Proto.rulesSetData("p", "f", 1, 1, 3, limits = Proto.RulesPart("", week)) }
        refuses { Proto.rulesSetData("p", "f", 1, 1, 3, limits = Proto.RulesPart("L1", week.take(6))) }
        refuses { Proto.rulesSetData("p", "f", 1, 1, 3, forbid = Proto.RulesPart("F1", List(7) { Proto.RuleInterval(1, it * 60, it * 60 + 30) })) }
    }

    // ---------- ответ cmdr с правилами ----------

    private val rulesJson =
        "\"rules\":{\"child\":3,\"limitsVer\":\"Lv\",\"limits\":[" +
            (1..7).joinToString(",") {
                "{\"weekday\":$it,\"totalMin\":${60 * it},\"unlimited\":${it == 7},\"gamesMin\":30,\"gamesUnlimited\":false,\"videoMin\":0,\"videoUnlimited\":true}"
            } + "],\"forbidVer\":\"Fv\",\"forbid\":[{\"weekday\":5,\"startMin\":1260,\"endMin\":420}]}"

    @Test
    fun cmdrCarriesRules() {
        val data = Proto.rulesGetData(Vectors.PC, Vectors.PHONE, 24, 1763490000000, 3)
        val r = Proto.openCmdReply(peer, pcSigned(cmdr(data, "\"ok\":true,$rulesJson")), data, 0)
        assertTrue(r.ok)
        val rules = r.rules!!
        assertEquals(3L, rules.child)
        assertEquals("Lv", rules.limitsVer)
        assertEquals("Fv", rules.forbidVer)
        assertEquals((1..7).toList(), rules.limits.map { it.weekday })
        assertEquals(Proto.RuleLimit(2, 120, false, 30, false, 0, true), rules.limits[1])
        assertTrue(rules.limits[6].unlimited)
        assertEquals(listOf(Proto.RuleInterval(5, 1260, 420)), rules.forbid)
        assertEquals(1763490013000, r.ts)
    }

    /** Ловит: «changed» без свежих правил; invalid без поля; forbidIdx 0 теряется (0 — первый промежуток). */
    @Test
    fun cmdrRefusalsCarryFieldAndRules() {
        val data = Proto.rulesSetData("pc-vector", "phone-vector", 24, 1, 3, forbid = Proto.RulesPart("F0", listOf(Proto.RuleInterval(6, 600, 601))))
        val changed = Proto.openCmdReply(peer, pcSigned(cmdr(data, "\"ok\":false,\"error\":\"changed\",\"lastSeq\":24,$rulesJson")), data, 0)
        assertEquals("changed", changed.error)
        assertEquals("Lv", changed.rules!!.limitsVer)
        assertEquals(Problem.RULES_CHANGED, Problem.fromCmd(changed.error, Proto.OP_RULES_SET))
        val invalid = Proto.openCmdReply(
            peer,
            pcSigned(cmdr(data, "\"ok\":false,\"error\":\"invalid\",\"message\":\"Начало и конец совпадают\",\"field\":\"end\",\"forbidIdx\":0")),
            data,
            0,
        )
        assertEquals("end", invalid.field)
        assertEquals(0, invalid.forbidIdx)
        assertEquals("Начало и конец совпадают", invalid.message)
        assertNull(invalid.rules)
        assertEquals(Problem.RULES_INVALID, Problem.fromCmd("invalid", Proto.OP_RULES_SET))
        val noIdx = Proto.openCmdReply(peer, pcSigned(cmdr(data, "\"ok\":false,\"error\":\"invalid\",\"field\":\"limits.1\"")), data, 0)
        assertNull(noIdx.forbidIdx)
        assertEquals("limits.1", noIdx.field)
    }

    /** Кривые правила (не 7 дней, не объект) — rules = null, сам ответ принят. */
    @Test
    fun brokenRulesAreNull() {
        val data = Proto.rulesGetData(Vectors.PC, Vectors.PHONE, 24, 1, 3)
        val six = "\"rules\":{\"child\":3,\"limitsVer\":\"Lv\",\"limits\":[" +
            (1..6).joinToString(",") { "{\"weekday\":$it,\"totalMin\":60}" } + "],\"forbidVer\":\"Fv\",\"forbid\":[]}"
        assertNull(Proto.openCmdReply(peer, pcSigned(cmdr(data, "\"ok\":true,$six")), data, 0).rules)
        assertNull(Proto.openCmdReply(peer, pcSigned(cmdr(data, "\"ok\":true,\"rules\":7")), data, 0).rules)
        val noForbid = "\"rules\":{\"child\":3,\"limitsVer\":\"Lv\",\"limits\":[" +
            (1..7).joinToString(",") { "{\"weekday\":$it,\"totalMin\":60}" } + "],\"forbidVer\":\"Fv\",\"forbid\":null}"
        assertEquals(emptyList<Proto.RuleInterval>(), Proto.openCmdReply(peer, pcSigned(cmdr(data, "\"ok\":true,$noForbid")), data, 0).rules!!.forbid)
    }

    /** Компьютер до 0.8.5 не знает op: range — «Обновите программу на компьютере до версии 0.8.5». */
    @Test
    fun oldPcRangeTexts() {
        assertEquals(Problem.PC_OLD_RULES, Problem.fromCmd("range", Proto.OP_RULES_GET))
        assertEquals(Problem.PC_OLD_RULES, Problem.fromCmd("range", Proto.OP_RULES_SET))
        assertEquals(Problem.PC_OLD_RULES, Problem.fromCmd("range", Proto.OP_END_BREAK))
        assertEquals("Обновите программу на компьютере до версии 0.8.5", Strings[Problem.PC_OLD_RULES.resName])
        assertEquals("Правила изменились на компьютере. Загрузите их заново", Strings[Problem.RULES_CHANGED.resName])
        assertEquals(Problem.RANGE, Problem.fromCmd("range"))
        assertEquals(Problem.NOTE_EXPIRED, Problem.fromNote("expired"))
    }

    // ---------- отчёт 1.6 (раздел 6) ----------

    private val child085 =
        "{\"id\":3,\"name\":\"Миша\",\"usedSec\":3600,\"leftSec\":10800,\"extraMin\":0,\"blocked\":false," +
            "\"forbid\":\"none\",\"rest\":\"active\",\"restUntilMs\":1763491200000,\"bankMin\":45," +
            "\"gamesSec\":3600,\"gamesLimSec\":3600,\"gamesLeftSec\":0,\"videoSec\":600,\"videoLimSec\":1800,\"videoLeftSec\":1200}"

    @Test
    fun reportCarriesCategoryLeftRestAndPower() {
        val rep = Proto.openReport(
            peer,
            pcSigned(report("\"children\":[$child085],\"pending\":[],\"pendingCount\":0,\"power\":\"off\",\"powerMs\":1763490011000")),
            0,
        )
        val c = rep.children.single()
        assertEquals(0L, c.gamesLeftSec)
        assertEquals(1200L, c.videoLeftSec)
        assertEquals(0L, c.gamesLeft)
        assertEquals(1200L, c.videoLeft)
        assertTrue(c.hasRules)
        assertEquals(Proto.Rest.ACTIVE, c.rest)
        assertEquals(1763491200000, c.activeRestUntilMs)
        assertTrue(c.restButton)
        assertEquals(Proto.Power.OFF, rep.power)
        assertEquals(1763490011000, rep.powerMs)
        val sleep = Proto.openReport(peer, pcSigned(report("\"children\":[],\"power\":\"sleep\",\"powerMs\":5")), 0)
        assertEquals(Proto.Power.SLEEP, sleep.power)
        // Обычный отчёт — power нет.
        val plain = Proto.openReport(peer, pcSigned(report("\"children\":[$child085]")), 0)
        assertNull(plain.power)
        assertEquals(0L, plain.powerMs)
        // Незнакомое значение power — как нет поля.
        assertNull(Proto.openReport(peer, pcSigned(report("\"children\":[],\"power\":\"hibernate\"")), 0).power)
    }

    /**
     * Ловит (PL-92, Review Focus 2): телефон считал остаток игр сам, хотя компьютер прислал gamesLeftSec;
     * у компьютера до 0.8.5 поля нет — тогда остаток лимит − потрачено, не меньше 0, и экрана правил нет.
     */
    @Test
    fun categoryLeftFallbackForOldPc() {
        // Компьютер прислал остаток, отличный от лимит − потрачено (доп. время уже учтено им): берём его.
        val fresh = Proto.Child(3, "Миша", 0, 60, 0, false, gamesSec = 600, gamesLimSec = 3600, gamesLeftSec = 900)
        assertEquals(900L, fresh.gamesLeft)
        val old = Proto.Child(3, "Миша", 0, 60, 0, false, gamesSec = 4200, gamesLimSec = 3600, videoSec = 600, videoLimSec = 1800)
        assertEquals(0L, old.gamesLeft) // превышение — 0, не минус
        assertEquals(1200L, old.videoLeft)
        assertFalse(old.hasRules)
        val noLimit = Proto.Child(3, "Миша", 0, 60, 0, false, gamesSec = 11580, gamesLimSec = -1)
        assertEquals(-1L, noLimit.gamesLeft)
        val noFields = Proto.Child(3, "Миша", 0, 60, 0, false)
        assertNull(noFields.gamesLeft)
        assertNull(noFields.videoLeft)
        // Перерыва нет или поля нет — кнопки нет.
        assertFalse(noFields.restButton)
        assertFalse(noFields.copy(rest = Proto.Rest.NONE).restButton)
        assertTrue(noFields.copy(rest = Proto.Rest.ACTIVE).restButton)
        assertNull(noFields.copy(rest = Proto.Rest.ACTIVE).activeRestUntilMs)
    }

    /** Старый отчёт (векторы 0.8.4) — новых полей нет, ничего не ломается. */
    @Test
    fun oldReportVectorsHaveNoNewFields() {
        val rep = Proto.openReport(peer, Vectors.signed("reportPending"), 0)
        assertNull(rep.power)
        for (c in rep.children) {
            assertNull(c.gamesLeftSec)
            assertNull(c.videoLeftSec)
            assertNull(c.rest)
            assertFalse(c.hasRules)
            assertFalse(c.restButton)
        }
        assertEquals(1200L, rep.children[0].gamesLeft) // 3600 − 2400
    }
}
