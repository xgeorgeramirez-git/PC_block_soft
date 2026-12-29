# S80. Ребёнок переносит перерыв на отдых, родитель убирает и выключает его с телефона (ТЗ R27, FR-37, FR-42, FR-51,
# S80; D-135, D-136; раунд 0.8.9, FB-54, FB-55; протокол связи 1.8, раздел 5б).
# Часы ядра идут в 20 раз быстрее: 15 мин игр — 45 с настоящего времени, предупреждение 1 мин — 3 с, перенос 10 мин и
# отдых 10 мин — по 30 с. На нажатиях и снимках часы на паузе. «Не играл» короче порога «сам отошёл» (10 мин).
# Дано: перерывы включены (как S43), перенос разрешён на 10 мин, телефон привязан.
# Когда: плашка «ПОРА ОТДОХНУТЬ» с кнопкой «Перенести на 10 мин» → нажал. Тогда: плашка «Перерыв перенесён на 10
#   минут», начало в статусе на 10 мин позже, второй раз перенести нельзя; через 10 мин снова плашка — без кнопки — и
#   экран перерыва без кнопки (выходы и пароль на месте), отдых полные 10 мин.
# Когда: следующий цикл, перенос с экрана перерыва. Тогда: экран уходит, в отчёте телефону restAtMs. Когда: телефон —
#   «Убрать перерыв». Тогда: «Перерыв убран», плашка ребёнку, экран не приходит, счёт с нуля.
# Когда: телефон — выключить перерывы, включить снова. Тогда: меняется только переключатель, остальные настройки те же.
# Снимки: s80-plate, s80-moved, s80-plate-again, s80-rest-button, s80-canceled.
$ErrorActionPreference = "Stop"
. (Join-Path $PSScriptRoot "common.ps1")

$script:Speed = 20
$script:Break = @{ enabled = $true; afterMin = 15; counts = "games"; warnMin = 1; restMin = 10; selfRestMin = 10; message = ""; postponeOn = $true; postponeMin = 10 }
$script:PlateText = "Через 1 минуту перерыв на 10 минут. Сохрани игру"
$script:MovedText = "Перерыв перенесён на 10 минут"
$script:RestButtons = "parentPassword,shutdown,logoff,switchUser"
$script:BypassPattern = 'обойти защиту|Защита программы была остановлена|закрыто не кнопкой окна|Значок PC Block у часов закрыли'

function Get-RealS([double]$CoreMin) { return $CoreMin * 60 / $script:Speed }

function Get-RestWarnings($State) { return @(List $State.warnings | Where-Object { [string]$_.text -eq $script:PlateText }) }

# Ждёт новую плашку «ПОРА ОТДОХНУТЬ» и ставит часы на паузу: при ускорении 20 до перерыва 3 с.
function Wait-RestPlate([int]$Before, [double]$Seconds, [string]$What) {
  $g = Wait-GuardState { param($s) (Get-RestWarnings $s).Count -gt $Before -and $s.plateKind -eq "rest" } $Seconds $What
  Suspend-Clock
  Write-Log "Плашка отдыха через $([math]::Round($script:WaitElapsed, 1)) с: $(Format-GuardState $g)"
  return $g
}

function Wait-Plate([string]$Kind, [string]$Text) {
  $g = Wait-GuardState { param($s) $s.plateKind -eq $Kind -and [string]$s.plate -eq $Text } 8 "плашка «$Text»"
  Write-Log "Плашка $Kind через $([math]::Round($script:WaitElapsed, 1)) с: $(Format-GuardState $g)"
  return $g
}

