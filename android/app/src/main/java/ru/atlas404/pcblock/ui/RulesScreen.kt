package ru.atlas404.pcblock.ui

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.listSaver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringArrayResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.error
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import ru.atlas404.pcblock.R
import ru.atlas404.pcblock.proto.Format
import ru.atlas404.pcblock.proto.RulesModel

/** Правка промежутка: index −1 — новый. */
private data class IvEdit(val weekday: Int, val index: Int, val start: String, val end: String)

/** Открытый диалог промежутка переживает поворот экрана (поля диалога — свои rememberSaveable). */
private val IvEditSaver = listSaver<IvEdit?, Any>(
    save = { e -> if (e == null) emptyList() else listOf(e.weekday, e.index, e.start, e.end) },
    restore = { l -> if (l.size == 4) IvEdit(l[0] as Int, l[1] as Int, l[2] as String, l[3] as String) else null },
)

/**
 * «Правила Миши» (FR-48, UX-сценарии 4 и 5): вкладки «Лимиты» и «Запретные часы» — те же правила и тексты,
 * что вкладки ребёнка в окне родителя; «данные на HH:MM»; есть изменения — внизу «Сохранить» и
 * «Отменить изменения»; уход с несохранённым — «Сохранить изменения?». Логика — proto/RulesModel.kt.
 */
