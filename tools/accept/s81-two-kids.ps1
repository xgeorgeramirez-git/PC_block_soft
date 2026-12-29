# S81. Два ребёнка с одного телефона (ТЗ FR-40…FR-43, FR-47, S81; раунд 0.8.9, FB-56).
# Второй ребёнок — учётка pcbtest (New-TestUser): в сеанс она не входит, правила и команды от этого не зависят.
# Дано: первичная настройка с двумя детьми «Маша» (сеанс раннера) и «Петя» (pcbtest), телефон привязан один раз.
# Когда: телефон читает отчёт. Тогда: оба ребёнка, у каждого свой остаток.
# Когда: «+15», «Добавить в копилку», «Выключить перерывы», лимит — по очереди каждому. Тогда: меняется только тот, кому
#   послано, у второго всё прежнее; журнал называет нужного ребёнка; несуществующий ребёнок — отказ no_child.
$ErrorActionPreference = "Stop"
. (Join-Path $PSScriptRoot "common.ps1")

function Get-Card([int64]$Id) { return @(List (Get-Today).children) | Where-Object { [int64]$_.childId -eq $Id } | Select-Object -First 1 }

# Всё, что меняют команды телефона, одной строкой: доп. время, копилка, перерывы, лимит понедельника.
function Get-KidState([int64]$Id) {
  $c = Get-Card $Id
  $r = Send-Parent "GetChildRules" @{ childId = $Id }
  Assert-Reply $r "GetChildRules $Id"
  $mon = @(List $r.payload.limits) | Where-Object { [int]$_.weekday -eq 1 } | Select-Object -First 1
  return "доп=$($c.extraMin) копилка=$($c.bonusBalance) перерывы=$($r.payload.break.enabled) пн=$($mon.totalMin)"
}

function Invoke-PhoneOk([string[]]$ArgList) {
  $r = Invoke-Phone $ArgList
  Assert-That ($r.Code -eq 0 -and $r.Result.ok) "$($ArgList -join ' '): код $($r.Code), $($r.Result | ConvertTo-Json -Compress -Depth 6)"
  return $r
}

# Команда одному ребёнку: у него стало $Want, у другого осталось как было.
function Assert-OnlyOne([string]$What, [int64]$Id, [int64]$Other, [string]$Want, [string[]]$ArgList) {
  $before = Use-Parent { Get-KidState $Other }
  [void](Invoke-PhoneOk $ArgList)
  $got = Use-Parent { Get-KidState $Id }
  $after = Use-Parent { Get-KidState $Other }
  Write-Log "$What`: ребёнок $Id — $got; ребёнок $Other — $after"
  Assert-That ($got -eq $Want) "$What`: у ребёнка $Id «$got», ждали «$Want»"
  Assert-That ($after -eq $before) "$What`: изменился и ребёнок $Other`: было «$before», стало «$after»"
}

