package ru.atlas404.pcblock.ui

import android.app.Application
import android.os.Build
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.withContext
import ru.atlas404.pcblock.crypto.PhoneKey
import ru.atlas404.pcblock.net.CancelResult
import ru.atlas404.pcblock.net.RelayClient
import ru.atlas404.pcblock.net.RelayException
import ru.atlas404.pcblock.net.SendResult
import ru.atlas404.pcblock.proto.B64
import ru.atlas404.pcblock.proto.BankRules
import ru.atlas404.pcblock.proto.Crypto
import ru.atlas404.pcblock.proto.Format
import ru.atlas404.pcblock.proto.NoteRetry
import ru.atlas404.pcblock.proto.Problem
import ru.atlas404.pcblock.proto.PromoRules
import ru.atlas404.pcblock.proto.Proto
import ru.atlas404.pcblock.proto.ProtoException
import ru.atlas404.pcblock.proto.RecentStickers
import ru.atlas404.pcblock.proto.RulesModel
import ru.atlas404.pcblock.proto.SoundNames
import ru.atlas404.pcblock.store.ActPhase
import ru.atlas404.pcblock.store.HoldRetry
import ru.atlas404.pcblock.store.Prefs
import ru.atlas404.pcblock.store.SavedAction
import ru.atlas404.pcblock.store.SavedNote
import ru.atlas404.pcblock.R
import java.security.SecureRandom
import java.time.ZoneId

enum class Screen { CONNECT, COMPARE, MAIN }

/** Сборка data команды: компьютер, seq, ts и срок с id ждущего действия (null — без ожидания). */
internal typealias CmdBuild = (Proto.Peer, Long, Long, Proto.Hold?) -> ByteArray

/** Действия «Промокодов»: после их итога список запрашивается заново (5ж). */
private val PROMO_ACT_OPS = setOf(Proto.OP_PROMO_CREATE, Proto.OP_PROMO_GEN, Proto.OP_PROMO_DELETE)

/** Итог команды для карточки ребёнка: текст компьютера («Добавлено 15 минут») или ошибка. */
data class CmdNote(val childId: Long, val ok: Boolean, val message: String, val problem: Problem?)

/** Нижнее меню (FR-45): «Дети», «Промокоды», «Настройки». */
enum class Tab { KIDS, PROMOS, SETTINGS }

/** Вложенный экран поверх вкладки «Дети»; системная «Назад» его закрывает. */
sealed interface Sub {
    data class Bank(val child: Long) : Sub
    data class Pending(val child: Long) : Sub
    data class Note(val child: Long) : Sub
    data class Stats(val child: Long) : Sub
    data class Rules(val child: Long) : Sub
}

/** Итог на экране правил: текст компьютера («Сохранено. Новые правила уже действуют») или ошибка. */
data class RulesNote(val ok: Boolean, val message: String, val problem: Problem?)

/** Что делали на экране «Промокоды». */
enum class PromoAct { LIST, CREATE, GEN, DELETE }

/** Итог команды «Промокодов»: текст компьютера («Промокод SUMMER на 30 минут готов») или ошибка. */
data class PromoNote(val act: PromoAct, val ok: Boolean, val message: String, val problem: Problem?)

/** Итог решения о программе («SuperGame: игра»); id — чтобы одинаковый ответ показался снова. */
data class DecideNote(val key: String, val ok: Boolean, val message: String, val problem: Problem?, val id: Long)

/** Состояние приложения и сценарий родителя (план M7, «UX-сценарий», шаги 4–8). */
class AppViewModel(app: Application) : AndroidViewModel(app) {
    companion object {
        const val POLL_MS = 15_000L

        /** После отправки сообщения отметки обновляются чаще: раз в 3 с в течение минуты. */
        const val FAST_POLL_MS = 3_000L
        const val FAST_WINDOW_MS = 60_000L
        const val COMPARE_TTL_MS = 10 * 60_000L
    }

    private val prefs = Prefs(app)
    private val rnd = SecureRandom()
    private val noteRetry = NoteRetry() // повтор сообщения без ответа — с тем же id

    var screen by mutableStateOf(Screen.CONNECT)
        private set

    // ---------- подключение ----------
    var url by mutableStateOf(prefs.url)
    var code by mutableStateOf("")
    var connectBusy by mutableStateOf(false)
        private set
    var connectError by mutableStateOf<Problem?>(null)
        private set

    // ---------- сверка ----------
    private data class PairWait(
        val url: String,
        val pcId: String,
        val phoneId: String,
        val token: String,
        val pcPub: String,
        val sas: String,
        val startedMs: Long,
    )

    private var pending: PairWait? = null
    var sas by mutableStateOf("")
        private set
    var compareDeadlineMs by mutableStateOf(0L)
        private set

    // ---------- главный экран ----------
    var link by mutableStateOf<Format.Link?>(null)
        private set
    var report by mutableStateOf<Proto.Report?>(null)
        private set
    var mainError by mutableStateOf<Problem?>(null)
        private set
    var needRepair by mutableStateOf(false)
        private set
    var busyChild by mutableStateOf<Long?>(null)
        private set
    var note by mutableStateOf<CmdNote?>(null)
        private set

    // ---------- сообщения (FR-41) ----------
    /** Последние сообщения по детям (до 3 на ребёнка), отметки из отчёта. */
    var notes by mutableStateOf<List<SavedNote>>(prefs.notes.all())
        private set
    var noteBusy by mutableStateOf(false)
        private set
    var noteError by mutableStateOf<Problem?>(null)
        private set

    /** Выбор «сколько показывать», запоминается на телефоне. */
    var noteShowSec by mutableStateOf(prefs.notes.showSec)
        private set

    /** Стикеры и звуки сообщения — по файлам assets (ui/StickerAssets.kt), не константа. */
    val noteStickers: List<String> = MessageAssets.stickers(app)
    val noteSounds: List<Int> = MessageAssets.sounds(app)

