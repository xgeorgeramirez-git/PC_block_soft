# S76. Ждущее действие телефона с прошедшим сроком не выполняется; лимиты по устаревшей загрузке не перезаписывают
# правила компьютера (FR-49, FR-48, протокол связи 1.7, разделы 3, 5е, 5ж).
# Сервер связи pcblock-relay.exe на раннере (127.0.0.1:18080), тестовый телефон remote-phone.exe: «+15» с -exp через
# 1 мин (holdUntilMs = exp: сервер держит его до этого срока), rules-set с -hold по правилам прошлого rules-get.
# Часы ядра обычные (ClockSpeed=1, понедельник 19.10.2026 15:00).
# Дано: как S74 (телефон привязан, Миша, лимит 10 ч на каждый день), телефон загрузил лимиты (rules-get, версии).
# Лимиты в окне родителя меняются (пн 2 ч) до остановки службы (Ruling T9-1: окно работает через службу и при
# остановленной службе ничего не сохраняет; телефон при этом остаётся с версией правил до изменения — то же, что
# «изменили на компьютере, пока он ждал»). Служба остановлена. Когда: телефон отправляет «+15» со сроком через 1 мин
# и лимиты (пн 1 ч 30 мин) с версией до изменения; служба запускается, когда срок «+15» прошёл.
# Тогда: «+15» не применяется — сервер удалил его в срок (отмена после срока — не найдено и не «уже у компьютера»;
# телефон пишет «Не выполнено: компьютер не включали»), доп. время 0, журнала нет, итога в отчёте нет; лимиты с
# телефона не записаны: итог в отчёте — не выполнено, changed («Не выполнено: правила изменились на компьютере»),
# правила из окна остались (пн 2 ч), журнала «лимиты изменены с телефона» нет.
# Журнал читается только через Use-Parent (Ruling 19).
$ErrorActionPreference = "Stop"
. (Join-Path $PSScriptRoot "common.ps1")

function Get-Card { return @(List (Get-Today).children)[0] }

function Get-ChildLimits {
  $r = Send-Parent "GetChildRules" @{ childId = $script:ChildId }
  Assert-Reply $r "GetChildRules"
  return @(List $r.payload.limits)
}

# Лимиты окна как запрос SaveLimits; Edit — правка одного дня (получает хэш-таблицу дня), как S69.
function ConvertTo-LimitList($Limits, [int]$Weekday = 0, [scriptblock]$Edit = $null) {
  return @($Limits | ForEach-Object {
      $d = @{ weekday = [int]$_.weekday; totalMin = [int]$_.totalMin; unlimited = [bool]$_.unlimited
        gamesMin = [int]$_.gamesMin; gamesUnlimited = [bool]$_.gamesUnlimited; videoMin = [int]$_.videoMin; videoUnlimited = [bool]$_.videoUnlimited }
      if ($Edit -and $d.weekday -eq $Weekday) { & $Edit $d }
      $d
    })
}

function Get-Day($Limits, [int]$Weekday) { return @($Limits | Where-Object { [int]$_.weekday -eq $Weekday })[0] }

