package ru.atlas404.pcblock.proto

/**
 * Подпись в одну строку при крупном системном шрифте (ТЗ 8.0 п. 10, D-116, FB-40): размер шрифта
 * уменьшается по ширине кнопки шагами 0,5 sp, не меньше 10 sp; значок у подписи (монета «В копилку»)
 * убирается, если с ним подпись не помещается при 11 sp. Измерение (fits) даёт экран — TextMeasurer.
 */
object AutoSize {
    const val MIN_SP = 10f
    const val ICON_MIN_SP = 11f
    const val STEP = 0.5f

    /** Наибольший размер от maxSp вниз до minSp, при котором подпись помещается; не поместилась — minSp. */
    fun pick(maxSp: Float, minSp: Float = MIN_SP, fits: (Float) -> Boolean): Float {
        var sp = maxSp
        while (sp > minSp) {
            if (fits(sp)) return sp
            sp -= STEP
        }
        return minSp
    }

    data class Choice(val sp: Float, val icon: Boolean)

    /** Со значком, если помещается при ICON_MIN_SP и крупнее; иначе без значка во всю ширину. */
    fun withIcon(maxSp: Float, fitsWithIcon: (Float) -> Boolean, fitsBare: (Float) -> Boolean): Choice {
        val sp = pick(maxSp, ICON_MIN_SP, fitsWithIcon)
        if (fitsWithIcon(sp)) return Choice(sp, true)
        return Choice(pick(maxSp, MIN_SP, fitsBare), false)
    }
}
