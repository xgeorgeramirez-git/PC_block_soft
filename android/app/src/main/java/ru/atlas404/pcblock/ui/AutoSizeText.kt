package ru.atlas404.pcblock.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import ru.atlas404.pcblock.proto.AutoSize

/**
 * Подпись в одну строку (ТЗ 8.0 п. 10, D-116): шрифт уменьшается по ширине места от size до 10 sp
 * (AutoSize.pick, измерение TextMeasurer с текущим системным масштабом шрифта), без переноса и без
 * многоточия. Место без предела по ширине — исходный размер. Размер пересчитывается и при смене
 * системного масштаба шрифта (fontScale в ключах remember). Не поместилась и при 10 sp — обрезается по
 * краю (Clip): так короче, чем перенос, ломающий высоту кнопок.
 */
@Composable
fun AutoSizeText(
    text: String,
    size: TextUnit,
    modifier: Modifier = Modifier,
    color: Color = Color.Unspecified,
    fontWeight: FontWeight = FontWeight.SemiBold,
    style: TextStyle = NumStyle,
    textAlign: TextAlign? = null,
    align: Alignment = Alignment.CenterStart,
) {
    val measurer = rememberTextMeasurer()
    val fontScale = LocalDensity.current.fontScale
    BoxWithConstraints(modifier, contentAlignment = align) {
        val maxW = constraints.maxWidth
        val bounded = constraints.hasBoundedWidth
        val sp = remember(text, maxW, size, fontWeight, style, fontScale, measurer) {
            if (!bounded) {
                size.value
            } else {
                AutoSize.pick(size.value) { s ->
                    measurer.measure(
                        AnnotatedString(text),
                        style = style.copy(fontSize = s.sp, fontWeight = fontWeight),
                        maxLines = 1,
                        softWrap = false,
                    ).size.width <= maxW
                }
            }
        }
        Text1(text, sp.sp, color, fontWeight, style, textAlign)
    }
}

/**
 * Подпись со значком слева (монета «В копилку», FB-40): значок остаётся, если подпись с ним помещается
 * при 11 sp и крупнее, иначе убирается и подпись занимает всю ширину (AutoSize.withIcon).
 */
@Composable
fun AutoSizeIconText(
    text: String,
    size: TextUnit,
    iconSize: Dp,
    gap: Dp,
    icon: @Composable () -> Unit,
    modifier: Modifier = Modifier,
    color: Color = Color.Unspecified,
    fontWeight: FontWeight = FontWeight.SemiBold,
    style: TextStyle = NumStyle,
) {
    val measurer = rememberTextMeasurer()
    val density = LocalDensity.current
    BoxWithConstraints(modifier, contentAlignment = Alignment.Center) {
        val maxW = constraints.maxWidth
        val bounded = constraints.hasBoundedWidth
        val extra = with(density) { (iconSize + gap).roundToPx() }
        val choice = remember(text, maxW, size, fontWeight, style, extra, density.fontScale, measurer) {
            if (!bounded) {
                AutoSize.Choice(size.value, true)
            } else {
                fun width(s: Float) = measurer.measure(
                    AnnotatedString(text),
                    style = style.copy(fontSize = s.sp, fontWeight = fontWeight),
                    maxLines = 1,
                    softWrap = false,
                ).size.width
                AutoSize.withIcon(size.value, fitsWithIcon = { width(it) + extra <= maxW }, fitsBare = { width(it) <= maxW })
            }
        }
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.Center) {
            if (choice.icon) {
                icon()
                Spacer(Modifier.width(gap))
            }
            Text1(text, choice.sp.sp, color, fontWeight, style, TextAlign.Center)
        }
    }
}

@Composable
private fun Text1(text: String, size: TextUnit, color: Color, fontWeight: FontWeight, style: TextStyle, textAlign: TextAlign?) {
    androidx.compose.material3.Text(
        text,
        fontSize = size,
        fontWeight = fontWeight,
        color = color,
        style = style,
        textAlign = textAlign,
        maxLines = 1,
        softWrap = false,
        overflow = TextOverflow.Clip,
    )
}

/** Отступ значка и подписи кнопки карточки. */
val IconGap: Dp = 4.dp
