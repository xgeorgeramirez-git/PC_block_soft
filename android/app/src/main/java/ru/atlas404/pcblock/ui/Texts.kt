package ru.atlas404.pcblock.ui

import androidx.annotation.StringRes
import androidx.compose.runtime.Composable
import androidx.compose.ui.res.stringArrayResource
import androidx.compose.ui.res.stringResource
import ru.atlas404.pcblock.R
import ru.atlas404.pcblock.proto.ActMark
import ru.atlas404.pcblock.proto.ActReason
import ru.atlas404.pcblock.proto.Format
import ru.atlas404.pcblock.proto.NoteMark
import ru.atlas404.pcblock.proto.Presence
import ru.atlas404.pcblock.proto.Problem
import ru.atlas404.pcblock.store.ActView
import java.time.ZoneId

@StringRes
fun Problem.res(): Int = when (this) {
    Problem.BAD_ADDRESS -> R.string.err_bad_address
    Problem.CODE_FORMAT -> R.string.err_code_format
    Problem.BAD_CODE -> R.string.err_bad_code
    Problem.TOO_MANY -> R.string.err_too_many
    Problem.NETWORK -> R.string.err_network
    Problem.PC_OFFLINE -> R.string.err_pc_offline
    Problem.PC_OFFLINE_PAIR -> R.string.err_pc_offline_pair
    Problem.BUSY -> R.string.err_busy
    Problem.NOT_PAIRED -> R.string.err_not_paired
    Problem.STALE -> R.string.err_stale
    Problem.NO_CHILD -> R.string.err_no_child
    Problem.RANGE -> R.string.err_range
    Problem.PAIR_FAILED -> R.string.err_pair_failed
    Problem.PAIR_CANCELLED -> R.string.err_pair_cancelled
    Problem.BAD_REPLY -> R.string.err_bad_reply
    Problem.SERVER -> R.string.err_server
    Problem.KEY -> R.string.err_key
    Problem.NOTE_RANGE -> R.string.err_note_range
    Problem.NOTE_PC_OFFLINE -> R.string.err_note_pc_offline
    Problem.PROMO_EXISTS -> R.string.err_promo_exists
    Problem.PROMO_GEN -> R.string.err_promo_gen
    Problem.PROMO_GONE -> R.string.err_promo_gone
    Problem.DECIDED_ALREADY -> R.string.err_decided_already
    Problem.BANK_RANGE -> R.string.err_bank_range
    Problem.PROMO_CODE_EMPTY -> R.string.err_promo_code_empty
    Problem.PROMO_CODE_LEN -> R.string.err_promo_code_len
    Problem.PROMO_CODE_LATIN -> R.string.err_promo_code_latin
    Problem.PROMO_MINUTES -> R.string.err_promo_minutes
    Problem.PROMO_COUNT -> R.string.err_promo_count
    Problem.PROMO_LEN -> R.string.err_promo_len
    Problem.PROMO_RANGE -> R.string.err_promo_range
    Problem.DECIDE_RANGE -> R.string.err_decide_range
    Problem.RULES_CHANGED -> R.string.err_rules_changed
    Problem.RULES_INVALID -> R.string.err_rules_invalid
    Problem.PC_OLD_RULES -> R.string.err_pc_old_rules
    Problem.NOTE_EXPIRED -> R.string.err_note_expired
    Problem.HELD_UNKNOWN -> R.string.err_held_unknown
    Problem.HELD_EXPIRED -> R.string.err_held_expired
    Problem.HELD_LOST -> R.string.err_held_lost
}

/** «19:05» или «17.11 19:05» по местному времени телефона. */
@Composable
fun clockText(ms: Long): String =
    Format.clock(ms, System.currentTimeMillis(), ZoneId.systemDefault(), stringResource(R.string.time_other_day))

/** «25 ноября» по местному времени телефона (промокоды, «Ждут решения»). */
@Composable
fun dayText(ms: Long): String = Format.dayMonth(ms, ZoneId.systemDefault(), stringArrayResource(R.array.months_gen).toList())

/** «18:40» по местному времени телефона (всегда без даты). */
fun hmText(ms: Long): String = Format.clock(ms, ms, ZoneId.systemDefault(), "%1\$s %2\$s")

/** Текст ошибки; «компьютер не на связи» с временем, если оно известно. */
@Composable
fun problemText(p: Problem, lastSeenMs: Long): String =
    if (p == Problem.PC_OFFLINE && lastSeenMs > 0) {
        stringResource(R.string.err_pc_offline_since, clockText(lastSeenMs))
    } else if (p == Problem.NOTE_PC_OFFLINE && lastSeenMs > 0) {
        stringResource(R.string.err_note_pc_offline_since, clockText(lastSeenMs))
    } else {
        stringResource(p.res())
    }

