package ru.atlas404.pcblock.proto

/**
 * Строка игр и видео на карточке ребёнка (ТЗ 8.3.2 п. 3, D-121, Ruling R-7) — та же таблица, что
 * categoryLine окна родителя (frontend/src/lib/remain.ts) и Go-зеркало core: остаток считает компьютер
 * (gamesLeftSec/videoLeftSec), телефон только форматирует.
 */
object Category {
    /** Шаблоны strings.xml: used — «%1$s %2$s», over — «%1$s: время вышло», left — «%1$s: осталось %2$s из %3$s». */
    data class Tpl(val used: String, val over: String, val left: String, val min: String, val h: String, val hm: String)

    /** over — «время вышло» (красным). */
    data class Line(val text: String, val over: Boolean)

    /**
     * leftSec < 0 — отдельного лимита нет: «Игры 3 ч 13 мин» (сколько потрачено); 0 — «Игры: время вышло»;
     * иначе «Игры: осталось 20 мин из 1 ч» (лимит limSec — с доп. временем, в целых минутах).
     */
    fun line(label: String, usedSec: Long, limSec: Long, leftSec: Long, t: Tpl): Line = when {
        leftSec < 0 -> Line(String.format(java.util.Locale.ROOT, t.used, label, Format.duration(usedSec, t.min, t.hm)), false)
        leftSec == 0L -> Line(String.format(java.util.Locale.ROOT, t.over, label), true)
        else -> Line(
            String.format(
                java.util.Locale.ROOT,
                t.left,
                label,
                Format.duration(leftSec, t.min, t.hm),
                Format.limit(limSec / 60, t.min, t.h, t.hm),
            ),
            false,
        )
    }
}
