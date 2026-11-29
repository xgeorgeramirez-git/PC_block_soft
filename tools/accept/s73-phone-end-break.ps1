# S73. Закончить перерыв на отдых с телефона (FR-42, R27, D-123, протокол связи 1.6, раздел 5б).
# Сервер связи pcblock-relay.exe на раннере (127.0.0.1:18080), тестовый телефон remote-phone.exe (end-break: строка
# «ok: …»/«error: …», последняя строка — JSON). Часы ядра идут в 60 раз быстрее: «Отдых» через 15 мин («Всё время,
# кроме учёбы» — счёт идёт от имитации ввода) — около 15 с настоящего времени; как только экран перерыва показан,
# часы ставятся на паузу (перерыв идёт по часам ядра, S43), и перерыв ждёт команды телефона.
# Дано: телефон привязан (как S55), у ребёнка идёт перерыв на отдых (экран «Перерыв на отдых», «Можно снова в HH:MM»).
# Когда: телефон читает отчёт. Тогда: у ребёнка rest=active и конец перерыва — то же число, что у службы (restUntilMs),
# «Перерыв на отдых до HH:MM» совпадает с «Можно снова в HH:MM». Команда с чужой подписью — отказ bad_sig, экран на
# месте. Когда: «Закончить перерыв». Тогда: «Перерыв закончен», экран перерыва исчезает не позже 5 с, в отчёте
# rest=none, в журнале «Тест: перерыв на отдых закончен с телефона». Когда: ещё раз. Тогда: «Перерыва сейчас нет»,
# журнал второй раз не пишется.
# Снимок: s73-rest-screen.png (экран перерыва до команды телефона).
$ErrorActionPreference = "Stop"
. (Join-Path $PSScriptRoot "common.ps1")

$script:Message = "Отдохни, разомнись"
$script:Break = @{ enabled = $true; afterMin = 15; counts = "all"; warnMin = 1; restMin = 60; selfRestMin = 60; message = $script:Message }

function Format-Hm([int64]$Ms) { return [DateTimeOffset]::FromUnixTimeMilliseconds($Ms).ToLocalTime().ToString("HH:mm") }