Invoke-Scenario "S81" "Два ребёнка с одного телефона: отчёт и команды каждому отдельно" {
  Initialize-Scenario 60
  try {
    Step "Первичная настройка с двумя детьми, перерывы включены у обоих, телефон привязан" {
      $sid = New-TestUser
      $kids = @(
        @{ sid = $script:MySid; name = "Маша"; limits = @(1..7 | ForEach-Object { New-DayLimit $_ 120 }) },
        @{ sid = $sid; name = "Петя"; limits = @(1..7 | ForEach-Object { New-DayLimit $_ 90 }) })
      Assert-Reply (Send-Pcb "Setup" @{ password = $script:ParentPassword; children = $kids }) "Первичная настройка с двумя детьми"
      Suspend-Clock
      Wait-SessionParts
      Use-Parent {
        $cards = @(List (Get-Today).children)
        Assert-That ($cards.Count -eq 2) "Детей в окне $($cards.Count), ждали двоих"
        $script:Masha = [int64](@($cards | Where-Object { $_.name -eq "Маша" })[0].childId)
        $script:Petya = [int64](@($cards | Where-Object { $_.name -eq "Петя" })[0].childId)
        foreach ($id in @($script:Masha, $script:Petya)) {
          Assert-Reply (Send-Parent "SaveLimits" @{ childId = $id; limits = @(); break = @{ enabled = $true; afterMin = 60; counts = "all"; warnMin = 5; restMin = 15; selfRestMin = 15; message = "" } }) "Перерывы ребёнка $id"
        }
      }
      [void](Connect-Phone "Pixel-S81")
    }

    Step "Отчёт телефону: оба ребёнка, у каждого своё имя, остаток и перерывы" {
      $since = [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds() - 1000
      Wait-Until { $script:Ch = Get-ReportChild $script:Petya $since; $null -ne $script:Ch } 75 "отчёт телефону со вторым ребёнком" 1000
      $all = @(List $script:LastPhoneStatus.children)
      Write-Log "Отчёт: $(($all | ForEach-Object { "$($_.id) $($_.name) осталось $($_.leftSec) перерывы $($_.breaks)" }) -join '; ')"
      Assert-That ($all.Count -eq 2) "В отчёте детей $($all.Count), ждали двоих"
      $m = @($all | Where-Object { [int64]$_.id -eq $script:Masha })[0]
      Assert-That ($m.name -eq "Маша" -and $script:Ch.name -eq "Петя") "Имена в отчёте: '$($m.name)', '$($script:Ch.name)'"
      Assert-Between ([int64]$m.leftSec) 7000 7200 "Остаток Маши, с"
      Assert-Between ([int64]$script:Ch.leftSec) 5300 5400 "Остаток Пети, с"
    }

    Step "Команды по очереди: меняется только тот ребёнок, которому послано" {
      $m = $script:Masha; $p = $script:Petya
      Assert-OnlyOne "+15 Пете" $p $m "доп=15 копилка=0 перерывы=True пн=90" @("cmd", "-child", "$p", "-delta", "15")
      Assert-OnlyOne "+30 Маше" $m $p "доп=30 копилка=0 перерывы=True пн=120" @("cmd", "-child", "$m", "-delta", "30")
      Assert-OnlyOne "копилка Пети" $p $m "доп=15 копилка=20 перерывы=True пн=90" @("bank", "-child", "$p", "-min", "20")
      Assert-OnlyOne "перерывы Маши выключены" $m $p "доп=30 копилка=0 перерывы=False пн=120" @("break-set", "-child", "$m", "-on", "false")
      [void](Invoke-PhoneOk @("rules-get", "-child", "$p"))
      Assert-OnlyOne "лимит Пети в понедельник" $p $m "доп=15 копилка=20 перерывы=True пн=60" @("rules-set", "-child", "$p", "-limit", "1:total=60", "-only", "limits")
    }

    Step "Несуществующий ребёнок — отказ, у детей ничего не изменилось" {
      $r = Invoke-Phone @("cmd", "-child", "999", "-delta", "15")
      Assert-That ($r.Code -eq 2 -and [string]$r.Result.error -eq "no_child") "Ребёнок 999: код $($r.Code), $($r.Result | ConvertTo-Json -Compress -Depth 6)"
      Use-Parent {
        Assert-That ((Get-KidState $script:Masha) -eq "доп=30 копилка=0 перерывы=False пн=120") "Маша изменилась: $(Get-KidState $script:Masha)"
        Assert-That ((Get-KidState $script:Petya) -eq "доп=15 копилка=20 перерывы=True пн=60") "Петя изменился: $(Get-KidState $script:Petya)"
        Write-Log "Журнал: $(Format-Events)"
        Assert-That (@(Find-Events '^Маша: перерывы на отдых выключены с телефона').Count -eq 1) "Журнал не назвал Машу: $(Format-Events)"
        Assert-That (@(Find-Events '^Петя: перерывы на отдых').Count -eq 0) "Журнал приписал выключение Пете: $(Format-Events)"
      }
    }
  } catch {
    Write-RelayLog
    throw
  } finally {
    Stop-Relay
    Remove-TestUser
  }

  Write-Log "S81: отчёт с двумя детьми, доп. время, копилка, перерывы и лимиты меняются только у выбранного ребёнка"
}
