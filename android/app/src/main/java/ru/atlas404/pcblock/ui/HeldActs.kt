package ru.atlas404.pcblock.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.delay
import ru.atlas404.pcblock.R
import ru.atlas404.pcblock.proto.ActMark
import ru.atlas404.pcblock.proto.Problem
import ru.atlas404.pcblock.store.ActionBook
import ru.atlas404.pcblock.store.ActView
import ru.atlas404.pcblock.store.SavedAction
import java.time.ZoneId

/**
 * Часы экрана для отметок ждущих действий: «Отменено» гаснет через секунду, «Выполнено» — через минуту,
 * в полночь — «компьютер не включали». Тикает раз в секунду, пока есть что показывать.
 */
@Composable
fun rememberActViews(acts: List<SavedAction>, pcOnline: Boolean, filter: (SavedAction) -> Boolean): List<ActView> {
    var now by remember { mutableLongStateOf(System.currentTimeMillis()) }
    val mine = acts.filter(filter)
    LaunchedEffect(mine.isNotEmpty()) {
        while (mine.isNotEmpty()) {
            now = System.currentTimeMillis()
            delay(1000)
        }
    }
    val zone = ZoneId.systemDefault()
    return mine.mapNotNull { ActionBook.view(it, now, zone, pcOnline) }
}

/**
 * Список ждущих действий (FR-49, UX-сценарии 1–2): заголовок «Ждёт компьютера» (есть ждущие) или «Действия с
 * телефона», строки «+15 мин · 21:20» с отметкой и «Отменить» или «Убрать». Пусто — ничего не рисуется.
 */
@Composable
fun HeldActsList(
    views: List<ActView>,
    cancelBusy: String?,
    problem: Problem?,
    lastSeenMs: Long,
    onCancel: (String) -> Unit,
    onClose: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    if (views.isEmpty()) return
    val waiting = views.any { it.mark == ActMark.WAITING }
    Column(modifier = modifier.fillMaxWidth()) {
        Text(
            stringResource(if (waiting) R.string.act_block_waiting else R.string.act_block_title),
            fontSize = 15.sp,
            fontWeight = FontWeight.SemiBold,
            color = Tok.Ink,
            modifier = Modifier
                .padding(bottom = 4.dp)
                .semantics { heading() },
        )
        for (v in views) {
            HorizontalDivider(thickness = 1.dp, color = Tok.Line)
            HeldActRow(v, busy = cancelBusy == v.action.id, cancelLocked = cancelBusy != null, onCancel = onCancel, onClose = onClose)
        }
        if (problem != null) {
            Text(
                problemText(problem, lastSeenMs),
                fontSize = 14.sp,
                fontWeight = FontWeight.Medium,
                color = Tok.RemainRed,
                modifier = Modifier
                    .padding(top = 6.dp)
                    .semantics { liveRegion = LiveRegionMode.Polite },
            )
        }
    }
}

@Composable
private fun HeldActRow(v: ActView, busy: Boolean, cancelLocked: Boolean, onCancel: (String) -> Unit, onClose: (String) -> Unit) {
    val a = v.action
    val time = hmText(a.sentAtMs)
    val mark = actMarkText(v)
    val desc = stringResource(R.string.act_item_desc, a.label, time, mark)
    Row(
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        modifier = Modifier
            .fillMaxWidth()
            .heightIn(min = 48.dp)
            .padding(vertical = 6.dp),
    ) {
        Column(
            Modifier
                .weight(1f)
                .semantics(mergeDescendants = true) {
                    contentDescription = desc
                    liveRegion = LiveRegionMode.Polite // смена отметки зачитывается сама
                },
        ) {
            Text(stringResource(R.string.act_item, a.label, time), fontSize = 15.sp, fontWeight = FontWeight.SemiBold, color = Tok.Ink, style = NumStyle)
            Text(
                mark,
                fontSize = 13.sp,
                fontWeight = FontWeight.SemiBold,
                color = when (v.mark) {
                    ActMark.WAITING -> Tok.Waiting
                    ActMark.DONE -> Tok.PlusText
                    ActMark.FAILED, ActMark.UNKNOWN, ActMark.NOT_RUN -> Tok.RemainRed
                    ActMark.SENDING, ActMark.CANCELED, ActMark.HANDED -> Tok.Muted
                },
            )
        }
        when {
            busy -> CircularProgressIndicator(modifier = Modifier.size(20.dp), strokeWidth = 2.dp, color = Tok.Accent)
            v.canCancel -> {
                val cancelDesc = stringResource(R.string.act_cancel_desc, a.label)
                TextButton(
                    onClick = { onCancel(a.id) },
                    enabled = !cancelLocked,
                    modifier = Modifier
                        .heightIn(min = 48.dp)
                        .semantics { contentDescription = cancelDesc },
                ) { Text(stringResource(R.string.act_cancel), fontSize = 15.sp, fontWeight = FontWeight.SemiBold) }
            }
            v.canClose -> IconButton(onClick = { onClose(a.id) }) {
                Icon(AppIcons.Close, contentDescription = stringResource(R.string.act_close_desc, a.label), tint = Tok.Muted)
            }
        }
    }
}