    /** Звук сообщения: последний выбранный (0 — «Без звука»); звука нет в наборе — первый из набора. */
    var noteSound by mutableStateOf(knownSound(prefs.notes.sound))
        private set

    /** Стикер нового сообщения: «Без стикера» (""), не запоминается между сообщениями (FR-41). */
    var noteSticker by mutableStateOf("")
        private set
    private var fastUntilMs = 0L

    /** Когда компьютер последний раз был на связи (для «не на связи с HH:MM» в отказе команды). */
    var lastSeenMs by mutableStateOf(0L)
        private set

    /** Названия звуков (assets/sounds/message/names.json, D-104); нет файла — «Звук N». */
    val soundNames: Map<Int, String> = runCatching {
        app.assets.open("${MessageAssets.SOUNDS}/names.json").bufferedReader(Charsets.UTF_8).use { it.readText() }
    }.map(SoundNames::parse).getOrDefault(emptyMap())

    /** Последние выбранные стикеры (D-103): попадают сюда после принятой отправки (R-15). */
    var recentStickers by mutableStateOf(prefs.recentStickers)
        private set

    /** Сетка экрана сообщения: 7 последних, добивка — первые по номеру. */
    val noteGrid: List<String> get() = RecentStickers.grid(recentStickers, noteStickers)

    // ---------- навигация (FR-45) ----------
    var tab by mutableStateOf(Tab.KIDS)
        private set
    var sub by mutableStateOf<Sub?>(null)
        private set

    /** Развёрнутая карточка ребёнка; null — первая. */
    var expandedChild by mutableStateOf<Long?>(null)

    // ---------- копилка, промокоды, решения (FR-44, FR-45, FR-47) ----------
    /** Последний список промокодов (кэш на телефоне) и время ответа компьютера. */
    var promos by mutableStateOf(Proto.parsePromos(prefs.promosRaw))
        private set
    var promosTs by mutableStateOf(prefs.promosTs)
        private set
    var promoBusy by mutableStateOf<PromoAct?>(null)
        private set
    var promoNote by mutableStateOf<PromoNote?>(null)
        private set

    /** Новые коды «Придумать» для «Скопировать все». */
    var genCodes by mutableStateOf<List<String>>(emptyList())
        private set
    var decideBusy by mutableStateOf<String?>(null)
        private set
    var decideNote by mutableStateOf<DecideNote?>(null)
        private set

    // ---------- лимиты и запретные часы (FR-48) ----------
    /** Экран правил открытого ребёнка; null — не открыт. */
    var rules by mutableStateOf<RulesModel.State?>(null)
        private set
    var rulesBusy by mutableStateOf(false)
        private set
    var rulesNote by mutableStateOf<RulesNote?>(null)
        private set

    /** Правила загружены с компьютера в этот раз (rulesGet): до этого видны сохранённые, только для чтения. */
    var rulesFresh by mutableStateOf(false)
        private set

    /** Загрузка rulesGet открытого экрана: ждёт ли экран её (RulesModel.tick). */
    private var rulesLoader = RulesModel.Loader()

    /**
     * Править можно, когда команда не идёт и правила есть: компьютер на связи и свежие правила загружены —
     * или сохранение может подождать компьютер (FR-48, FR-49): тогда правятся последние полученные, а
     * изменённые за это время на компьютере не перезапишутся (версии, «Не выполнено: правила изменились»).
     */
    val rulesEditable: Boolean get() = !rulesBusy && rules?.base != null && ((pcOnline && rulesFresh) || canHold)

    // ---------- действия ждут компьютер (FR-49, протокол 5ж) ----------
    /** Что умеет сервер связи (phone/status, раздел 3): "holdCmd" — держит действия. */
    var features by mutableStateOf<Set<String>>(emptySet())
        private set

    /** Ждущие действия с отметками (store/ActionBook); видимость по времени считает экран. */
    var acts by mutableStateOf<List<SavedAction>>(prefs.acts.all())
        private set

    /** Идёт отмена этого действия (id); отмена seq не тратит и другие команды не держит. */
    var cancelBusy by mutableStateOf<String?>(null)
        private set

    /** Отмена не дошла до сервера: текст под списком ждущих. */
    var actProblem by mutableStateOf<Problem?>(null)
        private set

    /** Действия могут ждать выключенный компьютер: умеют и сервер (holdCmd), и компьютер (held:1). */
    val canHold: Boolean get() = Proto.canHold(features, report)

    /** Действие можно отправить: компьютер на связи или оно подождёт его до конца дня (FR-49). */
    val canAct: Boolean get() = pcOnline || canHold

    /** Компьютер на связи, выключен или спит: последний отчёт с power главнее связи (раздел 6, D-119). */
    val pcState: Format.PcState get() = Format.pcState(link, report, lastSeenMs)

    /** Компьютер на связи (опрашивал сервер не дальше минуты назад) и не прислал «выключаюсь» или «засыпаю». */
    val pcOnline: Boolean get() = pcState.online

    /** Идёт любая отправка: одна команда за раз (общий счёт seq). */
    val isBusy: Boolean get() = busyChild != null || noteBusy || promoBusy != null || decideBusy != null || rulesBusy

    private var peer: Proto.Peer? = null
    private var pollJob: Job? = null
    private val refreshLock = Mutex()

    init {
        if (prefs.paired && PhoneKey.load() != null) {
            peer = loadPeer()
            if (peer != null) {
                screen = Screen.MAIN
                loadSavedReport()
            }
        }
        if (screen != Screen.MAIN && prefs.paired) forgetAll()
    }

    // ---------- подключение (шаг 4) ----------

