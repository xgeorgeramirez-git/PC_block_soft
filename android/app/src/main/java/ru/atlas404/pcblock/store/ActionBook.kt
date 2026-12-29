package ru.atlas404.pcblock.store

import org.json.JSONArray
import org.json.JSONException
import org.json.JSONObject
import ru.atlas404.pcblock.proto.ActMark
import ru.atlas404.pcblock.proto.ActReason
import ru.atlas404.pcblock.proto.Format
import ru.atlas404.pcblock.proto.Proto
import java.time.ZoneId

/** Где действие сейчас (по ответам сервера и отчёту компьютера). */
enum class ActPhase {
    /** Сервер держит, компьютер не забирал (насколько знает телефон). */
    WAITING,

    /** Отмена опоздала (handed) или сервер его уже не знает (not found): ждём итог в отчёте. */
    HANDED,

    /** Отменено до выдачи компьютеру. */
    CANCELED,
    DONE,
    FAILED,
    UNKNOWN,
    ;

    val final: Boolean get() = this == DONE || this == FAILED || this == UNKNOWN

    companion object {
        fun of(s: String): ActPhase = values().firstOrNull { it.name == s } ?: WAITING
    }
}

/**
 * Ждущее действие, отправленное с телефона (протокол 5ж): id — из подписанных данных (по нему итог в acts),
 * holdId — для phone/cancel, label — подпись для человека («+15 мин», «Снять запрет на сегодня»),
 * key — ключ программы у decide (строка «Ждут решения»), sentAtMs и phaseAtMs — часы телефона, expMs — срок.
 */
data class SavedAction(
    val id: String,
    val holdId: String,
    val child: Long,
    val op: String,
    val label: String,
    val sentAtMs: Long,
    val expMs: Long,
    val key: String = "",
    val phase: ActPhase = ActPhase.WAITING,
    val message: String = "",
    val error: String = "",
    val phaseAtMs: Long = 0,
)

/**
 * Строка для экрана: отметка, причина (у FAILED; null — сообщение компьютера в action.message), можно ли
 * «Отменить» (ждёт и срок не прошёл) и «Убрать» (не выполнено или итог неизвестен).
 */
data class ActView(val action: SavedAction, val mark: ActMark, val reason: ActReason?, val canCancel: Boolean, val canClose: Boolean)

/**
 * Ждущие действия телефона (FR-49, протокол 5ж): список хранится на телефоне, итог берётся только из
 * проверенного отчёта (acts) и главнее отметок «Отменено» и «компьютер не включали». Выполненные видны минуту,
 * отменённые — секунду, не выполненные — до «Убрать» или следующей полуночи.
 */
class ActionBook(private val kv: Kv) {
    companion object {
        const val KEY = "heldActs"
        const val KEEP = 50
        const val DONE_SHOW_MS = 60_000L
        const val CANCELED_SHOW_MS = 1_000L

        /** Что показать по строке в момент nowMs; null — строка уже не видна. */
        fun view(a: SavedAction, nowMs: Long, zone: ZoneId, pcOnline: Boolean = false): ActView? = when (a.phase) {
            ActPhase.DONE -> if (nowMs <= a.phaseAtMs + DONE_SHOW_MS) ActView(a, ActMark.DONE, null, false, false) else null
            ActPhase.CANCELED -> if (nowMs <= a.phaseAtMs + CANCELED_SHOW_MS) ActView(a, ActMark.CANCELED, null, false, false) else null
            ActPhase.FAILED ->
                if (nowMs < Format.endOfDay(a.phaseAtMs, zone)) {
                    ActView(a, ActMark.FAILED, ActReason.of(a.error, a.op, a.message), false, true)
                } else {
                    null
                }
            ActPhase.UNKNOWN -> if (nowMs < Format.endOfDay(a.phaseAtMs, zone)) ActView(a, ActMark.UNKNOWN, null, false, true) else null
            ActPhase.WAITING, ActPhase.HANDED -> when {
                // Полночь телефона прошла, итога нет (FR-49); гаснет в следующую полночь.
                a.expMs in 1 until nowMs ->
                    if (nowMs < Format.endOfDay(a.expMs, zone)) ActView(a, ActMark.NOT_RUN, ActReason.NOT_RUN, false, true) else null
                // «Компьютер не в сети» — только когда это правда (FB-57).
                a.phase == ActPhase.WAITING -> ActView(a, if (pcOnline) ActMark.SENDING else ActMark.WAITING, null, a.holdId.isNotEmpty(), false)
                else -> ActView(a, ActMark.HANDED, null, false, false)
            }
        }
    }

