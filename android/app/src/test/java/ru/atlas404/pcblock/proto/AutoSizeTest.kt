package ru.atlas404.pcblock.proto

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * Подписи кнопок в одну строку при крупном шрифте (ТЗ 8.0 п. 10, D-116, FB-40): шрифт уменьшается
 * по ширине шагами 0,5 sp до 10 sp; значок у подписи убирается, если с ним не помещается при 11 sp.
 * Ширина текста в тесте — sp × 10 на знак (модель измерения TextMeasurer).
 */
class AutoSizeTest {
    private fun fits(text: String, width: Float, extra: Float = 0f): (Float) -> Boolean = { sp -> text.length * sp * 10f + extra <= width }

    /** Ловит: размер не уменьшается (подпись обрезана или в две строки) или уменьшается сверх нужного. */
    @Test
    fun picksLargestFittingSize() {
        assertEquals(15f, AutoSize.pick(15f, fits = fits("+15", 1000f)), 0f)
        // «В копилку» (9 знаков) в 1080 px: 12 sp — ровно.
        assertEquals(12f, AutoSize.pick(15f, fits = fits("В копилку", 1080f)), 0f)
        // 1079 px: 12 не помещается, следующий шаг 11,5.
        assertEquals(11.5f, AutoSize.pick(15f, fits = fits("В копилку", 1079f)), 0f)
        // Не помещается и при 10 sp — 10 sp (ниже не уменьшаем: читаемость).
        assertEquals(10f, AutoSize.pick(15f, fits = fits("Очень длинная подпись", 10f)), 0f)
    }

    /** Ловит (FB-40): монета остаётся и съедает место, хотя без неё подпись поместилась бы крупнее 11 sp. */
    @Test
    fun iconDroppedWhenItDoesNotFitAt11() {
        val label = "В копилку"
        // Широкая кнопка: монета и 13 sp помещаются.
        val wide = AutoSize.withIcon(13f, fitsWithIcon = fits(label, 2000f, extra = 200f), fitsBare = fits(label, 2000f))
        assertTrue(wide.icon)
        assertEquals(13f, wide.sp, 0f)
        // С монетой нужно 9×11×10 + 200 = 1190 > 1100, без монеты 990 ≤ 1100: монеты нет, 12 sp.
        val narrow = AutoSize.withIcon(13f, fitsWithIcon = fits(label, 1100f, extra = 200f), fitsBare = fits(label, 1100f))
        assertFalse(narrow.icon)
        assertEquals(12f, narrow.sp, 0f)
        // Ровно 11 sp с монетой — монета остаётся.
        val edge = AutoSize.withIcon(13f, fitsWithIcon = fits(label, 1190f, extra = 200f), fitsBare = fits(label, 1190f))
        assertTrue(edge.icon)
        assertEquals(11f, edge.sp, 0f)
    }
}