    fun connect() {
        if (connectBusy) return
        val base = Format.baseUrl(url)
        if (base == null) {
            connectError = Problem.BAD_ADDRESS
            return
        }
        val c = Format.pairCode(code)
        if (c == null) {
            connectError = Problem.CODE_FORMAT
            return
        }
        connectBusy = true
        connectError = null
        viewModelScope.launch {
            val r = withContext(Dispatchers.IO) { pairNow(base, c) }
            connectBusy = false
            r.onSuccess { p ->
                pending = p
                sas = p.sas
                compareDeadlineMs = p.startedMs + COMPARE_TTL_MS
                screen = Screen.COMPARE
            }.onFailure { e ->
                PhoneKey.forget()
                connectError = when (e) {
                    is RelayException -> Problem.fromRelay(e.code, pairing = true)
                    is KeyFailure -> Problem.KEY
                    else -> Problem.PAIR_FAILED
                }
            }
        }
    }

    private class KeyFailure : Exception()

    /** Привязка по протоколу, раздел 4: pair1 → pair1r → pair2 → pair2r, проверка обязательства, число. */
    private fun pairNow(base: String, code: String): Result<PairWait> = runCatching {
        val key = try {
            PhoneKey.create()
        } catch (e: Exception) {
            throw KeyFailure()
        }
        val client = RelayClient(base)
        val res = client.pair(code, Proto.pair1Body(key.publicDer, deviceName()))
        if (res.reply.from != res.pcId) throw ProtoException("ответ не от компьютера")
        val p1 = Proto.parsePair1R(res.reply.kind, res.reply.body)
        val nPhone = ByteArray(Proto.NONCE_LEN).also { rnd.nextBytes(it) }
        val m2 = client.send(res.phoneToken, Proto.KIND_PAIR2, Proto.pair2Body(nPhone))
        if (m2.from != res.pcId) throw ProtoException("ответ не от компьютера")
        val nPc = Proto.parsePair2R(m2.kind, m2.body)
        if (!Proto.commitMatches(p1, key.publicDer, nPc)) throw ProtoException("обязательство не сошлось")
        PairWait(
            url = base,
            pcId = res.pcId,
            phoneId = res.phoneId,
            token = res.phoneToken,
            pcPub = B64.enc(p1.pcPubDer),
            sas = Crypto.sas(p1.pcPubDer, key.publicDer, nPc, nPhone),
            startedMs = System.currentTimeMillis(),
        )
    }

    private fun deviceName(): String {
        val maker = Build.MANUFACTURER.orEmpty().replaceFirstChar { it.uppercase() }
        val model = Build.MODEL.orEmpty()
        val name = if (model.startsWith(maker, ignoreCase = true)) model else "$maker $model"
        return Proto.cleanName(name).ifEmpty { "Android" }
    }

    // ---------- сверка (шаги 5, 8) ----------

    fun confirmMatch() {
        val p = pending ?: return
        if (System.currentTimeMillis() - p.startedMs > COMPARE_TTL_MS) {
            cancelCompare()
            return
        }
        prefs.savePairing(p.url, p.pcId, p.phoneId, p.token, p.pcPub)
        pending = null
        sas = ""
        code = ""
        peer = loadPeer()
        report = null
        note = null
        notes = emptyList()
        noteError = null
        mainError = null
        needRepair = false
        resetScreens()
        screen = Screen.MAIN
        refreshNow()
    }

    /** «Не совпадает» или 10 минут без ответа: ключи забыты, начать заново. */
    fun cancelCompare() {
        pending = null
        sas = ""
        PhoneKey.forget()
        connectError = Problem.PAIR_CANCELLED
        code = ""
        screen = Screen.CONNECT
    }

    // ---------- главный экран (шаг 6) ----------

    fun startPolling() {
        if (screen != Screen.MAIN || pollJob?.isActive == true) return
        pollJob = viewModelScope.launch {
            while (isActive) {
                refresh()
                delay(if (System.currentTimeMillis() < fastUntilMs) FAST_POLL_MS else POLL_MS)
            }
        }
    }

    fun stopPolling() {
        pollJob?.cancel()
        pollJob = null
    }

    fun refreshNow() {
        viewModelScope.launch { refresh() }
    }

    private suspend fun refresh() {
        val pr = peer ?: return
        if (!refreshLock.tryLock()) return
        try {
            val token = prefs.phoneToken
            val r = withContext(Dispatchers.IO) { runCatching { RelayClient(prefs.url).status(token) } }
            if (peer !== pr) return // телефон отключён, пока шёл запрос
            r.onSuccess { st ->
                link = Format.link(st.serverNowMs, st.pcLastSeenMs)
                lastSeenMs = st.pcLastSeenMs
                features = st.features
                mainError = null
                needRepair = false
                st.report?.let { s ->
                    try {
                        val rep = Proto.openReport(pr, s, prefs.lastReportTs)
                        report = rep
                        prefs.saveReport(rep.ts, Proto.signedToJson(s).toString())
                        applyNoteStates(rep)
                        applyActs(rep.acts)
                    } catch (e: ProtoException) {
                        // Отчёт без подписи компьютера, чужой или старее показанного не показываем.
                    }
                }
            }.onFailure { e ->
                val code = (e as? RelayException)?.code ?: RelayClient.BAD_RESPONSE
                link = null
                mainError = Problem.fromRelay(code)
                needRepair = code == RelayClient.UNAUTHORIZED
            }
        } finally {
            refreshLock.unlock()
        }
    }

    // ---------- навигация ----------

    fun selectTab(t: Tab) {
        sub = null
        tab = t
    }

    /** Открыть вложенный экран: прежний итог команды на нём не показывается. */
    fun open(s: Sub) {
        when (s) {
            is Sub.Bank -> note = null
            is Sub.Pending -> decideNote = null
            is Sub.Note -> startNote()
            is Sub.Stats -> {}
            is Sub.Rules -> {
                rules = RulesModel.open(s.child, prefs.rules.get(s.child))
                rulesFresh = false
                rulesNote = null
                rulesLoader = RulesModel.Loader(want = true, wasOnline = pcOnline)
            }
        }
        sub = s
        if (s is Sub.Rules) rulesTick()
    }

