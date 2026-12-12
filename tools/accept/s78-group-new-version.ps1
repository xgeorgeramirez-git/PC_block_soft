# S78. Новая версия файла участника группы входит в группу сама; «Запретить» группе закрывает всех участников
# (FR-50, R12, RM3-13, R-6 и П4 плана 0.8.7).
# Папка тестовых программ (WatchDir) — папка приложения в профиле раннера %APPDATA%\.minecraft: в профиле решение
# наследуется по имени файла и издателю (RM3-13). Тестовые программы — копии программы с цифровой подписью внутри
# файла (node.exe раннера, подписант «OpenJS Foundation», PL-74, B-57): у копий notepad и cmd издатель в профиле пуст.
# Часы ядра идут в 60 раз быстрее и стоят на паузе вне замеров (Start-Child). Ввод имитируется: запуск — ручной
# (впереди PowerShell), иначе запрещённая программа закрывалась бы без плашки (R13).
# Дано: группа «Minecraft» из mc-launcher.exe и runtime\java-runtime-gamma\bin\javaw.exe (оба «Игры» шагом мастера,
# служба сохранила издателя). Когда: в сеансе ребёнка запускается runtime\java-runtime-delta\bin\javaw.exe (тот же
# издатель, файл появился после объединения); затем родитель ставит группе «Запретить» (SetProgramsCategory по
# пути строки группы group:<id>). Тогда: новая программа не закрыта и не ждёт решения, входит в группу (участник
# «Minecraft» в списке, запись журнала «новая версия «…» добавлена в «Minecraft»»), её время — в строке «Minecraft»
# «Моей статистики», отдельной строки нет; после «Запретить» работающий участник закрыт, ручной запуск любого
# участника закрывается не позже допуска NFR-6, плашка ребёнку «Родитель запретил «Minecraft». Выбери другую игру».
# Снимок: s78-group-forbidden.png (плашка о запрете с названием группы).
$ErrorActionPreference = "Stop"
. (Join-Path $PSScriptRoot "common.ps1")

# Папка приложения в профиле раннера (Roaming\.minecraft): WatchDir этого сценария; Reset-Machine её удаляет.
$script:Apps = Join-Path $env:APPDATA ".minecraft"
$script:ForbiddenTitle = "Эта программа запрещена"
$script:ForbiddenText = "Родитель запретил «Minecraft». Выбери другую игру"

function Format-Rows($Reply) {
  return (@(List $Reply.programs) | ForEach-Object { "$($_.category):$($_.name)=$($_.seconds) [$($_.path)]" }) -join ' | '
}

function Find-Row($Reply, [string]$Path) {
  $norm = $Path.ToLowerInvariant()
  return @(@(List $Reply.programs) | Where-Object { ([string]$_.path) -eq $norm })
}

# Подмена переднего плана в страже путём Path; ждёт, пока страж пришлёт его службе (как S65).
function Set-ForegroundPath([string]$Path) {
  Invoke-TestGuard "foreground" "" $Path
  $script:FgOverride = $true
  $want = $Path.ToLowerInvariant()
  [void](Wait-GuardState { param($s) ([string]$s.foregroundPath).ToLowerInvariant() -eq $want } 5 "подмена переднего плана в страже: $want")
  Write-Log "Передний план (подмена): $Path"
}

