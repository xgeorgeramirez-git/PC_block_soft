# S67. Последний отчёт телефону перед выключением и сном (FR-40, D-119, протокол связи 1.6, раздел 7).
# Сервер связи pcblock-relay.exe на раннере (127.0.0.1:18080), тестовый телефон remote-phone.exe. Часы ядра идут
# в 60 раз быстрее и стоят на паузе (Start-Child): остаток не меняется, пока идёт проверка.
# Дано: телефон привязан (как S55), ребёнок на компьютере, остаток 1 ч 10 мин (лимит дня подбирается так, чтобы
# после настройки осталось 70 полных минут: часы ×60 успевают уйти на секунды до паузы).
# Когда: службу останавливают так же, как при выключении Windows (Stop-Service: Stop, Shutdown и PreShutdown
# диспетчера служб — один обработчик h.stop(), winhost/service_windows.go). Тогда: до остановки сервер связи
# получил отчёт с power=off и временем остановки (тестовый телефон: «power: off HH:MM»), остаток в нём 1 ч 10 мин —
# то же число, что у службы (PL-92). Служба при установке получила срок PRESHUTDOWN 20 с (П1-14).
# Когда: сервер связи принимает соединения, но не отвечает (TcpListener без ответа на том же порту), службу снова
# останавливают. Тогда: остановка не дольше обычной (первая остановка) + 5,5 с (последний отчёт ждёт не больше 5 с).
# Когда: служба запущена, на связи, тестовое событие ухода в сон (TestPower suspend). Тогда: «power: sleep HH:MM»
# (в сеансе раннера есть вошедший пользователь: это сон, а не «выключен», R-10); выход из сна (TestPower resume) —
# обычный отчёт без power.
$ErrorActionPreference = "Stop"
. (Join-Path $PSScriptRoot "common.ps1")

$script:Silent = $null

# Ждёт отчёт телефону не старше AfterMs с признаком питания Power ("" — без признака); возвращает вывод status.
function Wait-PowerReport([int64]$AfterMs, [string]$Power, [double]$Seconds, [string]$What) {
  Wait-Until {
    $script:LastPhoneStatus = (Invoke-Phone @("status")).Result
    $st = $script:LastPhoneStatus
    $st.report -and [int64]$st.reportTs -ge $AfterMs -and [string]$st.power -eq $Power
  } $Seconds "отчёт телефону: $What" 1000
  return $script:LastPhoneStatus
}

function Format-Hm([int64]$Ms) { return [DateTimeOffset]::FromUnixTimeMilliseconds($Ms).ToLocalTime().ToString("HH:mm") }

