# S75. «Отменить» ждущее действие телефона, пока компьютер его не забрал (FR-49, протокол связи 1.7, раздел 3
# phone/cancel).
# Сервер связи pcblock-relay.exe на раннере (127.0.0.1:18080), тестовый телефон remote-phone.exe: «+30» с -hold
# (exp и holdUntilMs — ближайшая местная полночь), cancel -hold-id. Часы ядра обычные (ClockSpeed=1).
# Дано: как S74 (телефон привязан, Миша), служба остановлена. Когда: телефон отправляет «+30», затем «Отменить» для
# него; служба запускается. Тогда: ответ отмены — «отменено» (canceled true); повторная отмена — не найдено
# (canceled false, не handed); после запуска службы (свежий отчёт телефону и ещё 15 с — опрос сервера прошёл) доп.
# время Миши не изменилось, журнал не пишется, в отчёте итога этого действия нет.
# Журнал читается только через Use-Parent (Ruling 19).
$ErrorActionPreference = "Stop"
. (Join-Path $PSScriptRoot "common.ps1")

function Get-Card { return @(List (Get-Today).children)[0] }

Invoke-Scenario "S75" "Отменённое ждущее действие телефона не выполняется после запуска компьютера" {
  Initialize-Scenario 1
  try {
    Step "Настройка: ребёнок «Миша», лимит 10 ч; телефон привязан" {
      Invoke-Setup 600 $script:MySid "Миша"
      $script:ChildId = Connect-Phone "Pixel-S75"
    }

    Step "Служба остановлена: компьютер не на связи" {
      [void](Stop-ServiceAsShutdown)
    }

    Step "«+30» ждёт компьютер (queued); «Отменить» — «отменено», повторная отмена — не найдено" {
      $hold = @("-hold")
      $mid = [DateTimeOffset]::new([DateTime]::Today.AddDays(1)).ToUnixTimeMilliseconds()
      $now = [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds()
      if ($mid - $now -lt 20 * 60 * 1000) {
        $hold += @("-exp", "$($now + 3 * 3600 * 1000)")
        Write-Log "До полуночи меньше 20 мин: срок «+30» — через 3 ч"
      }
      $r = Invoke-Phone (@("cmd", "-child", "$($script:ChildId)", "-delta", "30") + $hold)
      Assert-That ($r.Code -eq 0 -and $r.Result.queued -eq $true -and -not $r.Result.ok -and [string]$r.Result.holdId -and [string]$r.Result.id) "«+30» при выключенном компьютере: код $($r.Code), $($r.Result | ConvertTo-Json -Compress), ждали queued с holdId и id"
      $script:Held = $r.Result
      $c = Invoke-Phone @("cancel", "-hold-id", [string]$script:Held.holdId)
      Assert-That ($c.Code -eq 0 -and $c.Result.canceled -eq $true) "Отмена «+30» (holdId $($script:Held.holdId)): код $($c.Code), $($c.Result | ConvertTo-Json -Compress), ждали canceled true"
      $again = Invoke-Phone @("cancel", "-hold-id", [string]$script:Held.holdId)
      Assert-That ($again.Code -eq 0 -and $again.Result.canceled -eq $false -and -not $again.Result.handed) "Повторная отмена: код $($again.Code), $($again.Result | ConvertTo-Json -Compress), ждали canceled false без handed (на сервере его больше нет)"
    }

    Step "Служба запущена: свежий отчёт телефону, ещё 15 с — доп. время не изменилось, журнала нет, итога нет" {
      $since = [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds()
      Start-PcbService
      $st = Wait-PhoneReport $since 90 "первый отчёт после запуска службы"
      Write-Log "Отчёт после запуска: reportTs $($st.reportTs), held $($st.held), acts $(@(List $st.acts) | ConvertTo-Json -Compress -Depth 3)"
      Start-Sleep -Seconds 15
      Use-Parent {
        $c = Get-Card
        Assert-That ([int]$c.extraMin -eq 0) "После запуска доп. время $($c.extraMin) мин, ждали 0 (отменённое «+30» не выполняется)"
        $n = @(Find-Events 'вы добавили 30 мин с телефона').Count
        Assert-That ($n -eq 0) "Отменённое «+30» в журнале: $n записей; журнал: $(Format-Events)"
      }
      $st = (Invoke-Phone @("status")).Result
      $a = @(@(List $st.acts) | Where-Object { [string]$_.id -eq [string]$script:Held.id })
      Assert-That ($a.Count -eq 0) "Итог отменённого «+30» в отчёте: $($a | ConvertTo-Json -Compress)"
    }
  } catch {
    Write-RelayLog
    throw
  } finally {
    Stop-Relay
  }

  Write-Log "S75: «+30» отменено на сервере до выдачи, после запуска службы не выполнено и не записано в журнал"
}
