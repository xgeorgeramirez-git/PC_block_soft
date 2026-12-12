package ru.atlas404.pcblock.proto

import ru.atlas404.pcblock.store.RulesBook
import java.util.Locale

/**
 * Экран «Лимиты и запретные часы» на телефоне (FR-48, D-122, протокол 1.6, раздел 5е) без Compose:
 * черновик правил, проверки теми же правилами и текстами, что окно родителя (FR-16, FR-17, R7;
 * internal/service/texts.go), сборка rulesSet и разбор ответа. Экран только показывает State.
 */
object RulesModel {
    /** Столбец дня: «Общее», «Игры», «Видео и соцсети». */
    enum class Col { TOTAL, GAMES, VIDEO }

    /** Ошибка у поля; resName — строка strings.xml (тексты окна, П1-25). */
    enum class Err(val resName: String) {
        OVER_DAY("rules_err_over_day"),
        NEGATIVE("rules_err_negative"),
        SAME("rules_err_same"),
        RANGE("rules_err_range"),
        DAY_FULL("rules_err_day_full"),
    }

    /** Поле дня как набрано: часы и минуты текстом (неверное видно у поля, а не теряется) и «Без лимита». */
    data class Cell(val h: String, val m: String, val unlimited: Boolean)

    data class Day(val weekday: Int, val total: Cell, val games: Cell, val video: Cell) {
        fun cell(c: Col): Cell = when (c) {
            Col.TOTAL -> total
            Col.GAMES -> games
            Col.VIDEO -> video
        }

        fun with(c: Col, v: Cell): Day = when (c) {
            Col.TOTAL -> copy(total = v)
            Col.GAMES -> copy(games = v)
            Col.VIDEO -> copy(video = v)
        }
    }

    /** Отказ invalid компьютера: его текст у поля field; у промежутка — сам промежуток (по forbidIdx). */
    data class PcError(val message: String, val field: String, val interval: Proto.RuleInterval?)

    /**
     * Состояние экрана. base — последние полученные правила (null — ещё не было), asOfMs — «данные на».
     * changed — компьютер ответил changed: правки родителя видны, fresh — свежие правила для «Загрузить заново».
     */
    data class State(
        val child: Long,
        val base: Proto.Rules?,
        val asOfMs: Long,
        val days: List<Day>,
        val forbid: List<Proto.RuleInterval>,
        val changed: Boolean = false,
        val fresh: Proto.Rules? = null,
        val freshTs: Long = 0,
        val pc: PcError? = null,
    )

    /** Что уйдёт в rulesSet: только изменённые части, каждая со своей версией. */
    data class Request(val limits: Proto.RulesPart<Proto.RuleLimit>?, val forbid: Proto.RulesPart<Proto.RuleInterval>?)

    /** Ошибка промежутка и поле, у которого её показать (start, end — как окно). */
    data class IvCheck(val err: Err, val field: String)

    const val MAX_LIMIT_MIN = 24 * 60
    const val FALLBACK_WORKDAY_MIN = 120
    const val FALLBACK_WEEKEND_MIN = 240
    const val FALLBACK_CATEGORY_MIN = 60

    // ---------- загрузка ----------

    /** Экран открыт: сохранённые правила (если были) видны сразу, свежие придут ответом rulesGet. */
    fun open(child: Long, stored: RulesBook.Entry?): State =
        if (stored != null) fromRules(child, stored.rules, stored.ts) else State(child, null, 0, emptyList(), emptyList())

    /**
     * Загрузка rulesGet на открытом экране: want — экран ждёт загрузку (открыт или компьютер вернулся на
     * связь), wasOnline — связь при прошлой проверке.
     */
    data class Loader(val want: Boolean = false, val wasOnline: Boolean = false)

    /**
     * Связь или занятость изменились (и экран открыт): новый Loader и слать ли rulesGet сейчас. Свежих
     * правил нет и компьютер вернулся на связь — загрузку ждать снова; шлём, когда на связи и нет другой
     * команды. После отправки want снят: неудачный ответ сам по кругу не повторяется (seq тратится) —
     * для него «Загрузить заново».
     */
    fun tick(l: Loader, fresh: Boolean, online: Boolean, busy: Boolean): Pair<Loader, Boolean> {
        val want = !fresh && (l.want || (!l.wasOnline && online))
        val send = want && online && !busy
        return Loader(want = want && !send, wasOnline = online) to send
    }

