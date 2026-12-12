# S77. Группа программ: «Объединить» и «Разъединить», статистика группы одной строкой за все периоды (FR-50, D-129,
# 8.3.4 п. 6–9, ТЗ 4.0; П1 плана 0.8.7: строка группы — внутри категории).
# Папка тестовых программ (WatchDir) этого сценария — папка приложения в профиле раннера %APPDATA%\.minecraft, как
# у игры заказчика; тестовые программы — копии системной программы с окном (New-TestApp, как S39). Часы ядра идут
# в 60 раз быстрее (минута ядра — секунда), день теста — среда 21.10.2026 (ClockStart, как S42): вчера (вторник) —
# в той же неделе с понедельника. Вчерашний день подкладывает TestSeedDay, сегодняшний — ядро (передний план).
# Дано: mc-launcher.exe (Игры, вчера 30 мин, сегодня 10 мин), runtime\java-runtime-gamma\bin\javaw.exe (Игры, вчера
# 40 мин, сегодня 20 мин) и mc-helper.exe (Прочее, без времени). Когда: родитель отмечает три строки (первой —
# mc-launcher) → «Объединить» → «Minecraft» (GroupCreate; подтверждение про разные категории — окно, служба
# берёт категорию первой отмеченной). Тогда: в списке программ одна строка «Minecraft», 3 участника, «Игры»;
# «Итоги» окна родителя (ParentStats) за сегодня — «Minecraft» 30 мин, за неделю — 1 ч 40 мин, строк участников
# нет; «Моя статистика» ребёнка (MyToday) и отчёт телефону (today.programs) — одна строка «Minecraft» с тем же
# числом, что у окна (часы на паузе). «Разъединить» (GroupUngroup) → снова три строки, каждая с категорией группы
# «Игры», «Итоги» за неделю — по отдельности (mc-launcher 40 мин, javaw 1 ч), строки группы нет.
# Допуск времени сегодняшнего дня: +60 с часов ядра на программу (как S39).
# Снимки: s77-programs-group.png (окно родителя, «Программы» со строкой группы), s77-mystats.png («Моя статистика»).
$ErrorActionPreference = "Stop"
. (Join-Path $PSScriptRoot "common.ps1")

# Папка приложения в профиле раннера (Roaming\.minecraft): WatchDir этого сценария; Reset-Machine её удаляет.
$script:Apps = Join-Path $env:APPDATA ".minecraft"

# Строки programs ответа MyToday или ParentStats одной строкой: для текста ошибки.
function Format-Rows($Reply) {
  return (@(List $Reply.programs) | ForEach-Object { "$($_.category):$($_.name)=$($_.seconds) [$($_.path)]" }) -join ' | '
}

# Строки programs ответа с путём Path (путь в канале нормализован: нижний регистр; у группы — group:<id>).
function Find-Row($Reply, [string]$Path) {
  $norm = $Path.ToLowerInvariant()
  return @(@(List $Reply.programs) | Where-Object { ([string]$_.path) -eq $norm })
}

# Программа App на переднем плане, пока её строка «Итогов» (MyToday) не наберёт Seconds (ожидание признаком, PL-16).
function Invoke-Foreground($App, [string]$Path, [int]$Seconds, [string]$What) {
  Set-TestForeground $App
  Start-Sleep -Seconds 2 # часы на паузе: служба получает снимок стража уже с этой программой
  Resume-Clock
  $sw = [Diagnostics.Stopwatch]::StartNew()
  while ($true) {
    $m = Get-MyToday
    $row = @(Find-Row $m $Path)
    if ($row.Count -eq 1 -and [int]$row[0].seconds -ge $Seconds) { break }
    if ($sw.Elapsed.TotalSeconds -gt 90) {
      Suspend-Clock
      throw "За 90 с не набралось $Seconds с у $What; строки: $(Format-Rows $m); экран: $(Format-GuardState (Get-GuardState))"
    }
    Start-Sleep -Milliseconds 40
  }
  Suspend-Clock
  Write-Log ("{0}: {1} с часов ядра за {2:N1} с настоящего времени" -f $What, $Seconds, $sw.Elapsed.TotalSeconds)
}

