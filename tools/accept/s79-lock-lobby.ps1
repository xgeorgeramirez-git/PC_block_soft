# S79. Экран блокировки и экран перерыва в стиле «Игровое лобби», очередь стикеров перерыва (ТЗ 8.0 п. 1, 8.2.3 п. 1…12,
# S79, NFR-5, NFR-10; D-133, D-134; фидбек-раунд 0.8.8, FB-53).
# Дано: у ребёнка лимит 5 мин и копилка 45 мин, часы ядра идут в 20 раз быстрее (как S43), начало — понедельник 15:00.
# Когда: время вышло. Тогда: экран «Время вышло» со стикером 048 (GuardState.lockSticker), кнопки как в S3 с копилкой:
#   askMore, spendBonus, promo, parentPassword, shutdown, logoff, switchUser (снимок s79-lock-time). «Пароль родителя»
#   открывает панель, под панелью остаются выходы shutdown, logoff, switchUser (8.2.3 п. 3, R-9); неверный пароль —
#   поле очищено, панель на месте, запись «Неверный пароль» (снимок s79-panel-error); верный — выбор «+15», «+30», «+60»,
#   «Открыть настройки», «Отмена» и выходы (снимок s79-panel-choices); «Отмена» — назад к кнопкам экрана.
#   «Ввести промокод», неверный код — стикер и надпись неудачи над панелью, выходы на месте (снимок s79-promo-fail);
#   «Отмена» — назад.
# Когда: родитель добавил 240 мин и поставил запретные часы пн 15:00 → вт 07:00. Тогда: экран «Запретные часы» со
#   стикером 104, «Можно снова: завтра в 07:00»; «Взять из копилки» видна, но недоступна: нажатие ничего не меняет,
#   копилка цела (как S8, S10). Пояснение «Из копилки можно взять с 07:00» страж в GuardState не отдаёт: его текст
#   выводится из той же строки «Можно снова: … 07:00» (bonusForbiddenHint), вид проверяет визуальная приёмка
#   (снимок s79-lock-forbidden).
# Когда: запретные часы сняты, «Отдых» (как S43): «Только игры», через 15 мин, за 1 мин, отдых 60 мин; ребёнок играет.
# Тогда: первый перерыв — стикер 112 (первый в наборе ipc.RestStickers, чистая база), в статусе службы restSticker тот
#   же (снимок s79-rest-1); рабочий набор стража на экране перерыва в журнале, личный ≤ 40 МБ (NFR-5, как S1).
#   Служба перезапущена посреди перерыва — экран перерыва снова, конец перерыва тот же, стикер тот же 112.
#   «Пароль родителя» → «Закончить перерыв» (как S43) → экран снят. Снова 15 мин игр — второй перерыв со стикером 041,
#   следующим по кругу (снимок s79-rest-2). В журнале родителя два перерыва, «Вы закончили перерыв», одна запись
#   «Неверный пароль»; записей об обходе нет.
# Часы при перезапуске службы: пауза часов ядра живёт только в памяти службы, а новая служба считает время от
# ClockStart и ClockRealStart (TestMode). Чтобы пауза до перезапуска не «догнала» часы разом (×20) и перерыв не
# кончился, перед перезапуском ClockStart := текущее время ядра, ClockRealStart := сейчас; за сам перезапуск часы
# уходят вперёд на его длину ×20 (до ~27 мин при 80 с), отдых 60 мин это покрывает, затем часы снова на паузе.
# «Сам отошёл» (selfRestMin) по правилу хранилища не меньше отдыха (CHECK self_rest_min >= rest_min): 60 мин.
# Ввод в поля стража и нажатия идут через TestGuard (настоящие сообщения окон, Ruling 5). Родительскую сессию
# закрываем до ожидания стража (Ruling 19, Use-Parent).
$ErrorActionPreference = "Stop"
. (Join-Path $PSScriptRoot "common.ps1")

