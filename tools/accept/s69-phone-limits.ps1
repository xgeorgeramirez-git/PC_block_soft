# S69. Лимиты ребёнка с телефона (FR-48, D-122, протокол связи 1.6, раздел 5е).
# Сервер связи pcblock-relay.exe на раннере (127.0.0.1:18080), тестовый телефон remote-phone.exe: rules-get читает
# правила и запоминает их с версиями (rules.<id>.json рядом с состоянием телефона), rules-set правит и шлёт изменённые
# части с версиями прошлого rules-get. Вывод rules-* — строки «ok: …»/«error: …», последняя строка — JSON.
# Часы ядра на паузе (Start-Child), день теста — понедельник (ClockStart 19.10.2026 15:00).
# Дано: телефон привязан (как S55), лимит 4 ч на каждый день, игры 1 ч. Когда: телефон ставит «пн — Общее» 1 ч 30 мин
# и «вт — Игры» «Без лимита» и сохраняет. Тогда: «Сохранено. Новые правила уже действуют»; в окне родителя
# (GetChildRules) новые значения, лимит сегодня 5400 с и остаток по нему, в журнале «Тест: лимиты изменены с
# телефона» один раз. Когда: «Общее» 25 ч. Тогда: отказ invalid у поля limits.1 с тем же текстом, что у окна
# (SaveLimits с теми же 25 ч), ничего не изменено. Когда: правила изменены в окне, телефон сохраняет по старой
# загрузке. Тогда: отказ changed со свежими правилами, правила окна не перезаписаны.
$ErrorActionPreference = "Stop"
. (Join-Path $PSScriptRoot "common.ps1")

function Get-ChildLimits {
  $r = Send-Parent "GetChildRules" @{ childId = $script:ChildId }
  Assert-Reply $r "GetChildRules"
  return @(List $r.payload.limits)
}

# Лимиты окна как запрос SaveLimits; Edit — правка одного дня (получает хэш-таблицу дня).
function ConvertTo-LimitList($Limits, [int]$Weekday = 0, [scriptblock]$Edit = $null) {
  return @($Limits | ForEach-Object {
      $d = @{ weekday = [int]$_.weekday; totalMin = [int]$_.totalMin; unlimited = [bool]$_.unlimited
        gamesMin = [int]$_.gamesMin; gamesUnlimited = [bool]$_.gamesUnlimited; videoMin = [int]$_.videoMin; videoUnlimited = [bool]$_.videoUnlimited }
      if ($Edit -and $d.weekday -eq $Weekday) { & $Edit $d }
      $d
    })
}

function Format-Day($d) { return "день $($d.weekday): общее $($d.totalMin)/$($d.unlimited), игры $($d.gamesMin)/$($d.gamesUnlimited), видео $($d.videoMin)/$($d.videoUnlimited)" }

function Get-Day($Limits, [int]$Weekday) { return @($Limits | Where-Object { [int]$_.weekday -eq $Weekday })[0] }