Invoke-Scenario "S78" "Новая версия файла участника входит в группу сама; «Запретить» группе закрывает всех" {
  Step "WatchDir — папка приложения в профиле (Roaming\.minecraft)" {
    Assert-That ($script:Apps -match '\\appdata\\roaming\\\.minecraft$') "Папка приложения не в профиле: $($script:Apps)"
  }

  Initialize-Scenario 60

  Step "Имитация ввода доходит до сеанса" {
    Test-InputSim
  }

  Step "Тестовые программы — копии подписанного node.exe: mc-launcher.exe и runtime\java-runtime-gamma\bin\javaw.exe" {
    $node = (Get-Command node.exe -ErrorAction SilentlyContinue).Source
    Assert-That ($node -and (Test-Path -LiteralPath $node)) "На раннере нет node.exe: тестовой программе нужна подпись внутри файла (B-57)"
    $sig = Get-AuthenticodeSignature -LiteralPath $node
    Write-Log "Источник тестовых программ: $node, подпись $($sig.Status), подписант «$($sig.SignerCertificate.Subject)»"
    Assert-That ($sig.Status -eq "Valid") "Подпись $node не годится: $($sig.Status)"
    $script:TestAppSource = $node
    $script:Launcher = New-TestApp "mc-launcher"
    $script:Gamma = Copy-TestExe $node (Join-Path $script:Apps "runtime\java-runtime-gamma\bin") "javaw"
    # Новая версия появится после объединения: при снимке программ службы её ещё нет.
    $script:DeltaDir = Join-Path $script:Apps "runtime\java-runtime-delta\bin"
    $script:Delta = Join-Path $script:DeltaDir "javaw.exe"
  }

  Step "Настройка: лимит 2 ч; оба «Игры» шагом мастера (с издателем); группа «Minecraft»" {
    Start-Child 120 $true -1 @(@{ path = $script:Launcher; category = "games" }, @{ path = $script:Gamma; category = "games" })
    Wait-ProgramsReady
    $list = Get-ProgramsList
    $g = @(@(List $list.programs) | Where-Object { ([string]$_.path) -eq $script:Gamma.ToLowerInvariant() })
    Assert-That ($g.Count -eq 1 -and [string]$g[0].publisher) "javaw.exe (gamma) в списке без издателя: $($g | ConvertTo-Json -Compress -Depth 2); правилу RM3-13 нужен издатель"
    Write-Log "javaw.exe (gamma): категория $($g[0].category), издатель «$($g[0].publisher)»"
    $rep = Use-Parent {
      $r = Send-Parent "GroupCreate" @{ name = "Minecraft"; paths = @($script:Launcher, $script:Gamma) }
      Assert-Reply $r "GroupCreate Minecraft"
      $r.payload
    }
    Assert-That ([string]$rep.message -eq "Программы объединены в «Minecraft»") "Сообщение «$($rep.message)», ждали «Программы объединены в «Minecraft»»"
    $groups = @(@(List (Get-ProgramsList).programs) | Where-Object { [int64]$_.groupId -gt 0 })
    Assert-That ($groups.Count -eq 1 -and [string]$groups[0].name -eq "Minecraft") "Строк групп $($groups.Count): $(($groups | ForEach-Object { $_.name }) -join ', ')"
    $script:GroupId = [int64]$groups[0].groupId
    $script:GroupPath = "group:$($script:GroupId)"
    Write-Log "Группа «Minecraft»: $($script:GroupPath), участников $(@(List $groups[0].members).Count)"
  }

  Step "Новая версия runtime\java-runtime-delta\bin\javaw.exe: не закрыта, не ждёт решения, участник «Minecraft»" {
    $script:Delta = Copy-TestExe $script:TestAppSource $script:DeltaDir "javaw"
    $script:D = Start-TestApp $script:Delta
    Start-Sleep -Seconds 4
    Assert-AppAlive $script:D "новая версия javaw.exe того же издателя"
    $norm = $script:Delta.ToLowerInvariant()
    Wait-Until {
      $script:List = Get-ProgramsList
      $g = @(@(List $script:List.programs) | Where-Object { [int64]$_.groupId -eq $script:GroupId -and ([string]$_.path) -eq $script:GroupPath })
      $g.Count -eq 1 -and @(@(List $g[0].members) | Where-Object { ([string]$_.path) -eq $norm }).Count -eq 1
    } 20 "новая версия javaw.exe в участниках «Minecraft»" 1000
    $pend = @(Find-Pending $script:List $script:Delta)
    Assert-That ($pend.Count -eq 0) "Новая версия javaw.exe ждёт решения: $(($pend | ForEach-Object { "$($_.path) издатель «$($_.publisher)»" }) -join ' | ')"
    Assert-That (@(@(List $script:List.programs) | Where-Object { ([string]$_.path) -eq $norm }).Count -eq 0) "Новая версия javaw.exe — отдельной строкой списка, а не в группе"
    Use-Parent {
      $ev = @(Find-Events 'новая версия «.+» добавлена в «Minecraft»')
      Write-Log "Журнал: $(($ev | ForEach-Object { $_.text }) -join ' | ')"
      Assert-That ($ev.Count -eq 1) "Записей «новая версия «…» добавлена в «Minecraft»»: $($ev.Count), ждали одну; журнал: $(Format-Events)"
    }
  }

  Step "Время новой версии — в строке «Minecraft» «Моей статистики», отдельной строки нет" {
    Set-TestForeground $script:D
    Start-Sleep -Seconds 2 # часы на паузе: служба получает снимок стража уже с этой программой
    Resume-Clock
    try {
      Wait-Until {
        $script:Mine = Get-MyToday
        $g = @(Find-Row $script:Mine $script:GroupPath)
        $g.Count -eq 1 -and [int]$g[0].seconds -ge 300
      } 60 "5 мин новой версии javaw.exe в строке «Minecraft» (MyToday)" 100
    } finally {
      Suspend-Clock
    }
    $rows = Format-Rows $script:Mine
    Write-Log "MyToday: $rows"
    $g = @(Find-Row $script:Mine $script:GroupPath)[0]
    Assert-That ([string]$g.name -eq "Minecraft" -and [string]$g.category -eq "games") "Строка группы «$($g.name)» ($($g.category)), ждали «Minecraft» (games); строки: $rows"
    Assert-That (@(Find-Row $script:Mine $script:Delta).Count -eq 0) "Новая версия javaw.exe — отдельной строкой «Итогов»: $rows"
  }

  Step "«Запретить» группе: работающая новая версия закрыта" {
    if ($script:FgOverride) {
      Invoke-TestGuard "foreground"
      $script:FgOverride = $false
    }
    $since = [Diagnostics.Stopwatch]::StartNew()
    $rep = Use-Parent {
      $r = Send-Parent "SetProgramsCategory" @{ paths = @($script:GroupPath); category = "blocked" }
      Assert-Reply $r "SetProgramsCategory $($script:GroupPath) blocked"
      $r.payload
    }
    Write-Log "Ответ «Запретить»: «$($rep.message)»"
    $ms = Wait-ProcessGone $script:D 3000 $since
    Assert-That ($ms -ge 0) "Работающая новая версия javaw.exe не закрыта за 12 с после «Запретить»"
    Write-Log "Новая версия javaw.exe закрыта через $ms мс после «Запретить»"
    $list = Get-ProgramsList
    $g = @(@(List $list.programs) | Where-Object { ([string]$_.path) -eq $script:GroupPath })
    Assert-That ($g.Count -eq 1 -and [string]$g[0].category -eq "blocked") "Строка группы после «Запретить»: $($g | ConvertTo-Json -Compress -Depth 2)"
    [void](Wait-PlateGone "forbidden" 15)
  }

  Step "Ручной запуск mc-launcher.exe: закрыт, плашка «Родитель запретил «Minecraft»»; снимок" {
    Set-ForegroundPath $script:PsExe
    Start-Sleep -Seconds 2 # страж успевает прислать снимок с вводом и передним планом
    $p = Start-TestApp $script:Launcher
    [void](Assert-ClosedFast $p "ручной запуск mc-launcher.exe после «Запретить»")
    $g = Wait-GuardState { param($s) [string]$s.plateKind -eq "forbidden" -and [string]$s.plate -eq $script:ForbiddenText } 6 "плашка «$($script:ForbiddenText)»"
    Write-Log "Плашка: «$($g.plateTitle)» — «$($g.plate)», стикер $($g.plateSticker)"
    Assert-That ([string]$g.plateTitle -eq $script:ForbiddenTitle) "Заголовок плашки «$($g.plateTitle)», ждали «$($script:ForbiddenTitle)»"
    Start-Sleep -Milliseconds 500
    Save-Screen "s78-group-forbidden"
  }

  Step "Ручной запуск обеих версий javaw.exe: закрыты" {
    foreach ($path in @($script:Gamma, $script:Delta)) {
      $p = Start-TestApp $path
      [void](Assert-ClosedFast $p "ручной запуск $path после «Запретить»")
    }
    Invoke-TestGuard "foreground"
    $script:FgOverride = $false
  }

  Write-Log "S78: новая версия javaw.exe того же издателя вошла в «Minecraft» сама, её время в строке группы; «Запретить» закрыл всех участников с плашкой «Minecraft»"
}