    /** Что показать, пока свежих правил с компьютера нет (правила только для чтения). */
    enum class LoadHint { NONE, LOADING, OFFLINE, RETRY }

    /**
     * NONE — свежие загружены (или ждут «Загрузить заново» после changed — своя карточка); LOADING — идёт
     * команда; OFFLINE — пояснение «Компьютер не на связи с HH:MM»; RETRY — на связи, но загрузить не
     * удалось: пояснение и «Загрузить заново».
     */
    fun loadHint(fresh: Boolean, changed: Boolean, online: Boolean, busy: Boolean): LoadHint = when {
        fresh || changed -> LoadHint.NONE
        busy -> LoadHint.LOADING
        !online -> LoadHint.OFFLINE
        else -> LoadHint.RETRY
    }

    /** Пришли правила (rulesGet, ok, «Загрузить заново»): черновик = правила компьютера. */
    fun loaded(s: State, r: Proto.Rules, ts: Long): State = fromRules(s.child, r, ts)

    private fun fromRules(child: Long, r: Proto.Rules, ts: Long): State =
        State(child, r, ts, r.limits.sortedBy { it.weekday }.map(::dayOf), sortForbid(r.forbid))

    private fun dayOf(l: Proto.RuleLimit) = Day(
        l.weekday,
        cellOf(l.totalMin, l.unlimited),
        cellOf(l.gamesMin, l.gamesUnlimited),
        cellOf(l.videoMin, l.videoUnlimited),
    )

    private fun cellOf(min: Int, unlimited: Boolean): Cell {
        val m = maxOf(0, min)
        return Cell((m / 60).toString(), String.format(Locale.ROOT, "%02d", m % 60), unlimited)
    }

    /** Минуты поля: пустое — 0. */
    fun minutes(c: Cell): Int = (c.h.toIntOrNull() ?: 0) * 60 + (c.m.toIntOrNull() ?: 0)

    // ---------- правки лимитов ----------

    fun setCell(s: State, weekday: Int, col: Col, h: String, m: String): State =
        edit(s) { d -> if (d.weekday == weekday) d.with(col, d.cell(col).copy(h = h, m = m)) else d }

    /**
     * «Без лимита»: при включении минуты помнятся; при выключении дня без минут — шаблон окна (будни 2 ч,
     * выходные 4 ч, игры и видео 1 ч), иначе «снял галочку» значило бы «нельзя совсем».
     */
    fun setUnlimited(s: State, weekday: Int, col: Col, on: Boolean): State = edit(s) { d ->
        if (d.weekday != weekday) return@edit d
        val c = d.cell(col)
        if (on) return@edit d.with(col, c.copy(unlimited = true))
        if (minutes(c) > 0) return@edit d.with(col, c.copy(unlimited = false))
        val fallback = when (col) {
            Col.TOTAL -> if (weekday <= 5) FALLBACK_WORKDAY_MIN else FALLBACK_WEEKEND_MIN
            Col.GAMES, Col.VIDEO -> FALLBACK_CATEGORY_MIN
        }
        d.with(col, cellOf(fallback, false))
    }

    /** «Как в понедельник: на все будни». */
    fun copyMonday(s: State): State = copyDay(s, 1, listOf(2, 3, 4, 5))

    /** «Как в субботу: на воскресенье». */
    fun copySaturday(s: State): State = copyDay(s, 6, listOf(7))

    private fun copyDay(s: State, from: Int, to: List<Int>): State {
        val src = s.days.firstOrNull { it.weekday == from } ?: return s
        return edit(s) { d -> if (d.weekday in to) src.copy(weekday = d.weekday) else d }
    }

    /** «Отменить изменения»: черновик снова как последние правила компьютера. */
    fun reset(s: State): State = s.base?.let { fromRules(s.child, it, s.asOfMs) } ?: s

    /** «Загрузить заново» после changed: свежие правила из ответа (правки родителя отбрасываются по его нажатию). */
    fun reload(s: State): State = s.fresh?.let { fromRules(s.child, it, s.freshTs) } ?: s.copy(changed = false)

    private inline fun edit(s: State, f: (Day) -> Day): State = s.copy(days = s.days.map(f), pc = null)