Invoke-Scenario "S69" "Лимиты с телефона: сохранение, 25 ч — отказ как у окна, правила изменились на компьютере" {
  Initialize-Scenario 60
  try {
    Step "Имитация ввода доходит до сеанса" {
      Test-InputSim
    }

    Step "Настройка: лимит 4 ч, игры 1 ч на каждый день, часы на паузе; телефон привязан" {
      Start-Child 240 $true 60
      $script:ChildId = Connect-Phone "Pixel-S69"
    }

    Step "Телефон загружает правила: 7 дней, версии" {
      $r = Invoke-Phone @("rules-get", "-child", "$($script:ChildId)")
      Assert-That ($r.Code -eq 0 -and $r.Result.ok -and $r.Result.rules) "rules-get: код $($r.Code), $($r.Result | ConvertTo-Json -Compress -Depth 6)"
      $ls = @(List $r.Result.rules.limits)
      Assert-That ($ls.Count -eq 7) "Дней в правилах телефона $($ls.Count), ждали 7"
      $mon = Get-Day $ls 1
      Assert-That ([int]$mon.totalMin -eq 240 -and -not $mon.unlimited -and [int]$mon.gamesMin -eq 60 -and -not $mon.gamesUnlimited) "Понедельник у телефона: $(Format-Day $mon)"
      Assert-That ([string]$r.Result.rules.limitsVer -ne "" -and [string]$r.Result.rules.forbidVer -ne "") "Нет версий правил: $($r.Result.rules | ConvertTo-Json -Compress -Depth 6)"
    }

    Step "«пн — Общее» 1 ч 30 мин и «вт — Игры» без лимита: сохранено, окно видит, остаток по новому лимиту, журнал" {
      $r = Invoke-Phone @("rules-set", "-child", "$($script:ChildId)", "-limit", "1:total=90", "-limit", "2:games=unlimited")
      Assert-That ($r.Code -eq 0 -and $r.Result.ok -and [string]$r.Result.message -eq "Сохранено. Новые правила уже действуют") "rules-set: код $($r.Code), $($r.Result | ConvertTo-Json -Compress -Depth 6)"
      $ans = @(List $r.Result.rules.limits)
      Assert-That ([int](Get-Day $ans 1).totalMin -eq 90 -and (Get-Day $ans 2).gamesUnlimited) "Правила в ответе: $(Format-Day (Get-Day $ans 1)); $(Format-Day (Get-Day $ans 2))"
      Use-Parent {
        $ls = Get-ChildLimits
        $mon = Get-Day $ls 1
        $tue = Get-Day $ls 2
        Write-Log "Окно: $(Format-Day $mon); $(Format-Day $tue)"
        Assert-That ([int]$mon.totalMin -eq 90 -and -not $mon.unlimited -and [int]$mon.gamesMin -eq 60) "Понедельник в окне: $(Format-Day $mon), ждали общее 90, игры 60"
        Assert-That ($tue.gamesUnlimited -and [int]$tue.totalMin -eq 240) "Вторник в окне: $(Format-Day $tue), ждали игры без лимита, общее 240"
        $n = @(Find-Events 'лимиты изменены с телефона').Count
        Assert-That ($n -eq 1) "Записей «лимиты изменены с телефона»: $n, ждали одну; журнал: $(Format-Events)"
        Assert-That (@(Find-Events '^Тест: лимиты изменены с телефона$').Count -eq 1) "Запись журнала не «Тест: лимиты изменены с телефона»: $(Format-Events)"
      }
      $st = Get-Status
      Write-Log "Сегодня (пн): лимит $($st.limitS) с, использовано $($st.usedS) с, остаток $($st.remainingS) с"
      Assert-That ([int64]$st.limitS -eq 5400) "Лимит сегодня $($st.limitS) с, ждали 5400 (1 ч 30 мин)"
      Assert-That ([int64]$st.remainingS -eq 5400 - [int64]$st.usedS) "Остаток $($st.remainingS) с не по новому лимиту (5400 − $($st.usedS))"
    }

    Step "«Общее» 25 ч: отказ у поля limits.1 тем же текстом, что окно; ничего не изменено" {
      $g = Invoke-Phone @("rules-get", "-child", "$($script:ChildId)")
      Assert-That ($g.Code -eq 0 -and $g.Result.ok) "rules-get: код $($g.Code)"
      $r = Invoke-Phone @("rules-set", "-child", "$($script:ChildId)", "-limit", "1:total=1500")
      Write-Log "Телефон, 25 ч: $($r.Result | ConvertTo-Json -Compress -Depth 3)"
      Assert-That ($r.Code -eq 0 -and -not $r.Result.ok -and [string]$r.Result.error -eq "invalid" -and [string]$r.Result.field -eq "limits.1") "rules-set 25 ч: ждали invalid у limits.1, пришло $($r.Result | ConvertTo-Json -Compress -Depth 3)"
      Use-Parent {
        $ls = Get-ChildLimits
        $w = Send-Parent "SaveLimits" @{ childId = $script:ChildId; limits = (ConvertTo-LimitList $ls 1 { param($d) $d.totalMin = 1500 }) }
        Write-Log "Окно, 25 ч: ok=$($w.ok) error='$($w.error)' field='$($w.field)'"
        Assert-That (-not $w.ok) "Окно приняло 25 ч"
        Assert-That ([string]$r.Result.message -eq [string]$w.error -and [string]$r.Result.field -eq [string]$w.field) "Текст телефона «$($r.Result.message)» у $($r.Result.field), у окна «$($w.error)» у $($w.field)"
        $mon = Get-Day (Get-ChildLimits) 1
        Assert-That ([int]$mon.totalMin -eq 90) "После отказа понедельник $(Format-Day $mon), ждали прежние 90"
        $n = @(Find-Events 'лимиты изменены с телефона').Count
        Assert-That ($n -eq 1) "После отказа записей «лимиты изменены с телефона»: $n, ждали одну"
      }
    }

    Step "Правило изменено в окне, телефон сохраняет по старой загрузке: changed, окно не перезаписано" {
      $g = Invoke-Phone @("rules-get", "-child", "$($script:ChildId)")
      Assert-That ($g.Code -eq 0 -and $g.Result.ok) "rules-get: код $($g.Code)"
      Use-Parent {
        $ls = Get-ChildLimits
        Assert-Reply (Send-Parent "SaveLimits" @{ childId = $script:ChildId; limits = (ConvertTo-LimitList $ls 3 { param($d) $d.totalMin = 100 }) }) "SaveLimits ср 100 мин"
      }
      $r = Invoke-Phone @("rules-set", "-child", "$($script:ChildId)", "-limit", "4:total=30")
      Write-Log "Телефон по старой загрузке: $($r.Result | ConvertTo-Json -Compress -Depth 2)"
      Assert-That ($r.Code -eq 0 -and -not $r.Result.ok -and [string]$r.Result.error -eq "changed") "rules-set по старой загрузке: ждали changed, пришло $($r.Result | ConvertTo-Json -Compress -Depth 3)"
      $fresh = @(List $r.Result.rules.limits)
      Assert-That ([int](Get-Day $fresh 3).totalMin -eq 100) "В ответе changed не свежие правила: $(Format-Day (Get-Day $fresh 3))"
      Use-Parent {
        $ls = Get-ChildLimits
        $wed = Get-Day $ls 3
        $thu = Get-Day $ls 4
        Write-Log "Окно после отказа: $(Format-Day $wed); $(Format-Day $thu)"
        Assert-That ([int]$wed.totalMin -eq 100 -and [int]$thu.totalMin -eq 240) "Правила окна перезаписаны: $(Format-Day $wed); $(Format-Day $thu), ждали ср 100 и чт 240"
      }
    }
  } catch {
    Write-RelayLog
    throw
  } finally {
    Stop-Relay
  }

  Write-Log "S69: лимиты с телефона сохранены и действуют, журнал «с телефона», 25 ч — отказ как у окна, сохранение по старой загрузке — «Правила изменились на компьютере»"
}
