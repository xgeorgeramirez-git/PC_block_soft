package ru.atlas404.pcblock.proto

import org.json.JSONObject
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test
import ru.atlas404.pcblock.net.CancelResult
import ru.atlas404.pcblock.net.RelayClient
import ru.atlas404.pcblock.net.SendResult
import java.time.ZoneOffset

/**
 * Протокол 1.7 на телефоне (разделы 3, 5ж, 6; FR-49): exp и id у всех действий сразу после ts (байты Go,
 * вектор cmdHeld — пояс телефона UTC+2), held и acts в отчёте, holdId и features сервера, phone/cancel.
 */
class Proto087Test {
    private val pc = Vectors.PC
    private val phone = Vectors.PHONE
    private val ts = 1763490000000
    private val hold = Proto.Hold(exp = 1763503200000, id = "MDEyMzQ1Njc4OTo7PD0-Pw")

    // ---------- действия с exp и id (раздел 5ж) ----------

    @Test
    fun heldOpsAreActionsNotReads() {
        for (op in listOf("", "extra", "noForbidden", "endBreak", "bankAdd", "bankClear", "promoCreate", "promoGen", "promoDelete", "decide", "rulesSet")) {
            assertTrue(op, Proto.heldOp(op))
        }
        for (op in listOf("promoList", "rulesGet", "unknown")) assertFalse(op, Proto.heldOp(op))
    }

    /** Вектор Go cmdHeld: байты, подпись ключом телефона и хэш — те же. */
    @Test
    fun heldCommandMatchesGoByteForByte() {
        val ours = Proto.commandData(pc, phone, seq = 31, ts = ts, child = 3, delta = 15, hold = hold)
        val go = Vectors.s("cmdHeldJson")
        assertEquals(go, String(ours, Charsets.UTF_8))
        assertArrayEquals(go.toByteArray(Charsets.UTF_8), Crypto.open(Crypto.parsePublicB64(Vectors.s("phonePub")), Vectors.signed("cmdHeld")))
        assertEquals(Vectors.signed("cmdHeld").data, B64.enc(ours))
        assertEquals(Vectors.s("cmdHeldHash"), Crypto.hashData(ours))
    }

    /** exp = ближайшая местная полночь телефона (пояс вектора UTC+2): то же число, что в векторе Go. */
    @Test
    fun holdExpIsLocalMidnight() {
        val h = Proto.newHold(ts, ZoneOffset.ofHours(2), java.util.Random(1))
        assertEquals(1763503200000, h.exp)
        assertEquals(22, h.id.length)
        assertTrue(h.id.all { it.isLetterOrDigit() || it == '-' || it == '_' })
    }

    /** Каждое действие с ожиданием несёт exp и id сразу после ts (порядок примера 5ж), остальное — как без него. */
    @Test
    fun everyActionCarriesExpAndIdAfterTs() {
        val mid = "\"ts\":$ts,\"exp\":1763503200000,\"id\":\"MDEyMzQ1Njc4OTo7PD0-Pw\","
        val built = mapOf(
            "extra" to (Proto.commandData(pc, phone, 1, ts, 3, -15, hold) to Proto.commandData(pc, phone, 1, ts, 3, -15)),
            "noForbidden" to (Proto.noForbiddenData(pc, phone, 1, ts, 3, hold) to Proto.noForbiddenData(pc, phone, 1, ts, 3)),
            "endBreak" to (Proto.endBreakData(pc, phone, 1, ts, 3, hold) to Proto.endBreakData(pc, phone, 1, ts, 3)),
            "bankAdd" to (Proto.bankAddData(pc, phone, 1, ts, 3, 30, hold) to Proto.bankAddData(pc, phone, 1, ts, 3, 30)),
            "bankClear" to (Proto.bankClearData(pc, phone, 1, ts, 3, hold) to Proto.bankClearData(pc, phone, 1, ts, 3)),
            "promoCreate" to (Proto.promoCreateData(pc, phone, 1, ts, "SUMMER", 30, hold) to Proto.promoCreateData(pc, phone, 1, ts, "SUMMER", 30)),
            "promoGen" to (Proto.promoGenData(pc, phone, 1, ts, 3, 6, "mixed", 30, hold) to Proto.promoGenData(pc, phone, 1, ts, 3, 6, "mixed", 30)),
            "promoDelete" to (Proto.promoDeleteData(pc, phone, 1, ts, "SUMMER", hold) to Proto.promoDeleteData(pc, phone, 1, ts, "SUMMER")),
            "decide" to (Proto.decideData(pc, phone, 1, ts, "k1", "games", hold) to Proto.decideData(pc, phone, 1, ts, "k1", "games")),
            "rulesSet" to (
                Proto.rulesSetData(pc, phone, 1, ts, 3, forbid = Proto.RulesPart("v1", listOf(Proto.RuleInterval(5, 1260, 420))), hold = hold) to
                    Proto.rulesSetData(pc, phone, 1, ts, 3, forbid = Proto.RulesPart("v1", listOf(Proto.RuleInterval(5, 1260, 420))))
                ),
        )
        for ((op, pair) in built) {
            val (withHold, plain) = pair.first.toString(Charsets.UTF_8) to pair.second.toString(Charsets.UTF_8)
            assertTrue("$op: $withHold", withHold.contains(mid))
            assertEquals(op, plain, withHold.replace(mid, "\"ts\":$ts,"))
            assertFalse(op, plain.contains("\"exp\""))
        }
    }