@Composable
fun RulesScreen(vm: AppViewModel, childId: Long) {
    val st = vm.rules?.takeIf { it.child == childId }
    val child = vm.report?.children?.firstOrNull { it.id == childId }
    val name = Format.genitive(child?.name.orEmpty())
    var tab by rememberSaveable { mutableStateOf(0) }
    var askLeave by rememberSaveable { mutableStateOf(false) }
    var ivEdit by rememberSaveable(stateSaver = IvEditSaver) { mutableStateOf<IvEdit?>(null) }
    val online = vm.pcOnline
    val busy = vm.isBusy
    // Компьютер вернулся на связь или закончилась другая команда — загрузка правил, если их ещё нет.
    LaunchedEffect(online, busy) { vm.rulesTick() }
    val hint = RulesModel.loadHint(vm.rulesFresh, st?.changed == true, online, busy)
    val dirty = st != null && RulesModel.dirty(st)
    val editable = vm.rulesEditable
    val canSave = editable && st != null && RulesModel.request(st) != null
    val days = stringArrayResource(R.array.weekdays_full).toList()
    val short = stringArrayResource(R.array.weekdays_short).toList()

    fun back() {
        if (dirty && !vm.rulesBusy) askLeave = true else if (!vm.rulesBusy) vm.closeSub()
    }
    BackHandler { back() }

    Column(Modifier.fillMaxSize()) {
        SubTopBar(stringResource(R.string.rules_title, name), onBack = { back() }, backEnabled = !vm.rulesBusy)
        Column(
            verticalArrangement = Arrangement.spacedBy(12.dp),
            modifier = Modifier
                .weight(1f)
                .fillMaxWidth()
                .verticalScroll(rememberScrollState())
                .padding(start = 16.dp, end = 16.dp, top = 4.dp, bottom = 16.dp),
        ) {
            // ---------- состояние ----------
            when {
                st?.base != null -> MutedText(stringResource(R.string.data_at, clockText(st.asOfMs)), size = 14)
                hint == RulesModel.LoadHint.LOADING -> MutedText(stringResource(R.string.rules_loading), size = 14)
                hint != RulesModel.LoadHint.RETRY -> MutedText(stringResource(R.string.rules_none_yet), size = 14)
            }
            if (!vm.pcOnline) OfflineHint(vm.lastSeenMs)
            if (hint == RulesModel.LoadHint.RETRY) {
                AppCard(gap = 10.dp) {
                    Text(
                        stringResource(if (st?.base != null) R.string.rules_not_loaded_ro else R.string.rules_not_loaded),
                        fontSize = 15.sp,
                        fontWeight = FontWeight.Medium,
                        color = Tok.Ink,
                    )
                    MainButton(stringResource(R.string.rules_reload), onClick = { vm.loadRules() }, enabled = !busy)
                }
            }
            if (st?.changed == true) {
                AppCard(gap = 10.dp) {
                    Text(stringResource(R.string.err_rules_changed), fontSize = 15.sp, fontWeight = FontWeight.Medium, color = Tok.RemainRed)
                    MainButton(stringResource(R.string.rules_reload), onClick = { vm.reloadRules() }, enabled = !vm.rulesBusy)
                }
            }
            val note = vm.rulesNote
            StatusLine(
                busyText = if (vm.rulesBusy) stringResource(R.string.cmd_sending) else null,
                okText = note?.takeIf { it.ok && it.message.isNotEmpty() }?.message,
                problem = note?.problem?.takeIf { st?.changed != true },
                lastSeenMs = vm.lastSeenMs,
            )
            if (st?.base == null) return@Column

            // ---------- вкладки ----------
            Row(
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                modifier = Modifier
                    .fillMaxWidth()
                    .selectableGroup(),
            ) {
                RulesTab(stringResource(R.string.rules_tab_limits), tab == 0, { tab = 0 }, Modifier.weight(1f))
                RulesTab(stringResource(R.string.rules_tab_forbid), tab == 1, { tab = 1 }, Modifier.weight(1f))
            }
            if (tab == 0) {
                LimitsTab(st, editable, days, onEdit = vm::editRules)
            } else {
                ForbidTab(st, editable, days, short, onEdit = vm::editRules, onOpen = { ivEdit = it })
            }
        }
        // ---------- сохранить ----------
        if (dirty) {
            Column(
                verticalArrangement = Arrangement.spacedBy(8.dp),
                modifier = Modifier
                    .fillMaxWidth()
                    .background(Tok.Ground)
                    .padding(horizontal = 16.dp, vertical = 10.dp),
            ) {
                MainButton(stringResource(R.string.rules_save), onClick = { vm.saveRules() }, enabled = canSave)
                if (!canSave) MutedText(saveBlockedText(vm, st), size = 14)
                PlainButton(stringResource(R.string.rules_reset), onClick = { vm.editRules(RulesModel::reset) }, enabled = editable)
            }
        }
    }

    if (askLeave) {
        AlertDialog(
            onDismissRequest = { askLeave = false },
            title = { Text(stringResource(R.string.rules_leave_title)) },
            text = { if (!canSave) Text(saveBlockedText(vm, st)) },
            confirmButton = {
                Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                    TextButton(
                        onClick = {
                            askLeave = false
                            vm.closeSub()
                        },
                        modifier = Modifier.heightIn(min = 48.dp),
                    ) { Text(stringResource(R.string.rules_leave_discard)) }
                    if (canSave) {
                        TextButton(
                            onClick = {
                                askLeave = false
                                vm.saveRules(onSaved = { vm.closeSub(Sub.Rules(childId)) })
                            },
                            modifier = Modifier.heightIn(min = 48.dp),
                        ) { Text(stringResource(R.string.rules_save)) }
                    }
                }
            },
            dismissButton = {
                TextButton(onClick = { askLeave = false }, modifier = Modifier.heightIn(min = 48.dp)) {
                    Text(stringResource(R.string.cancel))
                }
            },
        )
    }
    ivEdit?.let { e ->
        IntervalDialog(
            edit = e,
            dayName = days.getOrElse(e.weekday - 1) { "" },
            onDismiss = { ivEdit = null },
            onDone = { start, end ->
                ivEdit = null
                vm.editRules { s ->
                    if (e.index < 0) RulesModel.addInterval(s, e.weekday, start, end) else RulesModel.replaceInterval(s, e.weekday, e.index, start, end)
                }
            },
        )
    }
}