/** «Компьютер на связи», «… не на связи с 18:10», «Компьютер выключен в 21:05», «Компьютер спит с 21:05». */
@Composable
fun pcStateText(state: Format.PcState): String = when (state) {
    Format.PcState.Checking -> stringResource(R.string.pc_checking)
    Format.PcState.Online -> stringResource(R.string.pc_online)
    is Format.PcState.Offline ->
        if (state.sinceMs > 0) stringResource(R.string.pc_offline_since, clockText(state.sinceMs)) else stringResource(R.string.pc_offline)
    is Format.PcState.Off -> stringResource(R.string.pc_power_off, clockText(state.atMs))
    is Format.PcState.Sleep -> stringResource(R.string.pc_power_sleep, clockText(state.atMs))
}

/** «За компьютером с 18:20» / «Не за компьютером с 21:05» / «Не за компьютером» / «Данные на 19:42» (Presence.of). */
@Composable
fun presenceText(p: Presence): String = when (p) {
    is Presence.AtSince -> stringResource(R.string.stats_at_pc_since, clockText(p.ms))
    is Presence.AwaySince -> stringResource(R.string.stats_away_since, clockText(p.ms))
    Presence.Away -> stringResource(R.string.stats_away)
    is Presence.DataAt -> stringResource(R.string.data_at, clockText(p.ms))
}

/** Отметка сообщения на телефоне. */
@StringRes
fun NoteMark.res(): Int = when (this) {
    NoteMark.SENT -> R.string.note_mark_sent
    NoteMark.WAITING_OFFLINE -> R.string.note_mark_waiting_offline
    NoteMark.DELIVERED -> R.string.note_mark_delivered
    NoteMark.READ -> R.string.note_mark_read
    NoteMark.SHOWN -> R.string.note_mark_shown
    NoteMark.NOT_DELIVERED -> R.string.note_mark_expired
}

/** Подпись выбора показа. */
@StringRes
fun showSecRes(sec: Int): Int = when (sec) {
    10 -> R.string.note_show_10
    30 -> R.string.note_show_30
    60 -> R.string.note_show_60
    else -> R.string.note_show_until
}

/** Лимит или копилка в целых минутах: «45 мин», «1 ч», «2 ч 30 мин» (ТЗ 8.0 п. 10, R-7). */
@Composable
fun limitText(minutes: Long): String =
    Format.limit(minutes, stringResource(R.string.dur_min), stringResource(R.string.dur_h), stringResource(R.string.dur_hm))

@Composable
fun durationText(seconds: Long): String =
    Format.duration(seconds, stringResource(R.string.dur_min), stringResource(R.string.dur_hm))

@StringRes
fun ActMark.res(): Int = when (this) {
    ActMark.WAITING -> R.string.act_mark_waiting
    ActMark.SENDING -> R.string.act_mark_sending
    ActMark.HANDED -> R.string.act_mark_handed
    ActMark.CANCELED -> R.string.act_mark_canceled
    ActMark.DONE -> R.string.act_mark_done
    ActMark.FAILED -> R.string.act_mark_failed
    ActMark.UNKNOWN -> R.string.act_mark_unknown
    ActMark.NOT_RUN -> R.string.act_mark_not_run
}

@StringRes
fun ActReason.res(): Int = when (this) {
    ActReason.CHANGED -> R.string.act_why_changed
    ActReason.DECIDED -> R.string.act_why_decided
    ActReason.PROMO_GONE -> R.string.act_why_promo_gone
    ActReason.PROMO_EXISTS -> R.string.act_why_promo_exists
    ActReason.PROMO_GEN -> R.string.act_why_promo_gen
    ActReason.NO_CHILD -> R.string.act_why_no_child
    ActReason.NOT_RUN -> R.string.act_why_not_run
    ActReason.OTHER -> R.string.act_why_other
}

/**
 * Отметка ждущего действия (FR-49): «Выполнено: Добавлено 15 минут», «Не выполнено: правила изменились на
 * компьютере», «Не выполнено: не больше 24 ч» (сообщение компьютера), остальные — как есть.
 */
@Composable
fun actMarkText(v: ActView): String = when (v.mark) {
    ActMark.DONE ->
        if (v.action.message.isBlank()) stringResource(R.string.act_mark_done_plain) else stringResource(R.string.act_mark_done, v.action.message)
    ActMark.FAILED -> stringResource(
        R.string.act_mark_failed,
        v.reason?.let { stringResource(it.res()) } ?: ActReason.lowerFirst(v.action.message),
    )
    else -> stringResource(v.mark.res())
}
