package ru.atlas404.pcblock.proto

/**
 * Разбор «Статистики за сегодня» для экрана (FR-43): блок «Во что играл» — всё с вкладкой game
 * (программы и сайты), дальше прочие программы и сайты; каждый список по убыванию времени.
 */
data class TodayView(val games: List<Proto.Item>, val programs: List<Proto.Item>, val sites: List<Proto.Item>) {
    companion object {
        const val GAME = "game"

        fun of(t: Proto.Today): TodayView {
            val byTime = compareByDescending<Proto.Item> { it.sec }.thenBy { it.name }
            return TodayView(
                games = (t.programs + t.sites).filter { it.cat == GAME }.sortedWith(byTime),
                programs = t.programs.filter { it.cat != GAME }.sortedWith(byTime),
                sites = t.sites.filter { it.cat != GAME }.sortedWith(byTime),
            )
        }
    }
}

/**
 * Строка присутствия карточки ребёнка и «Статистики за сегодня» (FR-43, D-125) — одна функция для обоих экранов.
 * Сидит — «За компьютером с <первый вход за день>» (sinceMs компьютера), не сидит — «Не за компьютером с <встал>»;
 * статистики нет — «Данные на <время отчёта>». Последний отчёт перед выключением или сном (power, D-119, FB-48):
 * сидевший встал в момент powerMs (нет — время отчёта), даже если компьютер до 0.8.7 прислал nowAt:true.
 */
sealed interface Presence {
    data class AtSince(val ms: Long) : Presence
    data class AwaySince(val ms: Long) : Presence
    data object Away : Presence
    data class DataAt(val ms: Long) : Presence

    companion object {
        fun of(child: Proto.Child, report: Proto.Report): Presence {
            val t = child.today ?: return DataAt(report.ts)
            if (report.power != null && t.nowAt) return AwaySince(if (report.powerMs > 0) report.powerMs else report.ts)
            return when {
                t.nowAt && t.sinceMs > 0 -> AtSince(t.sinceMs)
                !t.nowAt && t.sinceMs > 0 -> AwaySince(t.sinceMs)
                else -> Away
            }
        }
    }
}