/** Почему «Сохранить» недоступна (ТЗ 8.0 п. 5). */
@Composable
private fun saveBlockedText(vm: AppViewModel, st: RulesModel.State?): String = when {
    !vm.pcOnline && !vm.canHold -> stringResource(R.string.rules_save_offline)
    st?.changed == true -> stringResource(R.string.err_rules_changed)
    st != null && RulesModel.errors(st).isNotEmpty() -> stringResource(R.string.rules_save_fix)
    else -> stringResource(R.string.rules_loading)
}

/** Вкладка экрана: выбранная — синяя рамка и фон акцента. */
@Composable
private fun RulesTab(text: String, selected: Boolean, onClick: () -> Unit, modifier: Modifier = Modifier) {
    Row(
        horizontalArrangement = Arrangement.Center,
        verticalAlignment = Alignment.CenterVertically,
        modifier = modifier
            .heightIn(min = 48.dp)
            .clip(Tok.ButtonShape)
            .background(if (selected) Tok.AccentSoft else Tok.Surface)
            .border(1.dp, if (selected) Tok.Accent else Tok.Line, Tok.ButtonShape)
            .selectable(selected = selected, role = Role.Tab, onClick = onClick)
            .padding(horizontal = 8.dp),
    ) {
        AutoSizeText(text, 15.sp, color = if (selected) Tok.Accent else Tok.Ink, textAlign = TextAlign.Center, align = Alignment.Center)
    }
}

// ---------- «Лимиты» ----------

@Composable
private fun LimitsTab(st: RulesModel.State, editable: Boolean, days: List<String>, onEdit: ((RulesModel.State) -> RulesModel.State) -> Unit) {
    val errors = RulesModel.errors(st)
    PlainButton(stringResource(R.string.rules_copy_monday), onClick = { onEdit(RulesModel::copyMonday) }, enabled = editable)
    PlainButton(stringResource(R.string.rules_copy_saturday), onClick = { onEdit(RulesModel::copySaturday) }, enabled = editable)
    val cols = listOf(
        RulesModel.Col.TOTAL to stringResource(R.string.rules_col_total),
        RulesModel.Col.GAMES to stringResource(R.string.rules_col_games),
        RulesModel.Col.VIDEO to stringResource(R.string.rules_col_video),
    )
    for (d in st.days) {
        val dayName = days.getOrElse(d.weekday - 1) { d.weekday.toString() }
        AppCard(gap = 8.dp) {
            Text(dayName, fontSize = 17.sp, fontWeight = FontWeight.Bold, color = Tok.Ink, modifier = Modifier.semantics { heading() })
            for ((col, label) in cols) {
                val f = RulesModel.field(col, d.weekday)
                val pc = st.pc?.takeIf { it.field == f && it.interval == null }?.message
                val err = errors[f]?.let { stringResource(errRes(it)) } ?: pc
                LimitCell(
                    dayName = dayName,
                    label = label,
                    cell = d.cell(col),
                    error = err,
                    enabled = editable,
                    onHours = { h -> onEdit { RulesModel.setCell(it, d.weekday, col, RulesModel.maskHours(h), d.cell(col).m) } },
                    onMinutes = { m -> onEdit { RulesModel.setCell(it, d.weekday, col, d.cell(col).h, RulesModel.maskMinutes(m)) } },
                    onUnlimited = { on -> onEdit { RulesModel.setUnlimited(it, d.weekday, col, on) } },
                )
            }
        }
    }
    // Ошибка компьютера без поля дня («limits» — не все семь дней) — над кнопками.
    st.pc?.takeIf { it.interval == null && it.field == "limits" }?.let {
        Text(it.message, fontSize = 14.sp, fontWeight = FontWeight.Medium, color = Tok.RemainRed)
    }
}