$script:Speed = 20
$script:Message = "Пойди погуляй с собакой"
$script:Break = @{ enabled = $true; afterMin = 15; counts = "games"; warnMin = 1; restMin = 60; selfRestMin = 60; message = $script:Message }
# Тексты ядра (internal/core/rest.go RestPlateText, RestBreakText) и записи об обходе (как в S43).
$script:PlateText = "Через 1 минуту перерыв на 60 минут. Сохрани игру"
$script:BreakEvent = 'перерыв на отдых: 60 мин после 15 мин игр'
$script:EndedEvent = 'вы закончили перерыв'
$script:BypassPattern = 'обойти защиту|Защита программы была остановлена|закрыто не кнопкой окна|Значок PC Block у часов закрыли'
# Кнопки экрана «Время вышло» с копилкой (как S3, S10; порядок Tab, internal/guard/logic.go lockButtons).
$script:TimeButtons = "askMore,spendBonus,promo,parentPassword,shutdown,logoff,switchUser"
$script:RestButtons = "parentPassword,shutdown,logoff,switchUser"
$script:Exits = @("shutdown", "logoff", "switchUser")
$script:Bonus = 45
# Набор стикеров перерыва по кругу (internal/ipc/commands_0_8_8.go RestStickers).
$script:RestStickers = @("112", "041", "054", "046", "078", "019", "080")
$script:GuardMemLimitMb = 40

function Get-RealS([double]$CoreMin) { return $CoreMin * 60 / $script:Speed }

function Get-RestWarnings($State) { return @(List $State.warnings | Where-Object { [string]$_.text -eq $script:PlateText }) }

function Format-Lock($s) { return "$(Format-GuardState $s); стикер экрана='$($s.lockSticker)'" }

function Get-ButtonList($s) { return ((@(List $s.buttons)) -join ",") }

# Ждёт, пока экран блокировки нарисует стикер $Sticker (GuardState.lockSticker заполняет страж по своему окну).
function Wait-LockSticker([string]$Sticker, [string]$What, [double]$Seconds = 10) {
  $g = Wait-GuardState { param($s) $s.lockShown -and [string]$s.lockSticker -eq $Sticker } $Seconds "стикер $Sticker на экране: $What"
  Write-Log "Стикер экрана $Sticker ($What) через $([math]::Round($script:WaitElapsed, 1)) с: $(Format-Lock $g)"
  return $g
}

# Под открытой панелью остаются три выхода (8.2.3 п. 3, R-9), а кнопок середины экрана нет.
function Assert-ExitsUnderPanel($s, [string]$What) {
  foreach ($b in $script:Exits) {
    Assert-That (Test-HasButton $s $b) "Под панелью «$What» нет выхода '$b': $(Format-Lock $s)"
  }
  foreach ($b in @("askMore", "spendBonus", "promo")) {
    Assert-That (-not (Test-HasButton $s $b)) "Под панелью «$What» осталась кнопка середины '$b': $(Format-Lock $s)"
  }
}

# Ждёт возврат к кнопкам экрана «Время вышло» после «Отмена».
function Wait-TimeButtons([string]$What) {
  $g = Wait-GuardState { param($s) $s.lockShown -and (Get-ButtonList $s) -eq $script:TimeButtons } 8 "кнопки экрана «Время вышло» после $What"
  Assert-That (@(List $g.fields).Count -eq 0) "После $What на экране осталось поле: $(Format-Lock $g)"
  return $g
}

function Enter-GuardPromo([string]$Text) {
  Invoke-TestGuard "type" "promo" $Text
  [void](Wait-GuardState { param($s) (@(List $s.fields) | Where-Object { $_.id -eq "promo" -and $_.text -eq $Text }).Count -ge 1 } 8 "в поле промокода набран текст")
}

function Wait-RestPlate([int]$Before, [double]$Seconds, [string]$What) {
  $g = Wait-GuardState { param($s) (Get-RestWarnings $s).Count -gt $Before -and $s.plateKind -eq "rest" } $Seconds $What
  Write-Log "Плашка отдыха через $([math]::Round($script:WaitElapsed, 1)) с: $(Format-GuardState $g)"
  Assert-That ([string]$g.plate -eq $script:PlateText) "Текст плашки «$($g.plate)», ждали «$($script:PlateText)»"
  return $g
}

