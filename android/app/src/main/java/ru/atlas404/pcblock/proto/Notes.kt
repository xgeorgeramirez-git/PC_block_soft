package ru.atlas404.pcblock.proto

/**
 * Отметка у сообщения на телефоне (протокол, раздел 5а). resName — строка в strings.xml
 * (тест сверяет), экран переводит её в R.string в ui/Texts.kt.
 */
enum class NoteMark(val resName: String) {
    /** Компьютер принял, ребёнок ещё не видел (queued или отчёта ещё нет). */
    SENT("note_mark_sent"),

    /** Отметки от компьютера ещё нет, и он не на связи (FB-29, D-102): «Ждёт: компьютер не в сети». */
    WAITING_OFFLINE("note_mark_waiting_offline"),

    /** Плашка на экране ребёнка (shown). */
    DELIVERED("note_mark_delivered"),

    /** Нажал «Понял» (read при показе до «Понял»). */
    READ("note_mark_read"),

    /** Время показа вышло (read при показе на время). */
    SHOWN("note_mark_shown"),

    /** Погасло (expired): день закончился, а ребёнок не увидел; у сообщения без срока — 10 минут. */
    NOT_DELIVERED("note_mark_expired"),
    ;

    companion object {
        /**
         * pcOnline — компьютер на связи (Format.Link.Online). Отметки нет и компьютер не на связи —
         * WAITING_OFFLINE; как только на связи — «Отправлено» или отметка компьютера.
         * По умолчанию true: прежние вызовы показывают «Отправлено», как до 0.8.4.
         * expMs > 0 (сообщение 0.8.5, раздел 5а): часы телефона nowMs позже срока, а показа и прочтения
         * не было — «Не доставлено» (компьютер не включили до полуночи или компьютер до 0.8.5 отклонил
         * ждущее сообщение, и его id в отчёте так и не появился).
         */
        fun of(
            state: Proto.NoteState?,
            showSec: Int,
            pcOnline: Boolean = true,
            nowMs: Long = 0,
            expMs: Long = 0,
        ): NoteMark {
            val seen = state == Proto.NoteState.SHOWN || state == Proto.NoteState.READ
            if (expMs > 0 && nowMs > expMs && !seen) return NOT_DELIVERED
            return byState(state, showSec, pcOnline)
        }

        private fun byState(state: Proto.NoteState?, showSec: Int, pcOnline: Boolean): NoteMark = when (state) {
            null -> if (pcOnline) SENT else WAITING_OFFLINE
            Proto.NoteState.QUEUED -> SENT
            Proto.NoteState.SHOWN -> DELIVERED
            Proto.NoteState.READ -> if (showSec > 0) SHOWN else READ
            Proto.NoteState.EXPIRED -> NOT_DELIVERED
        }
    }
}