    /** Закрыть вложенный экран; only — закрыть, только если открыт именно он. */
    fun closeSub(only: Sub? = null) {
        if (only == null || sub == only) sub = null
    }

    // ---------- команды (протокол, разделы 5, 5б, 5в) ----------

    /** Команда доп. времени: +N или −N минут ребёнку (протокол, раздел 5). */
    fun command(childId: Long, delta: Int) {
        if (delta == 0 || delta !in -Proto.MAX_DELTA..Proto.MAX_DELTA) {
            if (!isBusy && peer != null) note = CmdNote(childId, false, "", Problem.RANGE)
            return
        }
        val label = if (delta > 0) str(R.string.act_label_plus, delta) else str(R.string.act_label_minus, -delta)
        runCommand(childId, "", label) { pr, seq, ts, h -> Proto.commandData(pr.pcId, pr.phoneId, seq, ts, childId, delta, h) }
    }

    /** «Снять запрет на сегодня» (протокол, раздел 5б): та же нумерация seq, подпись и проверка ответа. */
    fun clearForbidden(childId: Long) {
        runCommand(childId, Proto.OP_NO_FORBIDDEN, str(R.string.act_label_no_forbidden)) { pr, seq, ts, h ->
            Proto.noForbiddenData(pr.pcId, pr.phoneId, seq, ts, childId, h)
        }
    }

    /** «Закончить перерыв» (раздел 5б, D-123): ответ «Перерыв закончен» / «Перерыва сейчас нет». */
    fun endBreak(childId: Long) {
        runCommand(childId, Proto.OP_END_BREAK, str(R.string.act_label_end_break)) { pr, seq, ts, h ->
            Proto.endBreakData(pr.pcId, pr.phoneId, seq, ts, childId, h)
        }
    }

    /** «Перерывы на отдых» (раздел 5б, FB-55): включить или выключить этому ребёнку. */
    fun setBreaks(childId: Long, on: Boolean) {
        runCommand(childId, Proto.OP_BREAK_SET, str(if (on) R.string.act_label_breaks_on else R.string.act_label_breaks_off)) { pr, seq, ts, h ->
            Proto.breakSetData(pr.pcId, pr.phoneId, seq, ts, childId, on, h)
        }
    }

    /** «Положить N минут» в копилку (раздел 5в): неверное поле (не 1…600) не отправляется. */
    fun bankAdd(childId: Long, raw: String) {
        val m = BankRules.minutes(raw) ?: return
        if (!canAct) return
        runCommand(childId, Proto.OP_BANK_ADD, str(R.string.act_label_bank_add, m)) { pr, seq, ts, h ->
            Proto.bankAddData(pr.pcId, pr.phoneId, seq, ts, childId, m, h)
        }
    }

    /** «Обнулить копилку» после подтверждения (раздел 5в). */
    fun bankClear(childId: Long) {
        if (!canAct) return
        runCommand(childId, Proto.OP_BANK_CLEAR, str(R.string.act_label_bank_clear)) { pr, seq, ts, h ->
            Proto.bankClearData(pr.pcId, pr.phoneId, seq, ts, childId, h)
        }
    }

    private fun runCommand(childId: Long, op: String, label: String, build: CmdBuild) {
        if (isBusy || peer == null) return
        busyChild = childId
        note = null
        val hold = canHold
        viewModelScope.launch {
            val out = withContext(Dispatchers.IO) { sendCommand(op, label, childId, "", hold, build) }
            busyChild = null
            // В отчёте из ответа today нет: статистика остаётся из последнего отдельного отчёта.
            out.reply?.report?.let(::takeReport)
            if (out.repair) needRepair = true
            note = if (out.queued != null) {
                // Сервер держит действие до конца дня (FR-49): не ошибка, строка в списке «Ждёт компьютера».
                acts = prefs.acts.all()
                CmdNote(childId, true, queuedText(out), null)
            } else {
                CmdNote(childId, out.problem == null, out.reply?.message.orEmpty(), out.problem)
            }
            if (out.queued != null && onlineAfter(out)) watchResult() else refresh()
        }
    }

    // ---------- лимиты и запретные часы (протокол, раздел 5е) ----------

    /**
     * Экран правил открыт, связь или занятость изменились (RulesScreen следит за pcOnline и isBusy):
     * свежих правил нет — rulesGet уходит, как только компьютер на связи и нет другой команды, и снова —
     * когда компьютер вернулся на связь (RulesModel.tick).
     */
    fun rulesTick() {
        val st = rules ?: return
        // Правки без связи ещё не сохранены: свежие правила с компьютера их не затирают (FR-49).
        if (RulesModel.dirty(st)) return
        val (next, send) = RulesModel.tick(rulesLoader, rulesFresh, pcOnline, isBusy)
        rulesLoader = next
        if (send) loadRules()
    }

    /** Загрузить правила с компьютера (экран открыт, «Загрузить заново»). Не на связи — остаются сохранённые. */
    fun loadRules() {
        val st = rules ?: return
        if (!pcOnline) return
        runRules(Proto.OP_RULES_GET, onOk = null) { pr, seq, ts, _ -> Proto.rulesGetData(pr.pcId, pr.phoneId, seq, ts, st.child) }
    }

    /** Правка черновика (поля, «Без лимита», «Как в понедельник», промежутки, «Отменить изменения»). */
    fun editRules(f: (RulesModel.State) -> RulesModel.State) {
        val st = rules ?: return
        if (!rulesEditable) return
        rules = f(st)
        rulesNote = null
    }

    /** «Загрузить заново» после «Правила изменились на компьютере». */
    fun reloadRules() {
        val st = rules ?: return
        if (rulesBusy) return
        rules = RulesModel.reload(st)
        rulesNote = null
        if (st.fresh == null) loadRules()
    }