Invoke-Scenario "S67" "Последний отчёт телефону: «Компьютер выключен», недоступный сервер, «Компьютер спит»" {
  Initialize-Scenario 60
  try {
    Step "Имитация ввода доходит до сеанса" {
      Test-InputSim
    }

    Step "Установщик задал службе срок PRESHUTDOWN 20 с (П1-14)" {
      $k = "HKLM:\SYSTEM\CurrentControlSet\Services\$($script:ServiceName)"
      $v = (Get-ItemProperty -LiteralPath $k -Name PreshutdownTimeout -ErrorAction SilentlyContinue).PreshutdownTimeout
      Write-Log "PreshutdownTimeout службы: $v мс"
      Assert-That ([int64]$v -eq 20000) "Срок PRESHUTDOWN службы $v мс, ждали 20000 (--install-service, setPreshutdownTimeout)"
    }

    Step "Настройка: остаток 1 ч 10 мин, часы на паузе; телефон привязан" {
      Start-Child 70
      $st = Get-Status
      $used = [int64]$st.usedS
      $limitMin = 70 + [int][math]::Ceiling($used / 60.0)
      if ($limitMin -ne 70) {
        Use-Parent {
          $id = Get-ChildId
          $ls = @(1..7 | ForEach-Object { New-DayLimit $_ $limitMin })
          Assert-Reply (Send-Parent "SaveLimits" @{ childId = $id; limits = $ls }) "SaveLimits $limitMin мин"
        }
      }
      $st = Get-Status
      $script:LeftS = [int64]$st.remainingS
      Write-Log "Использовано до паузы $used с, лимит дня $limitMin мин, остаток $($script:LeftS) с"
      Assert-That ([math]::Floor($script:LeftS / 60) -eq 70) "Остаток $($script:LeftS) с, ждали 70 полных минут (1 ч 10 мин)"
      $script:ChildId = Connect-Phone "Pixel-S67"
      $since = [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds()
      Wait-Until { $script:Ch = Get-ReportChild $script:ChildId $since; $null -ne $script:Ch } 75 "отчёт телефону после привязки" 1000
      Write-Log "Обычный отчёт: остаток $($script:Ch.leftSec) с, power='$($script:LastPhoneStatus.power)'"
      Assert-That ([int64]$script:Ch.leftSec -eq $script:LeftS) "Остаток в отчёте $($script:Ch.leftSec) с, у службы $($script:LeftS) с (часы на паузе, одно число)"
      Assert-That ([string]$script:LastPhoneStatus.power -eq "") "Обычный отчёт с признаком питания '$($script:LastPhoneStatus.power)'"
    }

    Step "Остановка службы как при выключении: отчёт «выключен» с временем остановки и остатком 1 ч 10 мин" {
      $from = [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds()
      $script:NormalStopS = Stop-ServiceAsShutdown
      $to = [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds()
      $st = Wait-PowerReport $from "off" 15 "power=off после остановки службы"
      $ch = @(List $st.children) | Where-Object { [int64]$_.id -eq $script:ChildId } | Select-Object -First 1
      Write-Log "Отчёт после остановки: power=$($st.power) powerAt=$($st.powerAt) powerMs=$($st.powerMs) reportTs=$($st.reportTs), остаток $($ch.leftSec) с; журнал службы: $(Get-FinalReportLog)"
      Assert-That ([int64]$st.powerMs -ge $from - 1000 -and [int64]$st.powerMs -le $to + 1000) "Время «выключен» $($st.powerMs) вне остановки службы $from…$to"
      Assert-That ([string]$st.powerAt -eq (Format-Hm ([int64]$st.powerMs))) "power at «$($st.powerAt)», по powerMs $(Format-Hm ([int64]$st.powerMs))"
      Assert-That ($null -ne $ch) "Ребёнка $($script:ChildId) нет в последнем отчёте"
      Assert-That ([int64]$ch.leftSec -eq $script:LeftS) "Остаток в последнем отчёте $($ch.leftSec) с, у службы было $($script:LeftS) с (1 ч 10 мин)"
      Assert-That ([math]::Floor([int64]$ch.leftSec / 60) -eq 70) "Остаток в последнем отчёте $($ch.leftSec) с, ждали 1 ч 10 мин"
      $h = Invoke-Phone @("status", "-human")
      Write-Log "Телефон видит: код $($h.Code)"
    }

    Step "Сервер связи принимает соединения, но молчит: остановка службы не дольше обычной + 5,5 с" {
      Start-PcbService
      $v = Use-Parent { Wait-RemoteState "online" 60 }
      Write-Log "Связь после запуска: $(Format-Remote $v)"
      Stop-Relay
      $script:Silent = [System.Net.Sockets.TcpListener]::new([System.Net.IPAddress]::Loopback, $script:RelayPort)
      $script:Silent.Start(64) # соединения встают в очередь и не принимаются: запрос ушёл, ответа нет
      Write-Log "На 127.0.0.1:$($script:RelayPort) слушатель без ответа вместо сервера связи"
      Start-Sleep -Seconds 3
      $slow = Stop-ServiceAsShutdown
      Write-Log ("Остановка: обычная {0:N1} с, с молчащим сервером {1:N1} с; журнал службы: {2}" -f $script:NormalStopS, $slow, (Get-FinalReportLog 4))
      Assert-That ($slow -le $script:NormalStopS + 5.5) ("Остановка с молчащим сервером {0:N1} с, обычная {1:N1} с: дольше чем на 5,5 с" -f $slow, $script:NormalStopS)
      $script:Silent.Stop()
      $script:Silent = $null
    }

    Step "Уход в сон (TestPower suspend): «power: sleep HH:MM»; выход из сна — обычный отчёт" {
      Start-Relay
      Start-PcbService
      $v = Use-Parent { Wait-RemoteState "online" 60 }
      $since = [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds()
      [void](Wait-PowerReport $since "" 75 "обычный отчёт после запуска службы")
      $from = [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds()
      Invoke-TestPower "suspend"
      $to = [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds()
      $st = Wait-PowerReport $from "sleep" 15 "power=sleep после ухода в сон"
      Write-Log "Отчёт после ухода в сон: power=$($st.power) powerAt=$($st.powerAt) powerMs=$($st.powerMs); журнал службы: $(Get-FinalReportLog 4)"
      Assert-That ([int64]$st.powerMs -ge $from - 1000 -and [int64]$st.powerMs -le $to + 1000) "Время «спит» $($st.powerMs) вне события $from…$to"
      Assert-That ([string]$st.powerAt -eq (Format-Hm ([int64]$st.powerMs))) "power at «$($st.powerAt)», по powerMs $(Format-Hm ([int64]$st.powerMs))"
      Assert-That ([string]$st.power -ne "off") "В сеансе раннера есть пользователь, а отчёт «выключен»"
      # После последнего отчёта обычные отчёты до выхода из сна не идут (П1-6): сервер держит отчёт «спит».
      Start-Sleep -Seconds 12
      $again = (Invoke-Phone @("status")).Result
      Assert-That ([string]$again.power -eq "sleep") "Через 12 с после ухода в сон отчёт без «спит»: power='$($again.power)' reportTs=$($again.reportTs)"
      $resume = [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds()
      Invoke-TestPower "resume"
      $st = Wait-PowerReport $resume "" 20 "обычный отчёт после выхода из сна"
      Write-Log "После выхода из сна: отчёт $($st.reportTs) без power, на связи $($st.online)"
    }
  } catch {
    Write-RelayLog
    throw
  } finally {
    if ($script:Silent) { try { $script:Silent.Stop() } catch {} }
    Stop-Relay
  }

  Write-Log "S67: остановка службы — отчёт «выключен» с временем и остатком 1 ч 10 мин, молчащий сервер не задерживает остановку больше 5,5 с, сон — «спит», после сна — обычный отчёт"
}