function Get-ParentStats([string]$Period) {
  return (Use-Parent {
      $r = Send-Parent "ParentStats" @{ childId = $script:ChildId; period = $Period }
      Assert-Reply $r "ParentStats $Period"
      $r.payload
    })
}

# Строка группы Minecraft в ответе: одна, «Игры», секунды в допуске; строк участников нет.
function Assert-GroupRow($Reply, [string]$Who, [int]$Min, [int]$Max) {
  $rows = Format-Rows $Reply
  Write-Log "${Who}: $rows"
  $g = @(Find-Row $Reply $script:GroupPath)
  Assert-That ($g.Count -eq 1) "${Who}: строк группы $($script:GroupPath) $($g.Count), ждали одну; строки: $rows"
  Assert-That ([string]$g[0].name -eq "Minecraft" -and [string]$g[0].category -eq "games") "${Who}: строка группы «$($g[0].name)» ($($g[0].category)), ждали «Minecraft» (games); строки: $rows"
  Assert-Between ([int]$g[0].seconds) $Min $Max "${Who}: «Minecraft», с"
  foreach ($p in $script:Members) {
    Assert-That (@(Find-Row $Reply $p).Count -eq 0) "${Who}: строка участника $p осталась отдельно; строки: $rows"
  }
  return [int]$g[0].seconds
}