    /** «Сохранить»: только изменённые части с их версиями; onSaved — после ok (уход с экрана из «Сохранить изменения?»). */
    fun saveRules(onSaved: (() -> Unit)? = null) {
        val st = rules ?: return
        if (!rulesEditable) return
        val req = RulesModel.request(st) ?: return
        val label = str(
            when {
                req.limits != null && req.forbid != null -> R.string.act_label_rules
                req.limits != null -> R.string.act_label_limits
                else -> R.string.act_label_forbid
            },
        )
        runRules(Proto.OP_RULES_SET, label, onSaved) { pr, seq, ts, h ->
            Proto.rulesSetData(pr.pcId, pr.phoneId, seq, ts, st.child, limits = req.limits, forbid = req.forbid, hold = h)
        }
    }

    private fun runRules(op: String, label: String = "", onOk: (() -> Unit)?, build: CmdBuild) {
        val child = rules?.child ?: return
        if (isBusy || peer == null) return
        rulesBusy = true
        rulesNote = null
        val hold = canHold
        viewModelScope.launch {
            val out = withContext(Dispatchers.IO) { sendCommand(op, label, child, "", hold, build) }
            rulesBusy = false
            if (out.repair) needRepair = true
            if (out.queued != null) {
                // Сохранение ждёт компьютер: черновик становится «отправленным», уход с экрана не спрашивает.
                acts = prefs.acts.all()
                rules?.takeIf { it.child == child }?.let { rules = RulesModel.queued(it) }
                rulesNote = RulesNote(true, if (onlineAfter(out)) queuedText(out) else str(R.string.rules_save_queued), null)
                if (onlineAfter(out)) watchResult()
                onOk?.invoke()
                return@launch
            }
            val reply = out.reply
            reply?.report?.let(::takeReport)
            // Правила ответа (ok и changed) — последние известные: хранятся для показа без связи.
            reply?.rules?.takeIf { it.child == child }?.let { prefs.rules.save(it, if (reply.ts > 0) reply.ts else System.currentTimeMillis()) }
            val cur = rules
            if (cur != null && cur.child == child && reply != null) {
                rules = RulesModel.onReply(cur, reply)
                if (reply.ok && reply.rules != null) rulesFresh = true
            }
            rulesNote = RulesNote(out.problem == null, if (op == Proto.OP_RULES_SET) reply?.message.orEmpty() else "", out.problem)
            if (out.problem == null && onOk != null) onOk()
        }
    }

    // ---------- промокоды (протокол, раздел 5г) ----------

    /**
     * Запросить список (вкладка открыта, возврат в приложение). Компьютер не на связи — показываем кэш.
     * Отчёта ещё нет или компьютер старше 0.8.4 — не шлём (Proto.newPcTabs).
     */
    fun loadPromos() {
        if (!pcOnline || promoBusy != null || !Proto.newPcTabs(report)) return
        runPromo(PromoAct.LIST, Proto.OP_PROMO_LIST, "") { pr, seq, ts, _ -> Proto.promoListData(pr.pcId, pr.phoneId, seq, ts) }
    }

    /** «Создать код»: поля проверены теми же правилами, что окно (R26); неверное не отправляется. */
    fun createPromo(code: String, min: String) {
        val c = PromoRules.checkCode(code).first ?: return
        if (PromoRules.checkMinutes(min) != null) return
        val m = PromoRules.number(min) ?: return
        runPromo(PromoAct.CREATE, Proto.OP_PROMO_CREATE, str(R.string.act_label_promo_create, c)) { pr, seq, ts, h ->
            Proto.promoCreateData(pr.pcId, pr.phoneId, seq, ts, c, m, h)
        }
    }

    /** «Придумать коды»: сколько 1…50, длина 4…12, состав digits/letters/mixed, минуты 1…600. */
    fun genPromos(count: String, len: String, charset: String, min: String) {
        if (PromoRules.checkCount(count) != null || PromoRules.checkLen(len) != null || PromoRules.checkMinutes(min) != null) return
        if (charset !in listOf(Proto.CHARSET_DIGITS, Proto.CHARSET_LETTERS, Proto.CHARSET_MIXED)) return
        val n = PromoRules.number(count) ?: return
        val l = PromoRules.number(len) ?: return
        val m = PromoRules.number(min) ?: return
        runPromo(PromoAct.GEN, Proto.OP_PROMO_GEN, str(R.string.act_label_promo_gen, n)) { pr, seq, ts, h ->
            Proto.promoGenData(pr.pcId, pr.phoneId, seq, ts, n, l, charset, m, h)
        }
    }

    /** Удалить действующий код (после подтверждения «Удалить код SUMMER?»). */
    fun deletePromo(code: String) {
        if (code.isEmpty() || code.length > Proto.MAX_DELETE_CODE) return
        runPromo(PromoAct.DELETE, Proto.OP_PROMO_DELETE, str(R.string.act_label_promo_delete, code)) { pr, seq, ts, h ->
            Proto.promoDeleteData(pr.pcId, pr.phoneId, seq, ts, code, h)
        }
    }

    /** Новая форма (лист «Создать код» или «Придумать коды»): прежний итог и прежние коды не показываются. */
    fun clearPromoNote() {
        if (promoBusy != null) return
        promoNote = null
        genCodes = emptyList()
    }

    private fun runPromo(act: PromoAct, op: String, label: String, build: CmdBuild) {
        // Чтение списка не ждёт компьютер (5ж); создать, придумать, удалить — ждут, если умеют сервер и компьютер.
        if (isBusy || peer == null || !(pcOnline || (act != PromoAct.LIST && canHold))) return
        promoBusy = act
        promoNote = null
        if (act == PromoAct.GEN) genCodes = emptyList()
        val hold = canHold
        viewModelScope.launch {
            val out = withContext(Dispatchers.IO) { sendCommand(op, label, 0, "", hold, build) }
            promoBusy = null
            if (out.repair) needRepair = true
            if (out.queued != null) {
                acts = prefs.acts.all()
                promoNote = PromoNote(act, true, queuedText(out), null)
                if (onlineAfter(out)) watchResult()
                return@launch
            }
            // Список пришёл (ok:true, promo_exists, not_found) — показываем его; нет — остаётся прежний кэш.
            out.reply?.promos?.let {
                promos = it
                promosTs = prefs.promosTs
            }
            if (act == PromoAct.GEN && out.problem == null) genCodes = out.reply?.codes.orEmpty()
            promoNote = PromoNote(act, out.problem == null, out.reply?.message.orEmpty(), out.problem)
        }
    }

