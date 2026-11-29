# S70. Запретные часы ребёнка с телефона (FR-48, R7, протокол связи 1.6, раздел 5е).
# Сервер связи pcblock-relay.exe на раннере (127.0.0.1:18080), тестовый телефон remote-phone.exe (rules-get, rules-set
# -forbid-add; вывод — строки «ok: …»/«error: …», последняя строка — JSON). Часы ядра идут в 60 раз быстрее и стоят
# на паузе (Start-Child); начало часов — пятница 23.10.2026 20:00, до 21:00 часы на паузе.
# Дано: телефон привязан (как S55). Когда: телефон добавляет «пт с 21:00 до 07:00» и сохраняет; часы доходят до
# пятницы 21:00. Тогда: в окне родителя (GetSchedule) промежуток пт 21:00–07:00, в 21:00 экран блокировки «forbidden»,
# в журнале «Тест: запретные часы изменены с телефона». Когда: телефон добавляет пересекающийся «пт с 22:00 до 23:00».
# Тогда: он объединён с прежним, как в окне (R7): у телефона и в окне один промежуток пт 21:00–07:00. Когда: телефон
# пробует сохранить «сб с 10:00 до 10:00». Тогда: отказ invalid у поля end с номером промежутка и тем же текстом,
# что у окна (SaveSchedule тех же промежутков) — «Начало и конец совпадают»; ничего не изменено.
# Снимок: s70-forbid-lock.png (экран запретных часов в пятницу 21:00).
$ErrorActionPreference = "Stop"
. (Join-Path $PSScriptRoot "common.ps1")

function Get-Schedule {
  $r = Send-Parent "GetSchedule" @{ childId = $script:ChildId }
  Assert-Reply $r "GetSchedule"
  return @(List $r.payload.intervals)
}

function Format-Ivs($List) {
  $l = @($List | ForEach-Object { "{0}:{1:00}:{2:00}-{3:00}:{4:00}" -f $_.weekday, [math]::Floor($_.startMin / 60), ($_.startMin % 60), [math]::Floor($_.endMin / 60), ($_.endMin % 60) })
  if ($l.Count -eq 0) { return "нет" }
  return ($l -join ', ')
}

# Ровно один промежуток пт 21:00–07:00 (weekday 5, 1260 → 420).
function Test-OneFriday($List) {
  $l = @($List)
  return ($l.Count -eq 1 -and [int]$l[0].weekday -eq 5 -and [int]$l[0].startMin -eq 1260 -and [int]$l[0].endMin -eq 420)
}