    @Test
    fun badHoldIsNotBuilt() {
        val bad = listOf(
            Proto.Hold(exp = ts, id = "abc"), // exp не позже ts
            Proto.Hold(exp = ts + Proto.MAX_NOTE_AHEAD_MS + 1, id = "abc"), // дальше 26 ч
            Proto.Hold(exp = ts + 1000, id = ""), // пустой id
            Proto.Hold(exp = ts + 1000, id = "a.b"), // не base64url
            Proto.Hold(exp = ts + 1000, id = "a".repeat(65)), // длиннее 64
        )
        for (h in bad) {
            try {
                Proto.commandData(pc, phone, 1, ts, 3, 15, h)
                fail("принят $h")
            } catch (e: IllegalArgumentException) {
                // ожидаемо
            }
        }
    }

    // ---------- отчёт: held и acts (раздел 6) ----------

    @Test
    fun goReportV17HasHeldAndActs() {
        val rep = Proto.openReport(Vectors.peer(), Vectors.signed("reportV17"), lastShownTs = 0)
        assertTrue(rep.held)
        assertEquals(3, rep.acts.size)
        val (done, failed, unknown) = rep.acts
        assertEquals(Proto.ActStatus("MDEyMzQ1Njc4OTo7PD0-Pw", 3, "extra", Proto.ActState.DONE, "Добавлено 15 минут", "", 1763497100000), done)
        assertEquals(Proto.ActState.FAILED, failed.state)
        assertEquals("promo_exists", failed.error)
        assertEquals(0L, failed.child)
        assertEquals(Proto.ActState.UNKNOWN, unknown.state)
        assertEquals("bankAdd", unknown.op)
    }

    /** Компьютер до 0.8.7: ни held, ни acts — действия шлются без ожидания, как раньше (раздел 8). */
    @Test
    fun oldReportHasNoHeld() {
        for (name in listOf("report", "reportV16", "reportPending")) {
            val rep = Proto.openReport(Vectors.peer(), Vectors.signed(name), lastShownTs = 0)
            assertFalse(name, rep.held)
            assertTrue(name, rep.acts.isEmpty())
        }
    }

    @Test
    fun crookedActsRowsSkipped() {
        val json = "{\"v\":1,\"t\":\"report\",\"pc\":\"pc-vector\",\"phone\":\"phone-vector\",\"ts\":1763490012000,\"children\":[]," +
            "\"held\":1,\"acts\":[1,{\"id\":\"\",\"child\":3,\"state\":\"done\"},{\"id\":\"a\",\"child\":3,\"state\":\"weird\"}," +
            "{\"id\":\"b\",\"state\":\"done\"},{\"id\":\"c\",\"child\":3,\"op\":\"extra\",\"state\":\"failed\",\"error\":\"expired\",\"atMs\":7}]}"
        val rep = Proto.openReport(Vectors.peer(), Crypto.seal(SoftSigner.pc(), json.toByteArray(Charsets.UTF_8)), 0)
        assertEquals(listOf(Proto.ActStatus("c", 3, "extra", Proto.ActState.FAILED, "", "expired", 7)), rep.acts)
        val noArr = json.replace(Regex("\"acts\":\\[.*]}$"), "\"acts\":null}")
        assertTrue(Proto.openReport(Vectors.peer(), Crypto.seal(SoftSigner.pc(), noArr.toByteArray(Charsets.UTF_8)), 0).acts.isEmpty())
    }