    // ---------- решения о программах (протокол, раздел 5д) ----------

    /** «Игра», «Учёба», «Прочее», «Запретить»: решение для всех детей (R12). */
    fun decide(key: String, cat: String) {
        if (key.isEmpty() || cat !in Proto.CATS || isBusy || peer == null || !canAct) return
        decideBusy = key
        decideNote = null
        val name = report?.pending?.firstOrNull { it.id == key }?.name.orEmpty()
        val catText = str(
            when (cat) {
                Proto.CAT_GAMES -> R.string.act_cat_games
                Proto.CAT_STUDY -> R.string.act_cat_study
                Proto.CAT_OTHER -> R.string.act_cat_other
                else -> R.string.act_cat_blocked
            },
        )
        val label = str(R.string.act_label_decide, name, catText)
        val hold = canHold
        viewModelScope.launch {
            val out = withContext(Dispatchers.IO) {
                sendCommand(Proto.OP_DECIDE, label, 0, key, hold) { pr, seq, ts, h -> Proto.decideData(pr.pcId, pr.phoneId, seq, ts, key, cat, h) }
            }
            decideBusy = null
            out.reply?.report?.let(::takeReport)
            if (out.repair) needRepair = true
            if (out.queued != null) acts = prefs.acts.all()
            val msg = if (out.queued != null) queuedText(out) else out.reply?.message.orEmpty()
            decideNote = DecideNote(key, out.problem == null, msg, out.problem, System.nanoTime())
            if (out.queued != null && onlineAfter(out)) watchResult()
            refresh() // «Решение уже принято» — список обновляется отчётом
        }
    }

    /**
     * queued — сервер связи держит действие до конца дня (FR-49): компьютер не ответил за 10 с, строка уже в
     * списке ждущих; reply и problem тогда нет.
     */
    private class CmdOutcome(
        val reply: Proto.CmdReply? = null,
        val problem: Problem? = null,
        val repair: Boolean = false,
        val queued: SavedAction? = null,
        val online: Boolean? = null,
    )

    /** Компьютер на связи, хотя ответа за 10 с нет: по ответу сервера 1.8, у старшего — по phone/status (FB-57). */
    private fun onlineAfter(out: CmdOutcome): Boolean = out.online ?: pcOnline

    /** Действие ещё не выполнено: «не в сети» пишем, только когда компьютер правда не в сети. */
    private fun queuedText(out: CmdOutcome): String = str(if (onlineAfter(out)) R.string.act_queued_online else R.string.act_queued)

    /** Итог придёт с отчётом: минуту опрашиваем сервер раз в 3 с, а не раз в 15. */
    private fun watchResult() {
        fastUntilMs = System.currentTimeMillis() + FAST_WINDOW_MS
        if (pollJob?.isActive == true) {
            stopPolling()
            startPolling()
        } else {
            refreshNow()
        }
    }

    /**
     * Отправка в фоновом потоке; состояние экрана меняет вызывающий в главном. op — какую команду шлём:
     * от него зависит текст отказа (Problem.fromCmd). Номер seq записан до отправки и не возвращается.
     * canHold (снят в главном потоке) и действие из раздела 5ж — команда уходит ждущей: exp — полночь телефона,
     * id — новый; label, child и progKey — для строки списка ждущих (подпись, ребёнок, ключ программы).
     * Ждущее без ответа сервера (обрыв, таймаут чтения) могло уже лечь на сервер: повтор того же действия до
     * срока уходит теми же байтами data с тем же exp и id (HoldRetry, PL-83), компьютер выполнит его один раз.
     */
    private fun sendCommand(op: String, label: String, child: Long, progKey: String, canHold: Boolean, build: CmdBuild): CmdOutcome {
        fun fail(p: Problem, repair: Boolean = false) = CmdOutcome(problem = p, repair = repair)
        val pr = peer ?: return fail(Problem.NOT_PAIRED)
        val key = PhoneKey.load() ?: return fail(Problem.NOT_PAIRED, repair = true)
        val held = canHold && Proto.heldOp(op)
        return try {
            val now = System.currentTimeMillis()
            val sent: HoldRetry.Sent?
            val data: ByteArray
            if (held) {
                // Ключ повтора — data без seq, ts, exp и id: тот же op, аргументы, ребёнок и привязка.
                val same = String(build(pr, 0, 0, null), Charsets.UTF_8)
                val s = prefs.holdRetry.take(same, now) {
                    val seq = prefs.nextSeq()
                    val h = Proto.newHold(now, ZoneId.systemDefault(), rnd)
                    HoldRetry.Sent(h, build(pr, seq, now, h), now)
                }
                sent = s
                data = s.data
            } else {
                sent = null
                data = build(pr, prefs.nextSeq(), now, null)
            }
            val signed = Crypto.seal(key, data)
            val client = RelayClient(prefs.url)
            val body = Proto.signedToJson(signed)
            val m = if (sent == null) {
                client.send(prefs.phoneToken, Proto.KIND_CMD, body)
            } else {
                when (val res = client.sendHeld(prefs.phoneToken, Proto.KIND_CMD, body, sent.hold.exp)) {
                    is SendResult.Queued -> {
                        // Сервер держит действие: повтор того же — уже новое действие с новым id.
                        prefs.holdRetry.answered()
                        val a = SavedAction(
                            sent.hold.id, res.holdId, child, op.ifEmpty { Proto.OP_EXTRA }, label, sent.sentAtMs, sent.hold.exp, progKey,
                            phase = if (res.handed == true) ActPhase.HANDED else ActPhase.WAITING,
                        )
                        prefs.acts.add(a)
                        return CmdOutcome(queued = a, online = res.online)
                    }
                    is SendResult.Reply -> res.msg
                }
            }
            if (m.kind != Proto.KIND_CMDR) throw ProtoException("ожидался cmdr")
            val reply = Proto.openCmdReply(pr, Proto.signedFromJson(m.body), data, prefs.lastReportTs)
            if (sent != null) prefs.holdRetry.answered()
            reply.report?.let { prefs.saveReportTs(it.ts) }
            reply.promos?.let { prefs.savePromos(Proto.promosJson(it), if (reply.ts > 0) reply.ts else System.currentTimeMillis()) }
            if (reply.ok) {
                CmdOutcome(reply)
            } else {
                reply.lastSeq?.let { prefs.raiseSeq(it) }
                CmdOutcome(reply, Problem.fromCmd(reply.error, op))
            }
        } catch (e: RelayException) {
            // Ждущее без ответа сервера: «если уже дошло, дважды не выполнится» — повтор уйдёт с тем же id.
            fail(if (held) Problem.fromRelayHeld(e.code) else Problem.fromRelay(e.code), repair = e.code == RelayClient.UNAUTHORIZED)
        } catch (e: ProtoException) {
            fail(Problem.BAD_REPLY)
        } catch (e: Exception) {
            fail(Problem.KEY)
        }
    }