    fun all(): List<SavedAction> {
        val raw = kv.getString(KEY) ?: return emptyList()
        return try {
            val arr = JSONArray(raw)
            (0 until arr.length()).mapNotNull { i -> arr.optJSONObject(i)?.let(::fromJson) }
        } catch (e: JSONException) {
            emptyList()
        }
    }

    /** Видимые строки по порядку отправки. */
    fun visible(nowMs: Long, zone: ZoneId, pcOnline: Boolean = false): List<ActView> = all().mapNotNull { view(it, nowMs, zone, pcOnline) }

    fun add(a: SavedAction) {
        save((all().filter { it.id != a.id } + a).sortedBy { it.sentAtMs }.takeLast(KEEP))
    }

    /**
     * Итоги из проверенного отчёта (или ответа cmdr). Возвращает строки, получившие итог только что (по ним
     * экран обновляет промокоды и правила); итог главнее «Отменено» и срока. Чужой ребёнок — не наш итог.
     */
    fun apply(acts: List<Proto.ActStatus>, nowMs: Long): List<SavedAction> {
        if (acts.isEmpty()) return emptyList()
        val byId = acts.associateBy { it.id }
        val changed = ArrayList<SavedAction>()
        val out = all().map { a ->
            val st = byId[a.id]
            val phase = when (st?.state) {
                Proto.ActState.DONE -> ActPhase.DONE
                Proto.ActState.FAILED -> ActPhase.FAILED
                Proto.ActState.UNKNOWN -> ActPhase.UNKNOWN
                null -> null
            }
            if (st == null || phase == null || st.child != a.child) return@map a
            if (a.phase == phase && a.message == st.message && a.error == st.error) return@map a
            a.copy(phase = phase, message = st.message, error = st.error, phaseAtMs = nowMs).also { changed.add(it) }
        }
        if (changed.isNotEmpty()) save(out)
        return changed
    }

    /**
     * Ответ phone/cancel: canceled — «Отменено»; иначе (компьютер уже забрал или сервер его не знает) —
     * ждём итог в отчёте. Итог, уже пришедший раньше, не перетирается.
     */
    fun cancelAnswer(id: String, canceled: Boolean, nowMs: Long) {
        val list = all()
        val out = list.map { a ->
            if (a.id != id || a.phase.final) a else a.copy(phase = if (canceled) ActPhase.CANCELED else ActPhase.HANDED, phaseAtMs = nowMs)
        }
        if (out != list) save(out)
    }

    /** «Убрать» у не выполненного. */
    fun close(id: String) {
        val list = all()
        if (list.any { it.id == id }) save(list.filter { it.id != id })
    }

    /** Убрать строки, которые уже не видны. */
    fun prune(nowMs: Long, zone: ZoneId) {
        val list = all()
        val keep = list.filter { view(it, nowMs, zone) != null }
        if (keep.size != list.size) save(keep)
    }

    fun clear() = kv.putString(KEY, null)

    private fun save(list: List<SavedAction>) {
        val arr = JSONArray()
        for (a in list) arr.put(toJson(a))
        kv.putString(KEY, arr.toString())
    }

    private fun toJson(a: SavedAction): JSONObject = JSONObject()
        .put("id", a.id)
        .put("holdId", a.holdId)
        .put("child", a.child)
        .put("op", a.op)
        .put("label", a.label)
        .put("sentAt", a.sentAtMs)
        .put("exp", a.expMs)
        .put("key", a.key)
        .put("phase", a.phase.name)
        .put("message", a.message)
        .put("error", a.error)
        .put("phaseAt", a.phaseAtMs)

    private fun fromJson(o: JSONObject): SavedAction? {
        val id = o.optString("id", "")
        if (id.isEmpty()) return null
        return SavedAction(
            id = id,
            holdId = o.optString("holdId", ""),
            child = o.optLong("child", 0),
            op = o.optString("op", ""),
            label = o.optString("label", ""),
            sentAtMs = o.optLong("sentAt", 0),
            expMs = maxOf(0L, o.optLong("exp", 0)),
            key = o.optString("key", ""),
            phase = ActPhase.of(o.optString("phase", "")),
            message = o.optString("message", ""),
            error = o.optString("error", ""),
            phaseAtMs = o.optLong("phaseAt", 0),
        )
    }
}