/** Строка столбца дня: подпись и «Без лимита» (переключатель), ниже часы и минуты, ошибка у поля. */
@Composable
private fun LimitCell(
    dayName: String,
    label: String,
    cell: RulesModel.Cell,
    error: String?,
    enabled: Boolean,
    onHours: (String) -> Unit,
    onMinutes: (String) -> Unit,
    onUnlimited: (Boolean) -> Unit,
) {
    val unlimitedText = stringResource(R.string.rules_unlimited)
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        HorizontalDivider(thickness = 1.dp, color = Tok.Line)
        Row(
            verticalAlignment = Alignment.CenterVertically,
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(min = 48.dp)
                .toggleable(value = cell.unlimited, enabled = enabled, role = Role.Switch, onValueChange = onUnlimited)
                .semantics { contentDescription = "$dayName, $label, $unlimitedText" },
        ) {
            Text(label, fontSize = 15.sp, fontWeight = FontWeight.SemiBold, color = Tok.Ink, modifier = Modifier.weight(1f))
            Text(unlimitedText, fontSize = 13.sp, color = Tok.Muted)
            Spacer(Modifier.width(8.dp))
            Switch(checked = cell.unlimited, onCheckedChange = null, enabled = enabled)
        }
        if (!cell.unlimited) {
            val hLabel = stringResource(R.string.rules_hours)
            val mLabel = stringResource(R.string.rules_minutes)
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                NumField(cell.h, hLabel, "$dayName, $label, $hLabel", error, enabled, onHours, Modifier.weight(1f))
                NumField(cell.m, mLabel, "$dayName, $label, $mLabel", error, enabled, onMinutes, Modifier.weight(1f))
            }
        }
        if (error != null && !cell.unlimited) Text(error, fontSize = 13.sp, fontWeight = FontWeight.Medium, color = Tok.RemainRed)
    }
}

@Composable
private fun NumField(
    value: String,
    label: String,
    desc: String,
    errorText: String?,
    enabled: Boolean,
    onChange: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    OutlinedTextField(
        value = value,
        onValueChange = onChange,
        label = { Text(label) },
        singleLine = true,
        enabled = enabled,
        isError = errorText != null,
        textStyle = NumStyle.copy(fontSize = 18.sp, fontWeight = FontWeight.SemiBold, color = Tok.Ink),
        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
        shape = Tok.ButtonShape,
        modifier = modifier
            .heightIn(min = 56.dp)
            .semantics {
                contentDescription = desc
                if (errorText != null) error(errorText)
            },
    )
}

// ---------- «Запретные часы» ----------

@Composable
private fun ForbidTab(
    st: RulesModel.State,
    editable: Boolean,
    days: List<String>,
    short: List<String>,
    onEdit: ((RulesModel.State) -> RulesModel.State) -> Unit,
    onOpen: (IvEdit) -> Unit,
) {
    for (wd in 1..7) {
        val dayName = days.getOrElse(wd - 1) { wd.toString() }
        val list = RulesModel.dayIntervals(st, wd)
        AppCard(gap = 6.dp) {
            Text(dayName, fontSize = 17.sp, fontWeight = FontWeight.Bold, color = Tok.Ink, modifier = Modifier.semantics { heading() })
            if (list.isEmpty()) MutedText(stringResource(R.string.rules_none), size = 14)
            list.forEachIndexed { i, iv ->
                val from = RulesModel.clockText(iv.startMin)
                val to = RulesModel.clockText(iv.endMin)
                val pc = st.pc?.takeIf { it.interval == iv }?.message
                IntervalRow(
                    text = stringResource(R.string.rules_interval, from, to),
                    sub = if (RulesModel.crossesMidnight(iv)) stringResource(R.string.rules_until_morning, short.getOrElse(RulesModel.nextDay(wd) - 1) { "" }) else null,
                    error = pc,
                    editDesc = stringResource(R.string.rules_iv_edit_desc, dayName, from, to),
                    deleteDesc = stringResource(R.string.rules_iv_delete_desc, dayName, from, to),
                    enabled = editable,
                    onEditClick = { onOpen(IvEdit(wd, i, from, to)) },
                    onDelete = { onEdit { RulesModel.removeInterval(it, wd, i) } },
                )
            }
            val canAdd = RulesModel.canAdd(st, wd)
            PlainButton(stringResource(R.string.rules_add), onClick = { onOpen(IvEdit(wd, -1, "", "")) }, enabled = editable && canAdd)
            if (!canAdd) MutedText(stringResource(R.string.rules_err_day_full), size = 14)
        }
    }
}