    // ---------- ждущие действия (FR-49, протокол 5ж) ----------

    /** Отчёт из ответа на команду: today остаётся из отдельного отчёта, итоги ждущих действий — в список. */
    private fun takeReport(r: Proto.Report) {
        report = Proto.keepToday(r, report)
        applyActs(r.acts)
    }

    /**
     * Итоги действий из проверенного отчёта. Коды и правила в acts не едут (5ж): после итога promo* телефон
     * сам запрашивает список, после итога rulesSet открытого экрана правил без правок — правила.
     */
    private fun applyActs(list: List<Proto.ActStatus>) {
        val now = System.currentTimeMillis()
        val fresh = prefs.acts.apply(list, now)
        prefs.acts.prune(now, ZoneId.systemDefault())
        acts = prefs.acts.all()
        if (fresh.isEmpty()) return
        if (fresh.any { it.op in PROMO_ACT_OPS }) viewModelScope.launch { loadPromos() }
        val st = rules
        if (st != null && fresh.any { it.op == Proto.OP_RULES_SET && it.child == st.child } && !RulesModel.dirty(st)) {
            rulesFresh = false
            viewModelScope.launch { loadRules() }
        }
    }

    /** «Отменить» у ждущего: сервер убирает его, если компьютер ещё не забрал (phone/cancel). */
    fun cancelAct(id: String) {
        val a = acts.firstOrNull { it.id == id } ?: return
        if (a.holdId.isEmpty() || a.phase != ActPhase.WAITING || cancelBusy != null || peer == null) return
        cancelBusy = id
        actProblem = null
        val token = prefs.phoneToken
        val url = prefs.url
        viewModelScope.launch {
            val r = withContext(Dispatchers.IO) { runCatching { RelayClient(url).cancel(token, a.holdId) } }
            cancelBusy = null
            r.onSuccess { res ->
                prefs.acts.cancelAnswer(id, res == CancelResult.CANCELED, System.currentTimeMillis())
                acts = prefs.acts.all()
            }.onFailure { e ->
                val code = (e as? RelayException)?.code ?: RelayClient.BAD_RESPONSE
                actProblem = Problem.fromRelay(code)
                if (code == RelayClient.UNAUTHORIZED) needRepair = true
            }
        }
    }

    /** «Убрать» у не выполненного. */
    fun closeAct(id: String) {
        prefs.acts.close(id)
        acts = prefs.acts.all()
    }

    private fun str(id: Int, vararg args: Any): String = getApplication<Application>().getString(id, *args)

    // ---------- сообщение ребёнку (протокол, раздел 5а) ----------

    fun chooseShowSec(sec: Int) {
        prefs.notes.showSec = sec
        noteShowSec = prefs.notes.showSec
    }

    fun chooseSound(n: Int) {
        prefs.notes.sound = knownSound(n)
        noteSound = knownSound(prefs.notes.sound)
    }

    /** Выбран стикер ("" — «Без стикера»); незнакомый номер не выбирается. */
    fun chooseSticker(id: String) {
        if (noteBusy) return
        noteSticker = if (id in noteStickers) id else ""
    }

    private fun knownSound(n: Int): Int = when {
        n == Proto.NO_SOUND || n in noteSounds -> n
        else -> noteSounds.firstOrNull() ?: Proto.NO_SOUND
    }

    /** Открыт новый экран сообщения: прежняя ошибка не показывается, стикер — «Без стикера». */
    fun startNote() {
        if (noteBusy) return
        noteError = null
        noteSticker = ""
    }

    /** Текст поменялся: прежняя ошибка отправки не показывается. */
    fun clearNoteError() {
        if (!noteBusy) noteError = null
    }

    /** Отправить сообщение; onSent вызывается, когда компьютер его принял (экран закрывается). */
    fun sendNote(childId: Long, raw: String, onSent: () -> Unit) {
        if (isBusy || peer == null) return
        val text = Proto.cleanNote(raw)
        Proto.noteProblem(text)?.let {
            noteError = it
            return
        }
        val showSec = noteShowSec
        val sticker = noteSticker
        val sound = noteSound
        noteBusy = true
        noteError = null
        viewModelScope.launch {
            val out = withContext(Dispatchers.IO) { sendNoteNow(childId, text, showSec, sticker, sound) }
            noteBusy = false
            if (out.repair) needRepair = true
            if (out.saved != null) {
                // Сервер держит сообщение до конца дня (раздел 3): это не ошибка, на карточке — «ждёт».
                if (out.queued) note = CmdNote(childId, true, getApplication<Application>().getString(R.string.note_queued), null)
                notes = prefs.notes.all()
                recentStickers = prefs.recentStickers
                fastUntilMs = System.currentTimeMillis() + FAST_WINDOW_MS
                onSent()
                if (pollJob?.isActive == true) {
                    stopPolling()
                    startPolling() // сразу опрос, дальше раз в 3 с
                } else {
                    refresh()
                }
            } else {
                noteError = out.problem
            }
        }
    }