Invoke-Scenario "S70" "Запретные часы с телефона: пт 21:00–07:00, объединение пересекающихся, «Начало и конец совпадают»" {
  Initialize-Scenario 60 0 "2026-10-23T20:00:00"
  try {
    Step "Имитация ввода доходит до сеанса" {
      Test-InputSim
    }

    Step "Настройка: лимит 10 ч, пятница 20:00, часы на паузе; телефон привязан" {
      Start-Child 600
      $now = [DateTimeOffset]::FromUnixTimeMilliseconds((Get-CoreNowMs)).ToLocalTime()
      Write-Log "Часы ядра: $($now.ToString('ddd dd.MM.yyyy HH:mm'))"
      Assert-That ($now.DayOfWeek -eq [DayOfWeek]::Friday -and $now.Hour -eq 20) "Часы ядра $($now.ToString('o')), ждали пятницу 20:xx"
      $script:ChildId = Connect-Phone "Pixel-S70"
    }

    Step "Телефон добавляет «пт с 21:00 до 07:00»: сохранено, окно видит, журнал" {
      $g = Invoke-Phone @("rules-get", "-child", "$($script:ChildId)")
      Assert-That ($g.Code -eq 0 -and $g.Result.ok -and @(List $g.Result.rules.forbid).Count -eq 0) "rules-get: код $($g.Code), $($g.Result | ConvertTo-Json -Compress -Depth 6)"
      $r = Invoke-Phone @("rules-set", "-child", "$($script:ChildId)", "-forbid-add", "5:21:00-07:00")
      Assert-That ($r.Code -eq 0 -and $r.Result.ok -and [string]$r.Result.message -eq "Сохранено. Новые правила уже действуют") "rules-set: код $($r.Code), $($r.Result | ConvertTo-Json -Compress -Depth 6)"
      Assert-That (Test-OneFriday $r.Result.rules.forbid) "Промежутки в ответе: $(Format-Ivs $r.Result.rules.forbid)"
      Use-Parent {
        $ivs = Get-Schedule
        Write-Log "Окно: $(Format-Ivs $ivs)"
        Assert-That (Test-OneFriday $ivs) "Запретные часы в окне: $(Format-Ivs $ivs), ждали 5:21:00-07:00"
        $n = @(Find-Events 'запретные часы изменены с телефона').Count
        Assert-That ($n -eq 1) "Записей «запретные часы изменены с телефона»: $n, ждали одну; журнал: $(Format-Events)"
        Assert-That (@(Find-Events '^Тест: запретные часы изменены с телефона$').Count -eq 1) "Запись журнала не «Тест: запретные часы изменены с телефона»: $(Format-Events)"
      }
    }

    Step "Пятница 21:00: экран блокировки запретных часов" {
      Resume-Clock
      $g = Wait-LockShown 120 "forbidden"
      Suspend-Clock
      $now = [DateTimeOffset]::FromUnixTimeMilliseconds((Get-CoreNowMs)).ToLocalTime()
      Write-Log "Экран запретных часов в $($now.ToString('ddd HH:mm')): $(Format-GuardState $g)"
      Assert-That ($now.DayOfWeek -eq [DayOfWeek]::Friday -and $now.Hour -eq 21 -and $now.Minute -le 3) "Экран запретных часов в $($now.ToString('ddd HH:mm')), ждали пятницу 21:00…21:03"
      # D-124: заголовок «Запретные часы», строка «Использовано сегодня: …».
      $st = Get-Status
      Write-Log "Статус: причина «$($st.reason)», «$($st.until)», «$($st.used)»"
      Assert-That ($st.reason -eq "Запретные часы") "Причина «$($st.reason)», ждали «Запретные часы»"
      Assert-That ([string]$st.used -like "Использовано сегодня: *") "Строка «$($st.used)», ждали «Использовано сегодня: …»"
      Start-Sleep -Milliseconds 700
      Save-Screen "s70-forbid-lock"
    }

    Step "Пересекающийся «пт с 22:00 до 23:00»: объединён, у телефона и в окне один пт 21:00–07:00" {
      $g = Invoke-Phone @("rules-get", "-child", "$($script:ChildId)")
      Assert-That ($g.Code -eq 0 -and $g.Result.ok) "rules-get: код $($g.Code)"
      $r = Invoke-Phone @("rules-set", "-child", "$($script:ChildId)", "-forbid-add", "5:22:00-23:00")
      Assert-That ($r.Code -eq 0 -and $r.Result.ok) "rules-set пересекающегося: код $($r.Code), $($r.Result | ConvertTo-Json -Compress -Depth 6)"
      Write-Log "Телефон после объединения: $(Format-Ivs $r.Result.rules.forbid)"
      Assert-That (Test-OneFriday $r.Result.rules.forbid) "У телефона после объединения: $(Format-Ivs $r.Result.rules.forbid), ждали один 5:21:00-07:00"
      Use-Parent {
        $ivs = Get-Schedule
        Write-Log "Окно после объединения: $(Format-Ivs $ivs); записей «с телефона»: $(@(Find-Events 'запретные часы изменены с телефона').Count)"
        Assert-That (Test-OneFriday $ivs) "В окне после объединения: $(Format-Ivs $ivs), ждали один 5:21:00-07:00"
      }
      # Сессия родителя в сеансе ребёнка прячет экран, пока она открыта (Use-Parent): после выхода страж
      # показывает его снова со следующим опросом — ждём, а не берём снимок в ту же секунду.
      [void](Wait-LockShown 10 "forbidden")
      $st = Get-Status
      Assert-That ($st.lock -eq "forbidden") "После объединения экран службы '$($st.lock)', ждали forbidden"
    }

    Step "«сб с 10:00 до 10:00»: отказ «Начало и конец совпадают», как у окна; ничего не изменено" {
      $g = Invoke-Phone @("rules-get", "-child", "$($script:ChildId)")
      Assert-That ($g.Code -eq 0 -and $g.Result.ok) "rules-get: код $($g.Code)"
      $r = Invoke-Phone @("rules-set", "-child", "$($script:ChildId)", "-forbid-add", "6:10:00-10:00")
      Write-Log "Телефон, 10:00–10:00: $($r.Result | ConvertTo-Json -Compress -Depth 2)"
      Assert-That ($r.Code -eq 0 -and -not $r.Result.ok -and [string]$r.Result.error -eq "invalid" -and [string]$r.Result.field -eq "end") "rules-set 10:00–10:00: ждали invalid у end, пришло $($r.Result | ConvertTo-Json -Compress -Depth 3)"
      Assert-That ([string]$r.Result.message -eq "Начало и конец совпадают") "Текст отказа «$($r.Result.message)», ждали «Начало и конец совпадают»"
      Assert-That ($null -ne $r.Result.forbidIdx -and [int]$r.Result.forbidIdx -eq 1) "Номер промежутка в отказе $($r.Result.forbidIdx), ждали 1 (после пт 21:00–07:00)"
      Use-Parent {
        $ivs = @(Get-Schedule) + @(@{ weekday = 6; startMin = 600; endMin = 600 })
        $w = Send-Parent "SaveSchedule" @{ childId = $script:ChildId; intervals = @($ivs | ForEach-Object { @{ weekday = [int]$_.weekday; startMin = [int]$_.startMin; endMin = [int]$_.endMin } }) }
        Write-Log "Окно, 10:00–10:00: ok=$($w.ok) error='$($w.error)' field='$($w.field)'"
        Assert-That (-not $w.ok -and [string]$w.error -eq [string]$r.Result.message -and [string]$w.field -eq [string]$r.Result.field) "У окна «$($w.error)» у $($w.field), у телефона «$($r.Result.message)» у $($r.Result.field)"
        $after = Get-Schedule
        Assert-That (Test-OneFriday $after) "После отказа запретные часы: $(Format-Ivs $after), ждали прежний 5:21:00-07:00"
      }
    }
  } catch {
    Write-RelayLog
    throw
  } finally {
    Stop-Relay
  }

  Write-Log "S70: запретные часы с телефона сохранены и действуют в 21:00, журнал «с телефона», пересекающийся объединён как в окне, 10:00–10:00 — отказ как у окна"
}