    // ---------- проверки и сборка ----------

    /** Имя поля, как у окна и в ответе компьютера: limits.N, games.N, video.N. */
    fun field(col: Col, weekday: Int): String = when (col) {
        Col.TOTAL -> "limits.$weekday"
        Col.GAMES -> "games.$weekday"
        Col.VIDEO -> "video.$weekday"
    }

    /** Ошибки у полей (правила weekFromLimits окна): больше 24 ч — «Не больше 24 ч»; «Без лимита» не проверяется. */
    fun errors(s: State): Map<String, Err> {
        val out = LinkedHashMap<String, Err>()
        for (d in s.days) {
            for (c in Col.values()) {
                val cell = d.cell(c)
                if (!cell.unlimited && minutes(cell) > MAX_LIMIT_MIN) out[field(c, d.weekday)] = Err.OVER_DAY
            }
        }
        return out
    }

    /** Лимиты для rulesSet (как wireLimits окна: у «Без лимита» минуты 0); есть ошибки или нет правил — null. */
    fun wire(s: State): List<Proto.RuleLimit>? {
        if (s.base == null || s.days.size != 7 || errors(s).isNotEmpty()) return null
        return s.days.sortedBy { it.weekday }.map { d ->
            Proto.RuleLimit(
                weekday = d.weekday,
                totalMin = if (d.total.unlimited) 0 else minutes(d.total),
                unlimited = d.total.unlimited,
                gamesMin = if (d.games.unlimited) 0 else minutes(d.games),
                gamesUnlimited = d.games.unlimited,
                videoMin = if (d.video.unlimited) 0 else minutes(d.video),
                videoUnlimited = d.video.unlimited,
            )
        }
    }

    private fun norm(l: Proto.RuleLimit) = l.copy(
        totalMin = if (l.unlimited) 0 else l.totalMin,
        gamesMin = if (l.gamesUnlimited) 0 else l.gamesMin,
        videoMin = if (l.videoUnlimited) 0 else l.videoMin,
    )

    private fun limitsDirty(s: State): Boolean {
        val base = s.base ?: return false
        val w = wire(s) ?: return true
        return w.map(::norm) != base.limits.sortedBy { it.weekday }.map(::norm)
    }

    private fun forbidDirty(s: State): Boolean {
        val base = s.base ?: return false
        return sortForbid(s.forbid) != sortForbid(base.forbid)
    }

    /**
     * Сохранение ждёт компьютер (FR-48, FR-49): черновик считается отправленным — base = черновик с прежними
     * версиями (их и сверит компьютер). Ошибки в полях или правил нет — состояние не меняется.
     */
    fun queued(s: State): State {
        val base = s.base ?: return s
        val limits = wire(s) ?: return s
        return s.copy(base = base.copy(limits = limits, forbid = sortForbid(s.forbid)), pc = null)
    }

    /** Есть несохранённые изменения: внизу «Сохранить» и «Отменить изменения», при уходе — «Сохранить изменения?». */
    fun dirty(s: State): Boolean = limitsDirty(s) || forbidDirty(s)

    /** Команда rulesSet: только изменённые части; ошибки у полей, нет изменений или ждёт «Загрузить заново» — null. */
    fun request(s: State): Request? {
        val base = s.base ?: return null
        if (s.changed || errors(s).isNotEmpty()) return null
        val lim = if (limitsDirty(s)) Proto.RulesPart(base.limitsVer, wire(s) ?: return null) else null
        val f = if (forbidDirty(s)) Proto.RulesPart(base.forbidVer, sortForbid(s.forbid)) else null
        if (lim == null && f == null) return null
        return Request(lim, f)
    }

    /**
     * Ответ компьютера на rulesGet/rulesSet: ok с rules — черновик = правила ответа, «данные на» — время ответа;
     * changed — правки остаются, свежие правила ждут «Загрузить заново»; invalid — текст компьютера у поля.
     * Остальные отказы экран показывает текстом (Problem), состояние не меняется.
     */
    fun onReply(s: State, r: Proto.CmdReply): State = when {
        r.ok && r.rules != null -> loaded(s, r.rules, if (r.ts > 0) r.ts else s.asOfMs)
        r.ok -> s.copy(pc = null)
        r.error == "changed" -> s.copy(changed = true, fresh = r.rules, freshTs = r.ts, pc = null)
        r.error == "invalid" -> s.copy(
            pc = PcError(r.message, r.field, r.forbidIdx?.let { sortForbid(s.forbid).getOrNull(it) }),
        )
        else -> s
    }