    private class NoteOutcome(
        val saved: SavedNote? = null,
        val problem: Problem? = null,
        val repair: Boolean = false,
        val queued: Boolean = false,
    )

    private fun sendNoteNow(childId: Long, text: String, showSec: Int, sticker: String, sound: Int): NoteOutcome {
        fun fail(p: Problem, repair: Boolean = false) = NoteOutcome(problem = p, repair = repair)
        val pr = peer ?: return fail(Problem.NOT_PAIRED)
        val key = PhoneKey.load() ?: return fail(Problem.NOT_PAIRED, repair = true)
        return try {
            val seq = prefs.nextSeq() // записан до отправки: общий счёт с командами
            // Повтор после обрыва без ответа — тот же id: компьютер не покажет сообщение дважды.
            val id = noteRetry.idFor(childId, text, showSec, sticker, sound) { Proto.newNoteId(rnd) }
            val now = System.currentTimeMillis()
            // Сообщение ждёт до конца дня по часам телефона (D-120): exp в подписи и holdUntilMs серверу — одно число.
            val exp = Format.endOfDay(now, ZoneId.systemDefault())
            val data = Proto.noteData(pr.pcId, pr.phoneId, seq, now, childId, id, text, showSec, sticker, sound, exp = exp)
            val signed = Crypto.seal(key, data)
            fun accepted(queued: Boolean): NoteOutcome {
                val n = SavedNote(id, childId, text, showSec, now, expMs = exp)
                prefs.notes.add(n)
                // R-15: стикер попадает в «7 последних» только после принятой отправки.
                if (sticker.isNotEmpty()) prefs.pushRecentSticker(sticker)
                return NoteOutcome(saved = n, queued = queued)
            }
            // Сервер до 1.6 не знает holdUntilMs и отвечает 504, как раньше: «Сообщение не отправлено» (раздел 8).
            val m = when (val res = RelayClient(prefs.url).sendHeld(prefs.phoneToken, Proto.KIND_NOTE, Proto.signedToJson(signed), exp)) {
                is SendResult.Queued -> {
                    // Сервер принял и держит: повтор того же текста — уже новое сообщение.
                    noteRetry.answered()
                    return accepted(queued = true)
                }
                is SendResult.Reply -> res.msg
            }
            if (m.kind != Proto.KIND_NOTER) throw ProtoException("ожидался noter")
            val reply = Proto.openNoteReply(pr, Proto.signedFromJson(m.body), data)
            noteRetry.answered()
            if (reply.ok) {
                accepted(queued = false)
            } else {
                reply.lastSeq?.let { prefs.raiseSeq(it) }
                fail(Problem.fromNote(reply.error))
            }
        } catch (e: RelayException) {
            fail(Problem.fromRelayNote(e.code), repair = e.code == RelayClient.UNAUTHORIZED)
        } catch (e: ProtoException) {
            fail(Problem.BAD_REPLY)
        } catch (e: Exception) {
            fail(Problem.KEY)
        }
    }

    /** Отметки сообщений только из проверенного отчёта. */
    private fun applyNoteStates(rep: Proto.Report) {
        if (prefs.notes.apply(rep.notes)) notes = prefs.notes.all()
    }

    /**
     * «Отключить телефон»: забыть ключ и привязку только на телефоне. Компьютер отвязывает родитель
     * («Отвязать» в блоке «Телефон»): об этом говорит текст подтверждения (unpair_text).
     */
    fun unpair() {
        stopPolling()
        forgetAll()
        connectError = null
        screen = Screen.CONNECT
    }

    private fun forgetAll() {
        PhoneKey.forget()
        prefs.forget()
        peer = null
        report = null
        link = null
        note = null
        mainError = null
        needRepair = false
        busyChild = null
        notes = emptyList()
        noteBusy = false
        noteError = null
        noteRetry.answered() // новая привязка — неотвеченное прежнее не повторяется
        fastUntilMs = 0
        features = emptySet()
        url = prefs.url
        resetScreens()
    }

    /** Новая привязка или отключение: вкладки, кэш промокодов и последние стикеры — с нуля. */
    private fun resetScreens() {
        tab = Tab.KIDS
        sub = null
        expandedChild = null
        promos = Proto.parsePromos(prefs.promosRaw)
        promosTs = prefs.promosTs
        promoBusy = null
        promoNote = null
        genCodes = emptyList()
        decideBusy = null
        decideNote = null
        rules = null
        rulesBusy = false
        rulesNote = null
        rulesFresh = false
        rulesLoader = RulesModel.Loader()
        recentStickers = prefs.recentStickers
        acts = prefs.acts.all()
        cancelBusy = null
        actProblem = null
    }

    private fun loadPeer(): Proto.Peer? = try {
        Proto.Peer(prefs.pcId, prefs.phoneId, Crypto.parsePublicB64(prefs.pcPub))
    } catch (e: ProtoException) {
        null
    }

    /** Последний отчёт, сохранённый на телефоне: проверяется подписью заново. */
    private fun loadSavedReport() {
        val pr = peer ?: return
        val raw = prefs.lastReport
        if (raw.isEmpty()) return
        report = try {
            Proto.openReport(pr, Proto.signedFromJson(org.json.JSONObject(raw)), 0)
        } catch (e: Exception) {
            null
        }
    }

    override fun onCleared() {
        stopPolling()
    }
}