    /** Ждать компьютер можно, только если умеют оба: сервер (holdCmd) и компьютер (held:1). */
    @Test
    fun canHoldNeedsServerAndPc() {
        val v17 = Proto.openReport(Vectors.peer(), Vectors.signed("reportV17"), 0)
        val v16 = Proto.openReport(Vectors.peer(), Vectors.signed("reportV16"), 0)
        assertTrue(Proto.canHold(setOf("holdNote", "holdCmd"), v17))
        assertFalse(Proto.canHold(setOf("holdNote"), v17)) // сервер 1.6
        assertFalse(Proto.canHold(emptySet(), v17)) // сервер до 1.6
        assertFalse(Proto.canHold(setOf("holdNote", "holdCmd"), v16)) // компьютер 0.8.6
        assertFalse(Proto.canHold(setOf("holdCmd"), null)) // отчёта ещё нет
    }

    // ---------- сервер связи (раздел 3) ----------

    @Test
    fun sendResultCarriesHoldId() {
        assertEquals(SendResult.Queued("h1"), RelayClient.parseSend(JSONObject("{\"queued\":true,\"holdId\":\"h1\"}")))
        val r = RelayClient.parseSend(JSONObject("{\"reply\":{\"id\":\"m1\",\"from\":\"pc\",\"kind\":\"cmdr\",\"body\":{}},\"holdId\":\"m1\"}"))
        assertEquals("m1", (r as SendResult.Reply).holdId)
        // Сервер 1.6 и обычный ответ: holdId нет.
        assertEquals(SendResult.Queued(""), RelayClient.parseSend(JSONObject("{\"queued\":true}")))
        assertEquals("", (RelayClient.parseSend(JSONObject("{\"reply\":{\"id\":\"m\",\"kind\":\"cmdr\"}}")) as SendResult.Reply).holdId)
    }

    @Test
    fun statusFeatures() {
        val st = RelayClient.parseStatus(JSONObject("{\"serverNowMs\":5,\"pcLastSeenMs\":4,\"report\":null,\"features\":[\"holdNote\",\"holdCmd\",7]}"))
        assertEquals(setOf("holdNote", "holdCmd"), st.features)
        assertNull(st.report)
        assertEquals(5L, st.serverNowMs)
        // Сервер до 1.6: поля нет.
        assertTrue(RelayClient.parseStatus(JSONObject("{\"serverNowMs\":5,\"pcLastSeenMs\":4,\"report\":null}")).features.isEmpty())
    }

    @Test
    fun cancelAnswers() {
        assertEquals(CancelResult.CANCELED, RelayClient.parseCancel(JSONObject("{\"canceled\":true}")))
        assertEquals(CancelResult.HANDED, RelayClient.parseCancel(JSONObject("{\"canceled\":false,\"handed\":true}")))
        assertEquals(CancelResult.NOT_FOUND, RelayClient.parseCancel(JSONObject("{\"canceled\":false}")))
        assertEquals("{\"holdId\":\"h1\"}", RelayClient.cancelBody("h1").toString())
    }

    /** Ждущее действие уходит с holdUntilMs = exp (раздел 3). */
    @Test
    fun heldCmdBodyHasHoldUntil() {
        val body = RelayClient.sendBody(Proto.KIND_CMD, JSONObject().put("data", "a").put("sig", "b"), holdUntilMs = hold.exp)
        assertEquals(hold.exp, body.getLong("holdUntilMs"))
        assertEquals("cmd", body.getString("kind"))
    }
}