    // ---------- запретные часы ----------

    private fun sortForbid(l: List<Proto.RuleInterval>) = l.sortedWith(compareBy({ it.weekday }, { it.startMin }, { it.endMin }))

    /** Промежутки дня по порядку начала (номер в этом списке — для правки и удаления). */
    fun dayIntervals(s: State, weekday: Int): List<Proto.RuleInterval> = s.forbid.filter { it.weekday == weekday }

    /** «Добавить» доступна, пока у дня меньше 6 промежутков (R7). */
    fun canAdd(s: State, weekday: Int): Boolean = dayIntervals(s, weekday).size < Proto.MAX_FORBID_PER_DAY

    fun addInterval(s: State, weekday: Int, start: Int, end: Int): State {
        if (!canAdd(s, weekday)) return s
        return s.copy(forbid = sortForbid(s.forbid + Proto.RuleInterval(weekday, start, end)), pc = null)
    }

    fun replaceInterval(s: State, weekday: Int, index: Int, start: Int, end: Int): State {
        val day = dayIntervals(s, weekday)
        if (index !in day.indices) return s
        val next = day.mapIndexed { i, iv -> if (i == index) Proto.RuleInterval(weekday, start, end) else iv }
        return s.copy(forbid = sortForbid(s.forbid.filter { it.weekday != weekday } + next), pc = null)
    }

    fun removeInterval(s: State, weekday: Int, index: Int): State {
        val day = dayIntervals(s, weekday)
        if (index !in day.indices) return s
        return s.copy(forbid = sortForbid(s.forbid.filter { it.weekday != weekday } + day.filterIndexed { i, _ -> i != index }), pc = null)
    }

    /** Поля «с» и «до» (как hSaveSchedule окна): не время — «Время должно быть от 00:00 до 23:59»; равны — «Начало и конец совпадают». */
    fun checkInterval(start: String, end: String): IvCheck? {
        val a = parseClock(start) ?: return IvCheck(Err.RANGE, "start")
        val b = parseClock(end) ?: return IvCheck(Err.RANGE, "end")
        return if (a == b) IvCheck(Err.SAME, "end") else null
    }

    private val CLOCK = Regex("^(\\d{1,2}):(\\d{1,2})$")

    /** «21:00» или «7:05» в минуты от полуночи; не время — null. */
    fun parseClock(text: String): Int? {
        val m = CLOCK.matchEntire(text.trim()) ?: return null
        val h = m.groupValues[1].toInt()
        val min = m.groupValues[2].toInt()
        if (h > 23 || min > 59) return null
        return h * 60 + min
    }

    /** Маска поля времени (как maskClock окна): цифры, двоеточие само, часы ≤ 23, первая цифра минут ≤ 5. */
    fun maskClock(raw: String): String {
        var d = raw.filter { it in '0'..'9' }
        if (d.isEmpty()) return ""
        if (d[0] > '2') d = "0$d"
        d = d.take(4)
        var hh = d.take(2)
        if (hh.length == 2 && hh.toInt() > 23) hh = "23"
        if (d.length <= 2) return hh
        var mm = d.substring(2)
        if (mm[0] > '5') mm = "5" + mm.substring(1)
        return "$hh:$mm"
    }

    /** Поле часов: только цифры, не больше двух (25 видно и даёт «Не больше 24 ч»). */
    fun maskHours(raw: String): String = raw.filter { it in '0'..'9' }.take(2)

    /** Поле минут: только цифры, не больше 59. */
    fun maskMinutes(raw: String): String {
        val d = raw.filter { it in '0'..'9' }.take(2)
        return if (d.isNotEmpty() && d.toInt() > 59) "59" else d
    }

    fun clockText(min: Int): String = String.format(Locale.ROOT, "%02d:%02d", min / 60, min % 60)

    /** Конец не позже начала — промежуток через полночь (принадлежит дню начала, R7). */
    fun crossesMidnight(iv: Proto.RuleInterval): Boolean = iv.endMin <= iv.startMin

    fun nextDay(weekday: Int): Int = weekday % 7 + 1
}
