# S74. Действия с телефона ждут выключенный компьютер и выполняются по порядку один раз (FR-49, D-126, протокол
# связи 1.7, разделы 3, 5ж, 6).
# Сервер связи pcblock-relay.exe на раннере (127.0.0.1:18080, held.json переживает перезапуск), тестовый телефон
# remote-phone.exe: действие с -hold — exp и holdUntilMs = ближайшая местная полночь, id — 16 случайных байт.
# Часы ядра обычные (ClockSpeed=1, понедельник 19.10.2026 15:00): запретные часы 22:00–23:00 впереди весь сценарий.
# Дано: телефон привязан (как S55), служба остановлена (компьютер не на связи), у Миши сегодня запретные часы впереди.
# Когда: телефон отправляет «+15», «+15», «Снять запрет на сегодня» и «Положить 30 минут» в копилку; через 2 мин
# служба запускается. Тогда: каждое действие сразу получает ответ сервера «ждёт» (queued с holdId; «сразу» — не
# дольше ожидания ответа компьютера сервером, 10 с); после запуска службы не позже 60 с: доп. время Миши +30 мин,
# запрет на сегодня снят, в копилке +30, в журнале четыре записи «… с телефона» по порядку отправки; повторная
# выдача одного из действий (replay: те же подписанные байты, тот же id — так сервер выдаёт действие снова) второй
# раз не применяется; в отчёте (held 1, acts) все четыре — «выполнено» с сообщением компьютера.
# Журнал читается только через Use-Parent (Ruling 19). Снимок: s74-held-today.png (окно родителя, «Сегодня»).
$ErrorActionPreference = "Stop"
. (Join-Path $PSScriptRoot "common.ps1")

function Get-Card { return @(List (Get-Today).children)[0] }