Invoke-Scenario "S73" "Закончить перерыв на отдых с телефона: отчёт с концом перерыва, экран исчезает, повтор — «Перерыва сейчас нет»" {
  Initialize-Scenario 60
  try {
    Step "Имитация ввода доходит до сеанса" {
      Test-InputSim
    }

    Step "Настройка: лимит 10 ч, «Отдых» через 15 мин на 60 мин, часы на паузе; телефон привязан" {
      Start-Child 600
      Use-Parent {
        $id = Get-ChildId
        Assert-Reply (Send-Parent "SaveLimits" @{ childId = $id; limits = @(); break = $script:Break }) "SaveLimits «Отдых»"
      }
      $script:ChildId = Connect-Phone "Pixel-S73"
    }

    Step "Перерыв начался: экран «Перерыв на отдых», часы на паузе" {
      Resume-Clock
      $g = Wait-LockShown 90 "rest"
      Suspend-Clock
      $script:Since = [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds()
      $st = Get-Status
      $script:Until = [int64]$st.restUntilMs
      Write-Log "Экран перерыва: $(Format-GuardState $g); «$($st.until)», конец $($script:Until), до конца $($st.restLeftS) с"
      Assert-That ($st.lock -eq "rest" -and $script:Until -gt 0) "Статус: экран '$($st.lock)', конец перерыва $($script:Until)"
      Assert-That ([string]$st.until -match '^Можно снова в (\d\d:\d\d)$') "Строка «$($st.until)», ждали «Можно снова в ЧЧ:ММ»"
      $script:UntilHm = $Matches[1]
      Start-Sleep -Milliseconds 800
      Save-Screen "s73-rest-screen"
    }

    Step "Отчёт телефону: перерыв идёт, конец — тот же, что у службы" {
      Wait-Until { $script:Ch = Get-ReportChild $script:ChildId $script:Since; $null -ne $script:Ch -and [string]$script:Ch.rest -eq "active" } 75 "отчёт телефону: rest=active" 1000
      Write-Log "Отчёт телефону: rest=$($script:Ch.rest) restUntilMs=$($script:Ch.restUntilMs) ($(Format-Hm ([int64]$script:Ch.restUntilMs)))"
      Assert-That ([int64]$script:Ch.restUntilMs -eq $script:Until) "Конец перерыва в отчёте $($script:Ch.restUntilMs), у службы $($script:Until)"
      Assert-That ((Format-Hm ([int64]$script:Ch.restUntilMs)) -eq $script:UntilHm) "«Перерыв на отдых до $(Format-Hm ([int64]$script:Ch.restUntilMs))» у телефона, «Можно снова в $($script:UntilHm)» у ребёнка"
    }

    Step "«Закончить перерыв» с чужой подписью: отказ, экран перерыва на месте, журнал без записи" {
      $f = Invoke-Phone @("forge-end-break", "-child", "$($script:ChildId)")
      Assert-That ($f.Code -eq 2 -and -not $f.Result.ok -and [string]$f.Result.error -eq "bad_sig") "Подделка: код $($f.Code), $($f.Result | ConvertTo-Json -Compress)"
      Start-Sleep -Seconds 3
      $g = Get-GuardState
      Assert-That ($g.lockShown -and $g.lockKind -eq "rest") "Подделка сняла экран перерыва: $(Format-GuardState $g)"
      Use-Parent {
        Assert-That (@(Find-Events 'перерыв на отдых закончен').Count -eq 0) "Подделка в журнале родителя: $(Format-Events)"
      }
    }

    Step "«Закончить перерыв»: «Перерыв закончен», экран исчезает не позже 5 с, в отчёте перерыва нет" {
      $sw = [Diagnostics.Stopwatch]::StartNew()
      $r = Invoke-Phone @("end-break", "-child", "$($script:ChildId)")
      Assert-That ($r.Code -eq 0 -and $r.Result.ok -and [string]$r.Result.message -eq "Перерыв закончен") "Закончить перерыв: код $($r.Code), $($r.Result | ConvertTo-Json -Compress)"
      [void](Wait-LockHidden 5)
      $gone = $sw.Elapsed.TotalSeconds
      Write-Log ("Экран перерыва снят через {0:N2} с (ответ телефону {1} мс), в ответе rest='{2}'" -f $gone, $r.Result.ms, $r.Result.rest)
      Assert-That ($gone -le 5) ("Экран перерыва снят через {0:N2} с, ждали не больше 5" -f $gone)
      Assert-That ([string]$r.Result.rest -eq "none") "Отчёт в ответе: rest='$($r.Result.rest)', ждали none"
      $st = Get-Status
      Assert-That ($st.lock -eq "none" -and [int64]$st.restUntilMs -eq 0) "После команды экран '$($st.lock)', конец перерыва $($st.restUntilMs)"
      $since = [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds() - 2000
      Wait-Until { $script:Ch = Get-ReportChild $script:ChildId $since; $null -ne $script:Ch -and [string]$script:Ch.rest -eq "none" } 75 "отчёт телефону: rest=none" 1000
      Use-Parent {
        $found = @(Find-Events 'перерыв на отдых закончен с телефона')
        Write-Log "Журнал: $(($found | ForEach-Object { $_.text }) -join ' | ')"
        Assert-That ($found.Count -eq 1) "Записей «перерыв на отдых закончен с телефона»: $($found.Count), ждали одну; журнал: $(Format-Events)"
        Assert-That (@(Find-Events '^Тест: перерыв на отдых закончен с телефона$').Count -eq 1) "Запись журнала не «Тест: перерыв на отдых закончен с телефона»: $(Format-Events)"
      }
    }

    Step "Повтор: «Перерыва сейчас нет», журнал второй раз не пишется" {
      $r = Invoke-Phone @("end-break", "-child", "$($script:ChildId)")
      Assert-That ($r.Code -eq 0 -and $r.Result.ok -and [string]$r.Result.message -eq "Перерыва сейчас нет") "Повтор: код $($r.Code), $($r.Result | ConvertTo-Json -Compress)"
      Use-Parent {
        $n = @(Find-Events 'перерыв на отдых закончен').Count
        Assert-That ($n -eq 1) "После повтора записей «перерыв на отдых закончен»: $n, ждали одну"
      }
    }
  } catch {
    Write-RelayLog
    throw
  } finally {
    Stop-Relay
  }

  Write-Log "S73: перерыв в отчёте телефону с концом, «Закончить перерыв» снимает экран не позже 5 с с записью «с телефона», повтор — «Перерыва сейчас нет», подделка не действует"
}