Invoke-Scenario "S76" "Ждущее «+15» с прошедшим сроком не выполняется; лимиты по старой загрузке — «правила изменились»" {
  Initialize-Scenario 1
  try {
    Step "Настройка: ребёнок «Миша», лимит 10 ч на каждый день; телефон привязан и загрузил лимиты" {
      Invoke-Setup 600 $script:MySid "Миша"
      $script:ChildId = Connect-Phone "Pixel-S76"
      $r = Invoke-Phone @("rules-get", "-child", "$($script:ChildId)")
      Assert-That ($r.Code -eq 0 -and $r.Result.ok -and $r.Result.rules) "rules-get: код $($r.Code), $($r.Result | ConvertTo-Json -Compress -Depth 6)"
      $script:LimitsVer = [string]$r.Result.rules.limitsVer
      Assert-That ([int](Get-Day @(List $r.Result.rules.limits) 1).totalMin -eq 600 -and $script:LimitsVer) "Понедельник у телефона не 10 ч или нет версии: $($r.Result.rules | ConvertTo-Json -Compress -Depth 6)"
    }

    Step "Окно родителя меняет лимит Миши (пн 2 ч); телефон остаётся с версией до изменения" {
      Use-Parent {
        $ls = Get-ChildLimits
        Assert-Reply (Send-Parent "SaveLimits" @{ childId = $script:ChildId; limits = (ConvertTo-LimitList $ls 1 { param($d) $d.totalMin = 120 }) }) "SaveLimits пн 120 мин"
        Assert-That ([int](Get-Day (Get-ChildLimits) 1).totalMin -eq 120) "Окно не сохранило пн 120 мин"
      }
    }

    Step "Служба остановлена: компьютер не на связи" {
      [void](Stop-ServiceAsShutdown)
    }

    Step "«+15» со сроком через 1 мин и лимиты (пн 1 ч 30 мин) по старой версии: оба «ждёт»" {
      $script:PlusExp = [DateTimeOffset]::UtcNow.AddMinutes(1).ToUnixTimeMilliseconds()
      $r = Invoke-Phone @("cmd", "-child", "$($script:ChildId)", "-delta", "15", "-hold", "-exp", "$($script:PlusExp)")
      Assert-That ($r.Code -eq 0 -and $r.Result.queued -eq $true -and -not $r.Result.ok -and [string]$r.Result.holdId -and [int64]$r.Result.exp -eq $script:PlusExp) "«+15» со сроком через 1 мин: код $($r.Code), $($r.Result | ConvertTo-Json -Compress), ждали queued с exp $($script:PlusExp)"
      $script:Plus = $r.Result
      $hold = @("-hold")
      $mid = [DateTimeOffset]::new([DateTime]::Today.AddDays(1)).ToUnixTimeMilliseconds()
      $now = [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds()
      if ($mid - $now -lt 20 * 60 * 1000) {
        $hold += @("-exp", "$($now + 3 * 3600 * 1000)")
        Write-Log "До полуночи меньше 20 мин: срок лимитов — через 3 ч"
      }
      $l = Invoke-Phone (@("rules-set", "-child", "$($script:ChildId)", "-limit", "1:total=90", "-only", "limits") + $hold)
      Assert-That ($l.Code -eq 0 -and $l.Result.queued -eq $true -and -not $l.Result.ok -and [string]$l.Result.holdId -and [string]$l.Result.id) "Лимиты при выключенном компьютере: код $($l.Code), $($l.Result | ConvertTo-Json -Compress -Depth 3), ждали queued с holdId и id"
      $script:Rules = $l.Result
    }

    Step "Срок «+15» прошёл: сервер его удалил (отмена — не найдено, не «уже у компьютера»)" {
      $wait = ($script:PlusExp - [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds()) / 1000 + 5
      if ($wait -gt 0) { Start-Sleep -Seconds ([int][math]::Ceiling($wait)) }
      $c = Invoke-Phone @("cancel", "-hold-id", [string]$script:Plus.holdId)
      Assert-That ($c.Code -eq 0 -and $c.Result.canceled -eq $false -and -not $c.Result.handed) "Отмена «+15» после срока: код $($c.Code), $($c.Result | ConvertTo-Json -Compress), ждали canceled false без handed (сервер удалил его в срок)"
    }

    Step "Служба запущена: лимиты — не выполнено (changed), правила окна остались; «+15» не применён" {
      Start-PcbService
      $lid = [string]$script:Rules.id
      Wait-Until {
        $script:St = (Invoke-Phone @("status")).Result
        @(@(List $script:St.acts) | Where-Object { [string]$_.id -eq $lid }).Count -eq 1
      } 75 "итог лимитов с телефона в отчёте" 1000
      $acts = @(List $script:St.acts)
      Write-Log "Отчёт: held $($script:St.held), acts $($acts | ConvertTo-Json -Compress -Depth 3)"
      $a = @($acts | Where-Object { [string]$_.id -eq $lid })[0]
      Assert-That ([string]$a.state -eq "failed" -and [string]$a.error -eq "changed" -and [string]$a.op -eq "rulesSet") "Итог лимитов: $($a | ConvertTo-Json -Compress), ждали failed с error changed (правила изменились на компьютере)"
      $p = @($acts | Where-Object { [string]$_.id -eq [string]$script:Plus.id })
      Assert-That ($p.Count -eq 0) "Итог «+15» с прошедшим сроком в отчёте: $($p | ConvertTo-Json -Compress) (сервер не должен был его выдать)"
      Use-Parent {
        $mon = Get-Day (Get-ChildLimits) 1
        Assert-That ([int]$mon.totalMin -eq 120 -and -not $mon.unlimited) "Понедельник в окне $($mon.totalMin) мин, ждали 120 (правила окна не перезаписаны)"
        Assert-That ((Find-Events 'лимиты изменены с телефона').Count -eq 0) "Лимиты с телефона в журнале: $(Format-Events)"
        $c = Get-Card
        Assert-That ([int]$c.extraMin -eq 0) "Доп. время $($c.extraMin) мин, ждали 0 («+15» с прошедшим сроком не выполняется)"
        Assert-That ((Find-Events 'вы добавили 15 мин с телефона').Count -eq 0) "«+15» с прошедшим сроком в журнале: $(Format-Events)"
      }
      $st = Get-Status
      Write-Log "Сегодня (пн): лимит $($st.limitS) с"
      Assert-That ([int64]$st.limitS -eq 7200) "Лимит сегодня $($st.limitS) с, ждали 7200 (пн 2 ч из окна)"
    }
  } catch {
    Write-RelayLog
    throw
  } finally {
    Stop-Relay
  }

  Write-Log "S76: «+15» с прошедшим сроком сервер удалил, компьютер его не выполнил; лимиты по старой версии — «правила изменились», правила окна остались"
}
