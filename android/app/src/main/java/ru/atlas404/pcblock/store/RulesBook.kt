package ru.atlas404.pcblock.store

import org.json.JSONException
import org.json.JSONObject
import ru.atlas404.pcblock.proto.Proto

/**
 * Последние правила каждого ребёнка с компьютера (FR-48, протокол 1.6, раздел 5е) и время ответа
 * («данные на HH:MM»): без связи экран показывает их только для чтения. Хранится одной записью KEY:
 * {"<child>":{"ts":…,"rules":{…как поле rules…}}}; кривое — как будто ничего нет.
 */
class RulesBook(private val kv: Kv) {
    companion object {
        const val KEY = "rules"
    }

    data class Entry(val rules: Proto.Rules, val ts: Long)

    fun get(child: Long): Entry? {
        val o = all() ?: return null
        val e = o.optJSONObject(child.toString()) ?: return null
        val r = Proto.parseRulesJson(e.optJSONObject("rules")?.toString() ?: return null) ?: return null
        if (r.child != child) return null
        return Entry(r, e.optLong("ts", 0))
    }

    fun save(r: Proto.Rules, ts: Long) {
        val o = all() ?: JSONObject()
        o.put(r.child.toString(), JSONObject().put("ts", ts).put("rules", JSONObject(Proto.rulesJson(r))))
        kv.putString(KEY, o.toString())
    }

    private fun all(): JSONObject? {
        val raw = kv.getString(KEY) ?: return null
        return try {
            if (raw.trim().startsWith("{")) JSONObject(raw) else null
        } catch (e: JSONException) {
            null
        }
    }
}