@Composable
private fun IntervalRow(
    text: String,
    sub: String?,
    error: String?,
    editDesc: String,
    deleteDesc: String,
    enabled: Boolean,
    onEditClick: () -> Unit,
    onDelete: () -> Unit,
) {
    Column {
        HorizontalDivider(thickness = 1.dp, color = Tok.Line)
        Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth()) {
            Column(
                Modifier
                    .weight(1f)
                    .heightIn(min = 52.dp)
                    .clickable(enabled = enabled, role = Role.Button, onClickLabel = editDesc, onClick = onEditClick)
                    .padding(vertical = 6.dp),
                verticalArrangement = Arrangement.Center,
            ) {
                Text(text, fontSize = 16.sp, fontWeight = FontWeight.SemiBold, color = Tok.Ink, style = NumStyle)
                if (sub != null) MutedText(sub)
                if (error != null) Text(error, fontSize = 13.sp, fontWeight = FontWeight.Medium, color = Tok.RemainRed)
            }
            IconButton(onClick = onDelete, enabled = enabled) {
                Icon(AppIcons.Trash, contentDescription = deleteDesc, tint = if (enabled) Tok.RemainRed else Tok.Muted, modifier = Modifier.size(22.dp))
            }
        }
    }
}

/** «Пятница: запретные часы»: поля «С» и «До» (маска 21:00), ошибки у поля теми же текстами, что окно. */
@Composable
private fun IntervalDialog(edit: IvEdit, dayName: String, onDismiss: () -> Unit, onDone: (Int, Int) -> Unit) {
    var start by rememberSaveable { mutableStateOf(edit.start) }
    var end by rememberSaveable { mutableStateOf(edit.end) }
    var tried by remember { mutableStateOf(false) }
    val check = RulesModel.checkInterval(start, end)
    val shown = check?.takeIf { tried }
    val errText = shown?.let { stringResource(errRes(it.err)) }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(R.string.rules_iv_title, dayName)) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                ClockField(start, stringResource(R.string.rules_iv_from), if (shown?.field == "start") errText else null) {
                    start = RulesModel.maskClock(it)
                    tried = false
                }
                ClockField(end, stringResource(R.string.rules_iv_to), if (shown?.field == "end") errText else null) {
                    end = RulesModel.maskClock(it)
                    tried = false
                }
            }
        },
        confirmButton = {
            TextButton(
                onClick = {
                    tried = true
                    if (check == null) {
                        val a = RulesModel.parseClock(start)
                        val b = RulesModel.parseClock(end)
                        if (a != null && b != null) onDone(a, b)
                    }
                },
                modifier = Modifier.heightIn(min = 48.dp),
            ) { Text(stringResource(R.string.rules_iv_done)) }
        },
        dismissButton = {
            TextButton(onClick = onDismiss, modifier = Modifier.heightIn(min = 48.dp)) { Text(stringResource(R.string.cancel)) }
        },
    )
}

@Composable
private fun ClockField(value: String, label: String, error: String?, onChange: (String) -> Unit) {
    OutlinedTextField(
        value = value,
        onValueChange = onChange,
        label = { Text(label) },
        singleLine = true,
        isError = error != null,
        supportingText = { if (error != null) Text(error) },
        textStyle = NumStyle.copy(fontSize = 18.sp, fontWeight = FontWeight.SemiBold),
        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
        modifier = Modifier.fillMaxWidth(),
    )
}

private fun errRes(e: RulesModel.Err): Int = when (e) {
    RulesModel.Err.OVER_DAY -> R.string.rules_err_over_day
    RulesModel.Err.NEGATIVE -> R.string.rules_err_negative
    RulesModel.Err.SAME -> R.string.rules_err_same
    RulesModel.Err.RANGE -> R.string.rules_err_range
    RulesModel.Err.DAY_FULL -> R.string.rules_err_day_full
}