# Экран перерыва: статус службы, кнопки, сообщение, таймер и стикер $Sticker у стража и в статусе службы.
function Assert-RestScreen([double]$Seconds, [string]$Sticker, [string]$What) {
  [void](Wait-LockShown $Seconds "rest")
  $g = Wait-LockSticker $Sticker $What
  $st = Get-Status
  Write-Log "Экран перерыва ($What): таймер $($g.restTimer); статус: экран '$($st.lock)', «$($st.reason)», «$($st.until)», до конца $($st.restLeftS) с, конец $($st.restUntilMs), стикер службы '$($st.restSticker)'"
  Assert-That ($st.lock -eq "rest" -and $st.reason -eq "Перерыв на отдых") "Статус: экран '$($st.lock)', причина «$($st.reason)», ждали rest и «Перерыв на отдых»"
  Assert-That ([string]$st.until -match '^Можно снова в \d\d:\d\d$') "Строка «$($st.until)», ждали «Можно снова в ЧЧ:ММ»"
  Assert-That ([string]$st.restSticker -eq $Sticker) "Стикер перерыва в статусе службы '$($st.restSticker)', ждали '$Sticker' (тот же, что рисует страж)"
  Assert-That ((Get-ButtonList $g) -eq $script:RestButtons) "Кнопки экрана перерыва [$(Get-ButtonList $g)], ждали [$($script:RestButtons)]"
  Assert-That ([string]$g.restMessage -eq $script:Message) "Сообщение экрана «$($g.restMessage)», ждали «$($script:Message)»"
  Assert-That ([string]$g.restTimer -match '^\d\d:\d\d:\d\d$') "Таймер экрана перерыва «$($g.restTimer)», ждали ЧЧ:ММ:СС"
  return $st
}

# Перезапуск службы без потери часов ядра (см. шапку): ClockStart — текущее время ядра, ClockRealStart — сейчас.
function Restart-ServiceKeepClock {
  $inv = [Globalization.CultureInfo]::InvariantCulture
  $core = Get-CoreNowMs
  $at = [DateTimeOffset]::FromUnixTimeMilliseconds($core).UtcDateTime.ToString("yyyy-MM-ddTHH:mm:ssZ", $inv)
  $real = [DateTime]::UtcNow.ToString("yyyy-MM-ddTHH:mm:ssZ", $inv)
  Set-ItemProperty -Path $script:TestKey -Name ClockStart -Value $at
  Set-ItemProperty -Path $script:TestKey -Name ClockRealStart -Value $real
  Restart-PcbService
  $after = Get-CoreNowMs
  Write-Log ("Часы ядра: до перезапуска {0} UTC, после {1} UTC (вперёд на {2:N1} мин за время перезапуска)" -f $at, [DateTimeOffset]::FromUnixTimeMilliseconds($after).UtcDateTime.ToString("yyyy-MM-ddTHH:mm:ss", $inv), (($after - $core) / 60000))
}

