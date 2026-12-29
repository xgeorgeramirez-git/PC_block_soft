package ru.atlas404.pcblock.proto

/**
 * Отметка у ждущего действия на телефоне (FR-49, протокол 5ж). resName — строка в strings.xml
 * (тест сверяет), экран переводит её в R.string в ui/Texts.kt.
 */
enum class ActMark(val resName: String) {
    /** Сервер держит действие, компьютер его ещё не забрал: «Ждёт: компьютер не в сети», есть «Отменить». */
    WAITING("act_mark_waiting"),

    /** Компьютер на связи, но ответить за 10 с не успел (FB-57): «Передаём на компьютер…», отмена ещё возможна. */
    SENDING("act_mark_sending"),

    /** Отмена опоздала: компьютер уже забрал действие, итог придёт в отчёте («Уже у компьютера»). */
    HANDED("act_mark_handed"),

    /** Отменено до того, как компьютер забрал (видно секунду). */
    CANCELED("act_mark_canceled"),

    /** «Выполнено: <сообщение компьютера>» (видно минуту). */
    DONE("act_mark_done"),

    /** «Не выполнено: <причина>» (ActReason или сообщение компьютера). */
    FAILED("act_mark_failed"),

    /** Компьютер выключился посреди выполнения, итог не сохранился. */
    UNKNOWN("act_mark_unknown"),

    /** Полночь по часам телефона прошла, итога нет: «Не выполнено: компьютер не включали». */
    NOT_RUN("act_mark_not_run"),
}

/** Причина «Не выполнено: …» по коду отказа компьютера (FR-49, протокол 5ж). Строки — со строчной буквы. */
enum class ActReason(val resName: String) {
    CHANGED("act_why_changed"),
    DECIDED("act_why_decided"),
    PROMO_GONE("act_why_promo_gone"),
    PROMO_EXISTS("act_why_promo_exists"),
    PROMO_GEN("act_why_promo_gen"),
    NO_CHILD("act_why_no_child"),
    NOT_RUN("act_why_not_run"),
    OTHER("act_why_other"),
    ;

    companion object {
        /**
         * Причина по коду: changed, not_found (у решения и удаления кода — своя), promo_exists, promo_gen,
         * no_child, expired (компьютер получил действие после срока — его не включали до полуночи).
         * null — своей причины нет: показывается сообщение компьютера (invalid: «Не больше 24 ч»),
         * а без сообщения — OTHER.
         */
        fun of(error: String, op: String, message: String): ActReason? = when (error) {
            "changed" -> CHANGED
            "not_found" -> when (op) {
                Proto.OP_DECIDE -> DECIDED
                Proto.OP_PROMO_DELETE -> PROMO_GONE
                else -> OTHER
            }
            "promo_exists" -> PROMO_EXISTS
            "promo_gen" -> PROMO_GEN
            "no_child" -> NO_CHILD
            "expired" -> NOT_RUN
            else -> if (message.isNotBlank()) null else OTHER
        }

        /** «Не больше 24 ч» → «не больше 24 ч» для «Не выполнено: …»; коды заглавными («SUMMER …») не трогаются. */
        fun lowerFirst(s: String): String =
            if (s.length >= 2 && s[0].isUpperCase() && s[1].isLowerCase()) s[0].lowercaseChar() + s.substring(1) else s
    }
}