Invoke-Scenario "S80" "Перенос перерыва ребёнком один раз за цикл; убрать и выключить перерыв с телефона" {
  Initialize-Scenario $script:Speed
  try {
    Step "Игра game.exe, лимит 4 ч, «Отдых» с переносом на 10 мин, телефон привязан" {
      Test-InputSim
      $script:GamePath = New-TestApp "game"
      Start-Child 240 $true -1 @(@{ path = $script:GamePath; category = "games" })
      Wait-ProgramsReady
      Use-Parent {
        $id = Get-ChildId
        Assert-Reply (Send-Parent "SaveLimits" @{ childId = $id; limits = @(); break = $script:Break }) "SaveLimits «Отдых» с переносом"
        $b = (Send-Parent "GetChildRules" @{ childId = $id }).payload.break
        Assert-That ($b.postponeOn -eq $true -and $b.postponeMin -eq 10) "Перенос сохранён как $($b.postponeOn)/$($b.postponeMin), ждали True/10"
        $bad = $script:Break.Clone(); $bad.postponeMin = 61
        Assert-That (-not (Send-Parent "SaveLimits" @{ childId = $id; limits = @(); break = $bad }).ok) "Перенос на 61 мин принят, а предел 60"
      }
      $script:ChildId = Connect-Phone "Pixel-S80"
    }

    Step "Плашка «ПОРА ОТДОХНУТЬ» с кнопкой «Перенести на 10 мин»" {
      $script:Game = Start-TestApp $script:GamePath
      Start-Sleep -Seconds 2
      Set-TestForeground $script:Game
      Resume-Clock
      $g = Wait-RestPlate 0 ((Get-RealS 15) + 30) "плашка «ПОРА ОТДОХНУТЬ» после 15 мин игр"
      Assert-That (Test-HasButton $g "postponePlate") "На плашке нет «Перенести на 10 мин»: $(Format-GuardState $g)"
      $st = Get-Status
      Assert-That ($st.postponeMin -eq 10 -and [int64]$st.restAtMs -gt 0) "Статус: перенос на $($st.postponeMin) мин, начало $($st.restAtMs)"
      $script:At = [int64]$st.restAtMs
      Start-Sleep -Milliseconds 800
      Save-Screen "s80-plate"
    }

    Step "Нажал: «Перерыв перенесён на 10 минут», начало на 10 мин позже, второй раз нельзя" {
      Invoke-GuardClick "postponePlate"
      [void](Wait-Plate "restMoved" $script:MovedText)
      Start-Sleep -Milliseconds 800
      Save-Screen "s80-moved"
      $st = Get-Status
      Assert-That ([int64]$st.restAtMs -eq $script:At + 600000) "Новое начало $($st.restAtMs), ждали $($script:At + 600000)"
      Assert-That ([int]$st.postponeMin -eq 0) "После переноса снова предлагается перенос на $($st.postponeMin) мин"
      $r = Send-Pcb "PostponeBreak"
      Assert-That (-not $r.ok) "Второй перенос в том же цикле принят"
      Assert-That ([int64](Get-Status).restAtMs -eq $script:At + 600000) "Второй перенос сдвинул начало"
    }

    Step "Перед новым началом плашка снова, уже без кнопки; экран перерыва без кнопки, отдых полный" {
      Set-TestForeground $script:Game
      Resume-Clock
      $g = Wait-RestPlate 1 ((Get-RealS 10) + 15) "вторая плашка перед перенесённым перерывом"
      Assert-That (-not (Test-HasButton $g "postponePlate")) "На второй плашке снова кнопка переноса: $(Format-GuardState $g)"
      Start-Sleep -Milliseconds 800
      Save-Screen "s80-plate-again"
      Resume-Clock
      $g = Wait-LockShown 15 "rest"
      Suspend-Clock
      $st = Get-Status
      Write-Log "Экран перерыва: $(Format-GuardState $g); до конца $($st.restLeftS) с"
      Assert-That ((@(List $g.buttons) -join ",") -eq $script:RestButtons) "Кнопки экрана [$((@(List $g.buttons)) -join ',')], ждали [$($script:RestButtons)]"
      Assert-Between ([int]$st.restLeftS) 480 600 "До конца отдыха, с (полные 10 мин минус опрос)"
      Resume-Clock
      [void](Wait-LockHidden ((Get-RealS 10) + 10))
    }

    Step "Следующий цикл: перенос с экрана перерыва, экран уходит, телефон видит начало" {
      Set-TestForeground $script:Game
      $g = Wait-LockShown ((Get-RealS 16) + 30) "rest"
      Suspend-Clock
      Assert-That (Test-HasButton $g "postpone") "На экране нового цикла нет «Перенести»: $(Format-GuardState $g)"
      foreach ($b in @("parentPassword", "shutdown", "logoff", "switchUser")) { Assert-That (Test-HasButton $g $b) "На экране с переносом нет '$b': $(Format-GuardState $g)" }
      Start-Sleep -Milliseconds 800
      Save-Screen "s80-rest-button"
      $since = [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds()
      Invoke-GuardClick "postpone"
      [void](Wait-LockHidden 5)
      $script:At = [int64](Get-Status).restAtMs
      Assert-That ($script:At -gt 0) "После переноса с экрана начала нет"
      Wait-Until { $script:Ch = Get-ReportChild $script:ChildId $since; $null -ne $script:Ch -and [int64]$script:Ch.restAtMs -gt 0 } 75 "отчёт телефону с началом перерыва" 1000
      Assert-That ([int64]$script:Ch.restAtMs -eq $script:At -and [string]$script:Ch.breaks -eq "on") "Отчёт: начало $($script:Ch.restAtMs), перерывы '$($script:Ch.breaks)'; у службы $($script:At)"
    }

    Step "Телефон: «Убрать перерыв» до начала — плашка ребёнку, экран не приходит, счёт с нуля" {
      $r = Invoke-Phone @("end-break", "-child", "$($script:ChildId)")
      Assert-That ($r.Code -eq 0 -and [string]$r.Result.message -eq "Перерыв убран") "Убрать перерыв: код $($r.Code), $($r.Result | ConvertTo-Json -Compress -Depth 6)"
      [void](Wait-Plate "restCanceled" "Перерыв убран")
      Start-Sleep -Milliseconds 800
      Save-Screen "s80-canceled"
      Assert-That ([int64](Get-Status).restAtMs -eq 0) "Начало перерыва осталось"
      $before = (Get-RestWarnings (Get-GuardState)).Count
      Set-TestForeground $script:Game
      Resume-Clock
      Start-Sleep -Seconds ([int](Get-RealS 12))
      Suspend-Clock
      $g = Get-GuardState
      Assert-That (-not $g.lockShown -and (Get-RestWarnings $g).Count -eq $before) "Через 12 мин после «Убрать перерыв» экран или плашка: $(Format-GuardState $g)"
    }

    Step "Телефон: перерывы выключены и снова включены, остальные настройки те же" {
      foreach ($on in @("false", "true")) {
        $r = Invoke-Phone @("break-set", "-child", "$($script:ChildId)", "-on", $on)
        $want = if ($on -eq "true") { "Перерывы на отдых включены" } else { "Перерывы на отдых выключены" }
        Assert-That ($r.Code -eq 0 -and [string]$r.Result.message -eq $want) "break-set $on`: код $($r.Code), $($r.Result | ConvertTo-Json -Compress -Depth 6)"
        Use-Parent {
          $b = (Send-Parent "GetChildRules" @{ childId = $script:ChildId }).payload.break
          $got = "$($b.enabled)/$($b.afterMin)/$($b.counts)/$($b.warnMin)/$($b.restMin)/$($b.selfRestMin)/$($b.postponeOn)/$($b.postponeMin)"
          $exp = "$($on -eq 'true')/15/games/1/10/10/True/10"
          Assert-That ($got -eq $exp) "Настройки после break-set $on`: $got, ждали $exp"
        }
      }
    }

    Step "Журнал: два переноса, «убран с телефона до начала», выключение и включение, обхода нет" {
      Use-Parent {
        Write-Log "Записи журнала: $(Format-Events)"
        Assert-That (@(Find-Events 'перерыв перенесён на 10 минут').Count -eq 2) "Записей о переносе не две: $(Format-Events)"
        Assert-That (@(Find-Events 'перерыв на отдых убран с телефона до начала').Count -eq 1) "Нет записи «убран с телефона до начала»: $(Format-Events)"
        Assert-That (@(Find-Events 'перерывы на отдых (выключены|включены) с телефона').Count -eq 2) "Записей о переключателе не две: $(Format-Events)"
        Assert-That (@(Find-Events $script:BypassPattern).Count -eq 0) "В журнале записи об обходе: $(Format-Events)"
      }
      Stop-TestApps
    }
  } catch {
    Write-RelayLog
    throw
  } finally {
    Stop-Relay
  }

  Write-Log "S80: перенос с плашки и с экрана один раз за цикл, повторная плашка, «Убрать перерыв» и переключатель с телефона"
}