Invoke-Scenario "S79" "Экран блокировки и перерыва в стиле лобби: стикеры 048, 104, очередь стикеров перерыва" {
  Initialize-Scenario $script:Speed

  Step "Тестовые программы game.exe («Игра») и notes.exe («Прочее»); лимит дня 5 мин, копилка 45 мин" {
    Test-InputSim
    $script:GamePath = New-TestApp "game"
    $script:NotesPath = New-TestApp "notes"
    $progs = @(@{ path = $script:GamePath; category = "games" }, @{ path = $script:NotesPath; category = "other" })
    Start-Child 5 $true -1 $progs
    Wait-ProgramsReady
    Use-Parent {
      $script:ChildId = Get-ChildId
      $r = Send-Parent "GrantBonus" @{ childId = $script:ChildId; minutes = $script:Bonus; reason = "за помощь" }
      Assert-Reply $r "GrantBonus"
      Assert-That ($r.payload.balanceAfter -eq $script:Bonus) "Баланс копилки $($r.payload.balanceAfter), ждали $($script:Bonus)"
      Assert-Reply (Send-Parent "SetDiag" @{ verbose = $true }) "Подробные логи службы"
    }
  }

  Step "Время вышло: экран со стикером 048, кнопки как в S3 с копилкой, снимок" {
    Resume-Clock
    [void](Wait-LockShown ((Get-RealS 5) + 30) "timeUp")
    Suspend-Clock
    $g = Wait-LockSticker "048" "время вышло"
    Assert-That ((Get-ButtonList $g) -eq $script:TimeButtons) "Кнопки экрана «Время вышло» [$(Get-ButtonList $g)], ждали [$($script:TimeButtons)]"
    Assert-That (@(List $g.exits).Count -eq 0) "До нажатий уже запрошены выходы: $(Format-Lock $g)"
    $st = Get-Status
    Write-Log "Статус: экран '$($st.lock)', «$($st.reason)», «$($st.until)», «$($st.used)», копилка $($st.bonusBalance)"
    Assert-That ($st.lock -eq "timeUp" -and $st.remainingS -eq 0) "Статус: экран '$($st.lock)', остаток $($st.remainingS) с, ждали timeUp и 0"
    Start-Sleep -Milliseconds 800 # поток окон дорисовал экран
    Save-Screen "s79-lock-time"
  }

  Step "«Пароль родителя»: панель с полем, под ней выходы; неверный пароль — поле очищено, панель на месте, снимок" {
    Invoke-GuardClick "parentPassword"
    $g = Wait-GuardState { param($s) (@(List $s.fields) | Where-Object { $_.id -eq "password" }).Count -ge 1 } 8 "панель пароля с полем"
    Assert-That (Test-HasButton $g "submit") "На панели пароля нет «Продолжить»: $(Format-Lock $g)"
    Assert-That (Test-HasButton $g "cancel") "На панели пароля нет «Отмена»: $(Format-Lock $g)"
    Assert-ExitsUnderPanel $g "Пароль родителя"
    Enter-GuardPassword "Неверный-1"
    Invoke-GuardClick "submit"
    # Страж очищает поле, когда служба ответила на проверку (как S4): это конец попытки.
    $g = Wait-GuardState { param($s) (@(List $s.fields) | Where-Object { $_.id -eq "password" -and $_.text -eq "" }).Count -ge 1 } 10 "ответ службы на неверный пароль (поле очищено)"
    Assert-That ((Test-HasButton $g "submit") -and -not (Test-HasButton $g "add15")) "После неверного пароля не панель пароля: $(Format-Lock $g)"
    Assert-ExitsUnderPanel $g "Пароль родителя, ошибка"
    Start-Sleep -Milliseconds 800
    Save-Screen "s79-panel-error"
  }

  Step "Верный пароль: выбор «+15», «+30», «+60», «Открыть настройки», «Отмена», выходы; снимок; «Отмена»" {
    Enter-GuardPassword $script:ParentPassword
    Invoke-GuardClick "submit"
    $g = Wait-GuardState { param($s) Test-HasButton $s "add15" } 8 "после верного пароля выбор действий"
    foreach ($b in @("add30", "add60", "openSettings", "cancel")) {
      Assert-That (Test-HasButton $g $b) "На панели выбора нет кнопки '$b': $(Format-Lock $g)"
    }
    Assert-That (-not (Test-HasButton $g "clearBlock") -and -not (Test-HasButton $g "endBreak")) "На выборе «Время вышло» лишние кнопки: $(Format-Lock $g)"
    Assert-ExitsUnderPanel $g "Что сделать?"
    Start-Sleep -Milliseconds 800
    Save-Screen "s79-panel-choices"
    Invoke-GuardClick "cancel"
    [void](Wait-TimeButtons "«Отмена» на выборе")
    $st = Get-Status
    Assert-That ($st.lock -eq "timeUp" -and $st.remainingS -eq 0) "После «Отмена» на выборе: экран '$($st.lock)', остаток $($st.remainingS) с, ждали timeUp и 0"
  }

  Step "«Ввести промокод»: неверный код — стикер и надпись неудачи, выходы на месте, снимок; «Отмена»" {
    Invoke-GuardClick "promo"
    $g = Wait-GuardState { param($s) (@(List $s.fields) | Where-Object { $_.id -eq "promo" }).Count -ge 1 } 8 "панель промокода открыта"
    Assert-That ((Test-HasButton $g "submitPromo") -and (Test-HasButton $g "cancel")) "На панели промокода нет «Применить» или «Отмена»: $(Format-Lock $g)"
    Assert-ExitsUnderPanel $g "Промокод"
    Enter-GuardPromo "NOPE77"
    Invoke-GuardClick "submitPromo"
    $g = Wait-PromoBad
    Save-Screen "s79-promo-fail" # в момент показа неудачи (B-69), как S36, S52
    Write-Log "Неудача промокода: стикер $($g.promoSticker), «$($g.promoText)»; $(Format-Lock $g)"
    Assert-ExitsUnderPanel $g "Промокод, неудача"
    $st = Get-Status
    Assert-That ($st.lock -eq "timeUp" -and $st.limitS -eq 300) "После неверного кода: экран '$($st.lock)', лимит $($st.limitS) с, ждали timeUp и 300"
    Invoke-GuardClick "cancel"
    [void](Wait-TimeButtons "«Отмена» на промокоде")
  }

  Step "Запретные часы: родитель +240 мин и пн 15:00 → вт 07:00; экран со стикером 104, «Можно снова: завтра в 07:00», снимок" {
    Use-Parent {
      Assert-Reply (Send-Parent "AddExtra" @{ childId = $script:ChildId; minutes = 240 }) "AddExtra +240"
      $iv = @(@{ weekday = 1; startMin = 900; endMin = 420 })
      Assert-Reply (Send-Parent "SaveSchedule" @{ childId = $script:ChildId; intervals = $iv }) "SaveSchedule пн 15:00 → вт 07:00"
    }
    [void](Wait-LockShown 20 "forbidden")
    $g = Wait-LockSticker "104" "запретные часы"
    $st = Get-Status
    Write-Log "Статус: экран '$($st.lock)', «$($st.reason)», «$($st.until)», «$($st.used)», копилка $($st.bonusBalance)"
    Assert-That ($st.lock -eq "forbidden" -and $st.reason -eq "Запретные часы") "Статус: экран '$($st.lock)', причина «$($st.reason)», ждали forbidden и «Запретные часы»"
    # Пояснение у недоступной копилки — «Из копилки можно взять с 07:00» из этой строки (bonusForbiddenHint).
    Assert-That ($st.until -eq "Можно снова: завтра в 07:00") "Строка «$($st.until)», ждали «Можно снова: завтра в 07:00»"
    Assert-That ((Get-ButtonList $g) -eq $script:TimeButtons) "Кнопки экрана запретных часов [$(Get-ButtonList $g)], ждали [$($script:TimeButtons)] (копилка видна, но недоступна)"
    Start-Sleep -Milliseconds 800
    Save-Screen "s79-lock-forbidden"
  }

  Step "«Взять из копилки» в запретные часы недоступна: нажатие ничего не меняет, копилка цела" {
    Invoke-GuardClick "spendBonus"
    Start-Sleep -Seconds 2
    $g = Get-GuardState
    Assert-That ($g.lockShown -and $g.lockKind -eq "forbidden" -and [string]$g.lockSticker -eq "104") "После нажатия «Взять из копилки» экран изменился: $(Format-Lock $g)"
    Use-Parent {
      $rb = Send-Parent "GetBonus" @{ childId = $script:ChildId }
      Assert-Reply $rb "GetBonus"
      Assert-That ($rb.payload.balance -eq $script:Bonus) "Баланс копилки $($rb.payload.balance), ждали $($script:Bonus) (трата в запретные часы не прошла)"
    }
  }

  Step "«Отдых» (как S43, отдых 60 мин), запретные часы сняты: экран снят" {
    Use-Parent {
      Assert-Reply (Send-Parent "SaveSchedule" @{ childId = $script:ChildId; intervals = @() }) "SaveSchedule без запретных часов"
      Assert-Reply (Send-Parent "SaveLimits" @{ childId = $script:ChildId; limits = @(); break = $script:Break }) "SaveLimits «Отдых»"
      $r = Send-Parent "GetChildRules" @{ childId = $script:ChildId }
      Assert-Reply $r "GetChildRules"
      $b = $r.payload.break
      $got = "$($b.enabled)/$($b.afterMin)/$($b.counts)/$($b.warnMin)/$($b.restMin)/$($b.selfRestMin)/$($b.message)"
      Assert-That ($got -eq "True/15/games/1/60/60/$($script:Message)") "Сохранённый «Отдых» $got, ждали True/15/games/1/60/60/$($script:Message)"
    }
    [void](Wait-LockHidden 10)
    $st = Get-Status
    Assert-That ($st.lock -eq "none" -and $st.remainingS -gt 3600) "Без запретных часов: экран '$($st.lock)', остаток $($st.remainingS) с, ждали none и больше часа"
  }

  Step "Первый перерыв после 15 мин игр: стикер 112 у стража и в статусе службы, снимок" {
    $script:Notes = Start-TestApp $script:NotesPath
    $script:Game = Start-TestApp $script:GamePath
    Start-Sleep -Seconds 2
    Set-TestForeground $script:Game
    Resume-Clock
    [void](Wait-RestPlate 0 ((Get-RealS 15) + 30) "плашка «ПОРА ОТДОХНУТЬ» после 15 мин игр")
    $st = Assert-RestScreen 20 $script:RestStickers[0] "первый перерыв"
    Suspend-Clock
    $script:Until1 = [int64](Get-Status).restUntilMs
    Assert-That ($script:Until1 -gt 0) "Конец первого перерыва $($script:Until1), ждали больше 0"
    Start-Sleep -Milliseconds 800
    Save-Screen "s79-rest-1"
  }

  Step "Память стража на экране перерыва: личный рабочий набор ≤ 40 МБ (NFR-5)" {
    $gp = [int](@(Get-SessionProcs "--guard") | Select-Object -First 1).ProcessId
    Assert-That ($gp -gt 0) "Стража в сеансе нет: $(@(Get-SessionProcs '--guard').Count) процессов"
    $sw = [Diagnostics.Stopwatch]::StartNew()
    while ($true) {
      $m = Get-MemoryInfo $gp
      Write-Log ("Память стража на экране перерыва ({0:N0} с): рабочий набор {1} МБ, личный {2} МБ, личные байты {3} МБ; предел личного {4} МБ" -f $sw.Elapsed.TotalSeconds, $m.Ws, $m.Private, $m.Bytes, $script:GuardMemLimitMb)
      if ($m.Private -le $script:GuardMemLimitMb -or $sw.Elapsed.TotalSeconds -gt 20) { break }
      Start-Sleep -Seconds 5
    }
    Assert-That ($m.Private -le $script:GuardMemLimitMb) "Личный рабочий набор стража на экране перерыва $($m.Private) МБ (рабочий набор $($m.Ws) МБ), предел $($script:GuardMemLimitMb) МБ (NFR-5)"
    $g = Get-GuardState
    Assert-That ($g.lockShown -and $g.lockKind -eq "rest") "За замер памяти экран перерыва пропал: $(Format-Lock $g)"
  }

  Step "Служба перезапущена посреди перерыва: экран перерыва снова, конец тот же, стикер тот же 112" {
    Restart-ServiceKeepClock
    $st = Assert-RestScreen 60 $script:RestStickers[0] "после перезапуска службы"
    Assert-That ([int64]$st.restUntilMs -eq $script:Until1) "Конец перерыва после перезапуска $($st.restUntilMs), был $($script:Until1)"
    Assert-That ([int]$st.restLeftS -gt 0) "После перезапуска до конца перерыва $($st.restLeftS) с, ждали больше 0"
  }

  Step "«Пароль родителя» на экране перерыва → «Закончить перерыв»: экран снят" {
    Invoke-GuardClick "parentPassword"
    $g = Wait-GuardState { param($s) (@(List $s.fields) | Where-Object { $_.id -eq "password" }).Count -ge 1 } 8 "панель пароля на экране перерыва"
    foreach ($b in $script:Exits) { Assert-That (Test-HasButton $g $b) "Под панелью пароля перерыва нет выхода '$b': $(Format-Lock $g)" }
    Enter-GuardPassword $script:ParentPassword
    Invoke-GuardClick "submit"
    $g = Wait-GuardState { param($s) Test-HasButton $s "endBreak" } 8 "после пароля кнопка «Закончить перерыв»"
    Assert-That (-not (Test-HasButton $g "add15")) "На экране перерыва после пароля «+15»: $(Format-Lock $g)"
    Assert-That ((Test-HasButton $g "openSettings") -and (Test-HasButton $g "cancel")) "На выборе перерыва нет «Открыть настройки» или «Отмена»: $(Format-Lock $g)"
    foreach ($b in $script:Exits) { Assert-That (Test-HasButton $g $b) "Под выбором перерыва нет выхода '$b': $(Format-Lock $g)" }
    Invoke-GuardClick "endBreak"
    [void](Wait-LockHidden 10)
    $st = Get-Status
    Write-Log "После «Закончить перерыв»: экран '$($st.lock)', конец $($st.restUntilMs)"
    Assert-That ($st.lock -eq "none" -and [int64]$st.restUntilMs -eq 0) "После «Закончить перерыв» экран '$($st.lock)', конец $($st.restUntilMs), ждали none и 0"
  }

  Step "Второй перерыв после 15 мин игр: следующий стикер 041, снимок" {
    Set-TestForeground $script:Game
    $before = (Get-RestWarnings (Get-GuardState)).Count
    Resume-Clock
    [void](Wait-RestPlate $before ((Get-RealS 15) + 30) "вторая плашка «ПОРА ОТДОХНУТЬ»")
    $st = Assert-RestScreen 20 $script:RestStickers[1] "второй перерыв"
    Suspend-Clock
    Assert-That ([int64]$st.restUntilMs -ne $script:Until1) "У второго перерыва тот же конец $($st.restUntilMs), что у первого"
    Start-Sleep -Milliseconds 800
    Save-Screen "s79-rest-2"
  }

  Step "Журнал родителя: два перерыва, «Вы закончили перерыв», один неверный пароль; записей об обходе нет" {
    Open-Parent
    Write-ServiceSessionLog "S79"
    Write-Log "Записи журнала: $(Format-Events)"
    $breaks = Find-Events $script:BreakEvent
    Assert-That ($breaks.Count -eq 2) "Записей «…$($script:BreakEvent)»: $($breaks.Count), ждали 2; журнал: $(Format-Events)"
    $ended = Find-Events $script:EndedEvent
    Assert-That ($ended.Count -eq 1) "Записей «…$($script:EndedEvent)»: $($ended.Count), ждали 1; журнал: $(Format-Events)"
    $wrong = Find-Events 'неверный пароль'
    Assert-That ($wrong.Count -eq 1) "Записей «Неверный пароль»: $($wrong.Count), ждали 1; журнал: $(Format-Events)"
    $found = Find-Events $script:BypassPattern
    Assert-That ($found.Count -eq 0) "В журнале есть записи об обходе: $(($found | ForEach-Object { $_.text }) -join ' | ')"
    Stop-TestApps
  }

  Write-Log "S79: стикеры экрана 048 и 104, панели с выходами, неудача промокода, копилка недоступна в запретные часы; перерыв 112 переживает перезапуск службы, следующий — 041; память стража в пределе; без записей об обходе"
}