# Срок ждущих действий: по умолчанию тестовый телефон берёт ближайшую местную полночь; до неё меньше 20 мин —
# срок через 3 ч, иначе он наступил бы посреди сценария.
function Get-HoldArgs {
  $mid = [DateTimeOffset]::new([DateTime]::Today.AddDays(1)).ToUnixTimeMilliseconds()
  $now = [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds()
  if ($mid - $now -lt 20 * 60 * 1000) {
    Write-Log "До полуночи меньше 20 мин: срок действий — через 3 ч"
    return @("-exp", "$($now + 3 * 3600 * 1000)")
  }
  return @()
}

# Ждущее действие телефона: ответ сервера «ждёт» (queued, holdId, id) не дольше 15 с. Возвращает вывод телефона.
function Send-Held([string[]]$ArgList, [string]$What) {
  $sw = [Diagnostics.Stopwatch]::StartNew()
  $r = Invoke-Phone (@($ArgList) + @("-hold") + $script:HoldArgs)
  $secs = $sw.Elapsed.TotalSeconds
  Write-Log ("{0}: ответ сервера за {1:N1} с: {2}" -f $What, $secs, ($r.Result | ConvertTo-Json -Compress))
  Assert-That ($r.Code -eq 0 -and $r.Result.queued -eq $true -and -not $r.Result.ok -and [string]$r.Result.holdId -and [string]$r.Result.id) "${What}: код $($r.Code), $($r.Result | ConvertTo-Json -Compress), ждали queued с holdId и id"
  Assert-That ($secs -le 15) ("{0}: ответ «ждёт» через {1:N1} с, ждали не дольше 15 с" -f $What, $secs)
  return $r.Result
}

# Записи журнала «… с телефона» по порядку записи (ListEvents отдаёт новые сверху).
function Get-PhoneEventsInOrder {
  $ev = @(Get-Events | Where-Object { [string]$_.text -match 'с телефона' })
  [array]::Reverse($ev)
  return $ev
}

Invoke-Scenario "S74" "Действия с телефона ждут выключенный компьютер и выполняются по порядку один раз" {
  Initialize-Scenario 1
  try {
    Step "Настройка: ребёнок «Миша», лимит 10 ч; запретные часы сегодня 22:00–23:00 впереди; телефон привязан" {
      Invoke-Setup 600 $script:MySid "Миша"
      $script:ChildId = Connect-Phone "Pixel-S74"
      Use-Parent {
        $iv = @(@{ weekday = 1; startMin = 1320; endMin = 1380 })
        Assert-Reply (Send-Parent "SaveSchedule" @{ childId = $script:ChildId; intervals = $iv }) "SaveSchedule пн 22:00–23:00"
        $c = Get-Card
        Write-Log "Карточка до действий: доп. время $($c.extraMin), копилка $($c.bonusBalance), запрет снят $($c.noForbiddenToday)"
        Assert-That ([int]$c.extraMin -eq 0 -and [int]$c.bonusBalance -eq 0 -and -not $c.noForbiddenToday) "До действий: доп. время $($c.extraMin), копилка $($c.bonusBalance), запрет снят $($c.noForbiddenToday)"
      }
      $st = Get-Status
      Write-Log "Сейчас: статус $($st.status), блокировка '$($st.lock)', время ядра $([DateTimeOffset]::FromUnixTimeMilliseconds((Get-CoreNowMs)).LocalDateTime.ToString('ddd HH:mm'))"
      Assert-That ($st.lock -eq "none") "Запретные часы уже идут: блокировка '$($st.lock)', ждали их впереди"
    }

    Step "Служба остановлена: компьютер не на связи" {
      [void](Stop-ServiceAsShutdown)
    }

    $script:Sent = @()
    Step "«+15», «+15», «Снять запрет на сегодня», «Положить 30 минут»: каждое — ответ сервера «ждёт»" {
      $script:HoldArgs = @(Get-HoldArgs)
      $script:SentClock = [Diagnostics.Stopwatch]::StartNew()
      $id = "$($script:ChildId)"
      $script:Sent += [pscustomobject]@{ What = "«+15» первое"; Res = (Send-Held @("cmd", "-child", $id, "-delta", "15") "«+15» первое"); Message = "Добавлено 15 минут"; Event = 'вы добавили 15 мин с телефона' }
      $script:Sent += [pscustomobject]@{ What = "«+15» второе"; Res = (Send-Held @("cmd", "-child", $id, "-delta", "15") "«+15» второе"); Message = "Добавлено 15 минут"; Event = 'вы добавили 15 мин с телефона' }
      $script:Sent += [pscustomobject]@{ What = "«Снять запрет на сегодня»"; Res = (Send-Held @("forbid-off", "-child", $id) "«Снять запрет на сегодня»"); Message = "Запрет на сегодня снят"; Event = 'запрет на сегодня снят с телефона' }
      $script:Sent += [pscustomobject]@{ What = "«Положить 30 минут»"; Res = (Send-Held @("bank", "-child", $id, "-min", "30") "«Положить 30 минут»"); Message = "Положено 30 минут. В копилке 30 мин"; Event = '\+30 мин в копилку с телефона' }
      $ids = @($script:Sent | ForEach-Object { [string]$_.Res.id })
      Assert-That (@($ids | Sort-Object -Unique).Count -eq 4) "У четырёх действий не четыре разных id: $($ids -join ', ')"
    }

    Step "Через 2 мин служба запущена: не позже 60 с доп. время +30, запрет снят, копилка +30" {
      $left = 120 - $script:SentClock.Elapsed.TotalSeconds
      if ($left -gt 0) { Start-Sleep -Seconds ([int][math]::Ceiling($left)) }
      $sw = [Diagnostics.Stopwatch]::StartNew()
      Start-PcbService
      $rest = [math]::Max(5, 60 - $sw.Elapsed.TotalSeconds)
      Use-Parent {
        Wait-Until {
          $script:Card = Get-Card
          [int]$script:Card.extraMin -eq 30 -and $script:Card.noForbiddenToday -and [int]$script:Card.bonusBalance -eq 30
        } $rest "все четыре ждавших действия выполнены (доп. время 30, запрет снят, копилка 30)" 1000
      }
      $done = $sw.Elapsed.TotalSeconds
      Write-Log ("Действия выполнены через {0:N1} с после запуска службы: доп. время {1}, копилка {2}, запрет снят {3}" -f $done, $script:Card.extraMin, $script:Card.bonusBalance, $script:Card.noForbiddenToday)
      Assert-That ($done -le 60) ("Действия выполнены через {0:N1} с после запуска службы, ждали не позже 60 с" -f $done)
      $st = Get-Status
      Assert-That ($st.lock -eq "none") "После действий блокировка '$($st.lock)'"
    }

    Step "Журнал: четыре записи «… с телефона» по порядку отправки" {
      Use-Parent {
        $ev = @(Get-PhoneEventsInOrder)
        $texts = @($ev | ForEach-Object { [string]$_.text })
        Write-Log "Журнал «с телефона» по порядку: $($texts -join ' | ')"
        Assert-That ($ev.Count -eq 4) "Записей «с телефона»: $($ev.Count), ждали четыре: $($texts -join ' | ')"
        for ($i = 0; $i -lt 4; $i++) {
          $want = $script:Sent[$i]
          Assert-That ($texts[$i] -match ('^Миша: ' + $want.Event + '$')) "Запись $($i + 1) «$($texts[$i])», ждали «Миша: $($want.Event)» ($($want.What)); порядок: $($texts -join ' | ')"
        }
      }
    }

    Step "Повторная выдача «Положить 30 минут» (тот же id): прежний итог, второй раз не применяется" {
      $last = $script:Sent[3]
      $p = Invoke-Phone @("replay")
      Assert-That ($p.Code -eq 0 -and $p.Result.ok -and [string]$p.Result.id -eq [string]$last.Res.id -and [string]$p.Result.message -eq $last.Message) "Повторная выдача $($last.What) (id $($last.Res.id)): код $($p.Code), $($p.Result | ConvertTo-Json -Compress), ждали прежний итог «$($last.Message)»"
      Use-Parent {
        $c = Get-Card
        Assert-That ([int]$c.bonusBalance -eq 30 -and [int]$c.extraMin -eq 30) "После повторной выдачи копилка $($c.bonusBalance), доп. время $($c.extraMin): ждали 30 и 30"
        $n = @(Find-Events '\+30 мин в копилку с телефона').Count
        Assert-That ($n -eq 1) "Записей «+30 мин в копилку с телефона»: $n, ждали одну; журнал: $(Format-Events)"
        Assert-That (@(Get-PhoneEventsInOrder).Count -eq 4) "После повторной выдачи записей «с телефона» не четыре: $(Format-Events)"
      }
    }

    Step "Отчёт телефону: held 1, все четыре действия — «выполнено» с сообщением компьютера" {
      $ids = @($script:Sent | ForEach-Object { [string]$_.Res.id })
      Wait-Until {
        $script:St = (Invoke-Phone @("status")).Result
        $acts = @(List $script:St.acts)
        @($ids | Where-Object { $i = $_; @($acts | Where-Object { [string]$_.id -eq $i -and [string]$_.state -eq "done" }).Count -eq 1 }).Count -eq 4
      } 75 "четыре итога «выполнено» в отчёте телефону" 1000
      Write-Log "Отчёт: held $($script:St.held), acts $(@(List $script:St.acts) | ConvertTo-Json -Compress -Depth 3)"
      Assert-That ([int]$script:St.held -eq 1) "В отчёте held $($script:St.held), ждали 1 (компьютер выполняет ждущие действия)"
      foreach ($s in $script:Sent) {
        $a = @(@(List $script:St.acts) | Where-Object { [string]$_.id -eq [string]$s.Res.id })[0]
        Assert-That ([int64]$a.child -eq $script:ChildId -and [string]$a.message -eq $s.Message -and -not [string]$a.error) "$($s.What) в отчёте: $($a | ConvertTo-Json -Compress), ждали ребёнка $($script:ChildId) и сообщение «$($s.Message)»"
      }
    }

    Step "Снимок окна родителя «Сегодня» после ждавших действий" {
      [void](Save-ParentWindow "s74-held-today" "")
    }
  } catch {
    Write-RelayLog
    throw
  } finally {
    Stop-Relay
  }

  Write-Log "S74: четыре действия ждали выключенный компьютер, после запуска выполнены по порядку один раз (+30, запрет снят, копилка +30), повторная выдача не применена, в отчёте — «выполнено»"
}