Invoke-Scenario "S77" "Группа программ «Minecraft»: одна строка в списке и статистике, «Разъединить» — снова по отдельности" {
  Step "WatchDir — папка приложения в профиле (Roaming\.minecraft)" {
    Assert-That ($script:Apps -match '\\appdata\\roaming\\\.minecraft$') "Папка приложения не в профиле: $($script:Apps)"
  }

  Initialize-Scenario 60 0 "2026-10-21T15:00:00"
  try {
    Step "Имитация ввода доходит до сеанса" {
      Test-InputSim
    }

    Step "Тестовые программы: mc-launcher.exe, mc-helper.exe и runtime\java-runtime-gamma\bin\javaw.exe" {
      $script:Launcher = New-TestApp "mc-launcher"
      $script:Helper = New-TestApp "mc-helper"
      $script:Javaw = Copy-TestExe (Get-TestAppSource) (Join-Path $script:Apps "runtime\java-runtime-gamma\bin") "javaw"
      Write-Log "javaw.exe: $($script:Javaw)"
      $script:Members = @($script:Launcher, $script:Javaw, $script:Helper)
    }

    Step "Настройка: лимит 2 ч; mc-launcher и javaw «Игры», mc-helper «Прочее»; телефон привязан" {
      $progs = @(
        @{ path = $script:Launcher; category = "games" },
        @{ path = $script:Javaw; category = "games" },
        @{ path = $script:Helper; category = "other" })
      Start-Child 120 $true -1 $progs
      Wait-ProgramsReady
      $script:ChildId = Connect-Phone "Pixel-S77"
    }

    Step "Вчера (вт 20.10.2026): mc-launcher 30 мин, javaw 40 мин (TestSeedDay)" {
      $day = [DateTimeOffset]::FromUnixTimeMilliseconds((Get-CoreNowMs)).LocalDateTime
      Write-Log "Сегодня по часам ядра: $($day.ToString('yyyy-MM-dd dddd HH:mm'))"
      Assert-That ($day.ToString("yyyy-MM-dd") -eq "2026-10-21") "День ядра $($day.ToString('yyyy-MM-dd')), ждали среду 2026-10-21"
      $d = @{ childId = $script:ChildId; day = "2026-10-20"; totalS = 4200; gamesS = 4200; studyS = 0
        usage = @(@{ path = $script:Launcher; category = "games"; seconds = 1800 }, @{ path = $script:Javaw; category = "games"; seconds = 2400 }) }
      Assert-Reply (Send-Pcb "TestSeedDay" $d) "TestSeedDay 2026-10-20"
    }

    Step "Сегодня: mc-launcher 10 мин, javaw 20 мин на переднем плане" {
      $script:L = Start-TestApp $script:Launcher
      $script:J = Start-TestApp $script:Javaw
      Start-Sleep -Seconds 2
      Assert-AppAlive $script:L "mc-launcher.exe"
      Assert-AppAlive $script:J "javaw.exe"
      Invoke-Foreground $script:L $script:Launcher 600 "mc-launcher.exe"
      Invoke-Foreground $script:J $script:Javaw 1200 "javaw.exe"
      $m = Get-MyToday
      Write-Log "До объединения (MyToday): $(Format-Rows $m)"
    }

    Step "«Объединить» три программы в «Minecraft»: одна строка группы, 3 участника, «Игры»" {
      $rep = Use-Parent {
        $r = Send-Parent "GroupCreate" @{ name = "Minecraft"; paths = @($script:Launcher, $script:Javaw, $script:Helper) }
        Assert-Reply $r "GroupCreate Minecraft"
        $r.payload
      }
      Write-Log "Ответ «Объединить»: «$($rep.message)», отмена $($rep.undoId) до $($rep.undoUntilMs)"
      Assert-That ([string]$rep.message -eq "Программы объединены в «Minecraft»") "Сообщение «$($rep.message)», ждали «Программы объединены в «Minecraft»»"
      $list = Get-ProgramsList
      $groups = @(@(List $list.programs) | Where-Object { [int64]$_.groupId -gt 0 })
      Assert-That ($groups.Count -eq 1) "Строк групп в списке $($groups.Count), ждали одну: $(($groups | ForEach-Object { $_.name }) -join ', ')"
      $g = $groups[0]
      $script:GroupId = [int64]$g.groupId
      $script:GroupPath = "group:$($script:GroupId)"
      $mem = @(List $g.members | ForEach-Object { ([string]$_.path).ToLowerInvariant() })
      Write-Log "Строка группы: «$($g.name)», путь $($g.path), категория $($g.category), за неделю $($g.weekS) с, участники: $($mem -join ', ')"
      Assert-That ([string]$g.name -eq "Minecraft" -and [string]$g.category -eq "games" -and [string]$g.path -eq $script:GroupPath) "Строка группы: «$($g.name)», $($g.category), $($g.path); ждали «Minecraft», games, $($script:GroupPath)"
      Assert-That ($mem.Count -eq 3) "Участников группы $($mem.Count), ждали 3"
      foreach ($p in $script:Members) {
        $n = $p.ToLowerInvariant()
        Assert-That ($mem -contains $n) "Участника $p нет в группе: $($mem -join ', ')"
        Assert-That (@(@(List $list.programs) | Where-Object { ([string]$_.path) -eq $n }).Count -eq 0) "Участник $p остался отдельной строкой списка"
      }
      Use-Parent {
        $ev = @(Find-Events 'в «Minecraft»')
        Assert-That ($ev.Count -ge 1) "Нет записи журнала об объединении в «Minecraft»: $(Format-Events)"
      }
    }

    Step "«Итоги» окна родителя: сегодня «Minecraft» 30 мин, за неделю 1 ч 40 мин, строк участников нет" {
      $script:TodayS = Assert-GroupRow (Get-ParentStats "today") "ParentStats сегодня" 1800 1920
      $script:WeekS = Assert-GroupRow (Get-ParentStats "week") "ParentStats неделя" 6000 6120
      Assert-That ($script:WeekS - $script:TodayS -eq 4200) "За неделю $($script:WeekS) с, за сегодня $($script:TodayS) с: вчерашние 4200 с не сошлись"
    }

    Step "«Моя статистика» ребёнка: одна строка «Minecraft» с тем же числом, что у окна" {
      $m = Get-MyToday
      $s = Assert-GroupRow $m "MyToday" 1800 1920
      Assert-That ($s -eq $script:TodayS) "У ребёнка «Minecraft» $s с, у окна родителя $($script:TodayS) с (часы на паузе: одно число)"
    }

    Step "Отчёт телефону (today.programs): одна строка «Minecraft» с тем же числом" {
      Wait-Until {
        $t = Invoke-Phone @("today", "-child", "$($script:ChildId)")
        $script:Td = $t.Result.today
        $t.Code -eq 0 -and $null -ne $script:Td -and @(@(List $script:Td.programs) | Where-Object { [string]$_.name -eq "Minecraft" }).Count -ge 1
      } 75 "строка «Minecraft» в статистике за сегодня у телефона" 1000
      $rows = @(List $script:Td.programs)
      Write-Log "Телефон, программы сегодня: $(($rows | ForEach-Object { "$($_.cat):$($_.name)=$($_.sec)" }) -join ' | ')"
      $mc = @($rows | Where-Object { [string]$_.name -eq "Minecraft" })
      Assert-That ($mc.Count -eq 1 -and [string]$mc[0].cat -eq "game") "У телефона строк «Minecraft» $($mc.Count) (категория $($mc[0].cat)), ждали одну «game»"
      Assert-That ([int64]$mc[0].sec -eq $script:TodayS) "У телефона «Minecraft» $($mc[0].sec) с, у окна родителя $($script:TodayS) с"
      $games = @($rows | Where-Object { [string]$_.cat -eq "game" })
      Assert-That ($games.Count -eq 1) "У телефона строк игр $($games.Count), ждали одну «Minecraft» («Во что играл»)"
    }

    Step "Снимки: «Программы» со строкой группы и «Моя статистика»" {
      [void](Save-ParentWindow "s77-programs-group" "programs")
      [void](Save-ProgramWindow "s77-mystats" @("--mystats") 40 5)
    }

    Step "«Разъединить»: снова три строки с категорией группы, «Итоги» за неделю по отдельности" {
      $rep = Use-Parent {
        $r = Send-Parent "GroupUngroup" @{ groupId = $script:GroupId }
        Assert-Reply $r "GroupUngroup"
        $r.payload
      }
      Write-Log "Ответ «Разъединить»: «$($rep.message)»"
      $list = Get-ProgramsList
      Assert-That (@(@(List $list.programs) | Where-Object { [int64]$_.groupId -gt 0 }).Count -eq 0) "После «Разъединить» в списке осталась строка группы"
      foreach ($p in $script:Members) {
        $n = $p.ToLowerInvariant()
        $row = @(@(List $list.programs) | Where-Object { ([string]$_.path) -eq $n })
        Assert-That ($row.Count -eq 1 -and [string]$row[0].category -eq "games") "Строка $p после «Разъединить»: $($row | ConvertTo-Json -Compress -Depth 2), ждали одну, «Игры» (категория группы)"
      }
      $w = Get-ParentStats "week"
      Write-Log "Неделя после «Разъединить»: $(Format-Rows $w)"
      Assert-That (@(Find-Row $w $script:GroupPath).Count -eq 0) "Строка группы в «Итогах» после «Разъединить»: $(Format-Rows $w)"
      $l = @(Find-Row $w $script:Launcher)
      $j = @(Find-Row $w $script:Javaw)
      Assert-That ($l.Count -eq 1 -and $j.Count -eq 1) "Строк mc-launcher $($l.Count), javaw $($j.Count) за неделю, ждали по одной: $(Format-Rows $w)"
      Assert-Between ([int]$l[0].seconds) 2400 2460 "Неделя после «Разъединить»: mc-launcher, с"
      Assert-Between ([int]$j[0].seconds) 3600 3660 "Неделя после «Разъединить»: javaw, с"
      Assert-That ([int]$l[0].seconds + [int]$j[0].seconds -eq $script:WeekS) "Сумма строк участников $([int]$l[0].seconds + [int]$j[0].seconds) с, у группы было $($script:WeekS) с"
      Use-Parent {
        Assert-That (@(Find-Events 'группа «Minecraft» разъединена').Count -eq 1) "Нет одной записи «группа «Minecraft» разъединена»: $(Format-Events)"
      }
    }
  } catch {
    Write-RelayLog
    throw
  } finally {
    Stop-Relay
  }

  Write-Log "S77: «Minecraft» — одна строка в списке, «Итогах» окна, «Моей статистике» и у телефона; «Разъединить» — снова по отдельности"
}
