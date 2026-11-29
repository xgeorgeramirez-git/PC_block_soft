# S68. Сообщение ждёт выключенный компьютер и ребёнка до конца дня (FR-41, D-120, протокол связи 1.6, разделы 3 и 5а).
# Сервер связи pcblock-relay.exe на раннере (127.0.0.1:18080, папка данных сохраняется: held.json переживает
# перезапуск), тестовый телефон remote-phone.exe: сообщение со сроком exp — ближайшая местная полночь, holdUntilMs = exp.
# Часы ядра на паузе (Start-Child): сообщения живут по настоящим часам. Ввод не имитируется: «заблокирован» ставит
# TestSession lock, а свежий ввод снял бы признак (resetLockBySample).
# Дано: телефон привязан (как S55), служба остановлена (компьютер не на связи). Когда: «Пора ужинать», затем «+15».
# Тогда: сообщение «принято» (queued, «Ждёт: компьютер не в сети»), «+15» — отказ pc_offline (команды не копятся).
# Через 2 мин служба запускается, ребёнка нет на экране (сеанс помечен заблокированным TestSession lock сразу после
# запуска; сервер связи на эти секунды остановлен, чтобы сообщение не пришло раньше пометки — Ruling S68-1).
# Тогда: отметка queued («Отправлено»), сообщение не показано; «+15» применяется. Ребёнок входит (TestSession
# logon) — окно «Сообщение от родителя», отметка shown («Доставлено»), «Понял» — read.
# Сообщение с номером меньше уже применённой команды (-seq 1) принимается и показывается (R-2). Сообщение со
# сроком «конец вчерашнего дня» (-exp вчерашняя полночь, -hold-until завтра) — отказ expired, отметка expired
# («Не доставлено»), не показано, журнала нет. В журнале «Тест: сообщение с телефона: «Пора ужинать»» один раз.
# Снимок: s68-note-after-logon.png.
$ErrorActionPreference = "Stop"
. (Join-Path $PSScriptRoot "common.ps1")

function Get-NoteRow([string]$Id) {
  $r = (Invoke-Phone @("notes")).Result
  return @(List $r.notes) | Where-Object { $_.id -eq $Id } | Select-Object -First 1
}

function Wait-NoteState([string]$Id, [string]$State, [double]$Seconds) {
  Wait-Until { $n = Get-NoteRow $Id; $script:LastNoteState = if ($n) { [string]$n.state } else { "" }; $script:LastNoteState -eq $State } $Seconds "отметка '$State' у сообщения $Id в отчёте телефону" 1000
  Write-Log "Отметка «$State» у сообщения $Id через $([math]::Round($script:WaitElapsed, 1)) с"
}

Invoke-Scenario "S68" "Сообщение ждёт выключенный компьютер и ребёнка до конца дня; истёкшее не показано" {
  Initialize-Scenario 60
  try {
    Step "Настройка: лимит 10 ч, часы на паузе, без имитации ввода; телефон привязан" {
      Start-Child 600 $false
      $script:ChildId = Connect-Phone "Pixel-S68"
    }

    Step "Служба остановлена: компьютер не на связи" {
      [void](Stop-ServiceAsShutdown)
    }

    $script:Id1 = ""
    Step "«Пора ужинать»: сервер принял и держит (queued), «+15» — отказ «не на связи»" {
      $noteArgs = @("note", "-child", "$($script:ChildId)", "-text", "Пора ужинать", "-show", "0")
      $mid = [DateTimeOffset]::new([DateTime]::Today.AddDays(1)).ToUnixTimeMilliseconds()
      $now = [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds()
      if ($mid - $now -lt 20 * 60 * 1000) {
        # До местной полуночи меньше 20 мин: срок по умолчанию наступил бы посреди сценария.
        $noteArgs += @("-exp", "$($now + 3 * 3600 * 1000)")
        Write-Log "До полуночи меньше 20 мин: срок сообщения — через 3 ч"
      }
      $r = Invoke-Phone $noteArgs
      Write-Log "Ответ телефону через $($r.Result.ms) мс: $($r.Result | ConvertTo-Json -Compress)"
      Assert-That ($r.Code -eq 0 -and $r.Result.queued -eq $true -and -not $r.Result.ok) "Сообщение при выключенном компьютере: код $($r.Code), $($r.Result | ConvertTo-Json -Compress), ждали queued"
      Assert-That ([int64]$r.Result.exp -gt $now) "Срок сообщения $($r.Result.exp) не в будущем"
      $script:Id1 = [string]$r.Result.id
      $script:Sent = [Diagnostics.Stopwatch]::StartNew()
      $c = Invoke-Phone @("cmd", "-child", "$($script:ChildId)", "-delta", "15")
      Assert-That ($c.Code -eq 1 -and [string]$c.Result.error -eq "pc_offline") "«+15» при выключенном компьютере: код $($c.Code), $($c.Result | ConvertTo-Json -Compress), ждали pc_offline"
    }

    Step "Через 2 мин служба запущена, ребёнка нет на экране: отметка queued, сообщение не показано" {
      $left = 120 - $script:Sent.Elapsed.TotalSeconds
      if ($left -gt 0) { Start-Sleep -Seconds ([int][math]::Ceiling($left)) }
      Stop-Relay
      Start-PcbService -NoSessionParts
      Wait-Until { try { (Send-Pcb "TestSession" @{ event = "lock"; sessionId = [int]$script:MySession }).ok } catch { Close-PipeConn; $false } } 20 "TestSession lock сеанса раннера"
      Write-Log "Сеанс $($script:MySession) помечен заблокированным (TestSession lock)"
      Start-Relay
      Wait-SessionParts
      Wait-NoteState $script:Id1 "queued" 90
      Start-Sleep -Seconds 4
      $g = Get-GuardState
      Assert-That ([string]$g.noteId -ne $script:Id1) "Сообщение показано, пока ребёнка нет на экране: $(Format-GuardState $g)"
      Assert-That ((Get-NoteRow $script:Id1).state -eq "queued") "Отметка сообщения сменилась без ребёнка на экране: $((Get-NoteRow $script:Id1).state)"
    }

    Step "«+15» после запуска применена; сообщение по-прежнему ждёт" {
      $c = Invoke-Phone @("cmd", "-child", "$($script:ChildId)", "-delta", "15")
      Assert-That ($c.Code -eq 0 -and $c.Result.ok) "«+15» после запуска: код $($c.Code), $($c.Result | ConvertTo-Json -Compress)"
      $script:LastCmdSeq = [int64]$c.Result.seq
      Use-Parent {
        $card = @(List (Get-Today).children)[0]
        Assert-That ([int]$card.extraMin -eq 15) "Доп. время $($card.extraMin) мин, ждали 15"
      }
      Assert-That ((Get-NoteRow $script:Id1).state -eq "queued") "После «+15» отметка $((Get-NoteRow $script:Id1).state), ждали queued (не отклонено как старое)"
    }

    Step "Ребёнок входит (TestSession logon): «Сообщение от родителя», shown, «Понял» — read" {
      Send-SessionEvent "logon"
      $g = Wait-GuardState { param($s) $s.noteId -eq $script:Id1 } 15 "окно «Сообщение от родителя» после входа"
      Assert-That ([string]$g.note -eq "Пора ужинать") "Текст «$($g.note)», ждали «Пора ужинать»"
      Wait-NoteState $script:Id1 "shown" 20
      Start-Sleep -Milliseconds 700
      Save-Screen "s68-note-after-logon"
      Invoke-GuardClick "noteOk"
      [void](Wait-GuardState { param($s) -not $s.noteId } 5 "окно сообщения закрыто «Понял»")
      Wait-NoteState $script:Id1 "read" 15
    }

    Step "Номер меньше уже применённой команды (-seq 1): принято и показано (R-2)" {
      $r = Invoke-Phone @("note", "-child", "$($script:ChildId)", "-text", "Проверка номера", "-show", "10", "-seq", "1")
      Assert-That ($r.Code -eq 0 -and $r.Result.ok) "Сообщение с seq 1 после команды seq $($script:LastCmdSeq): код $($r.Code), $($r.Result | ConvertTo-Json -Compress)"
      $id = [string]$r.Result.id
      [void](Wait-GuardState { param($s) $s.noteId -eq $id } 10 "сообщение с seq 1 показано")
      Wait-NoteState $id "shown" 15
      [void](Wait-GuardState { param($s) -not $s.noteId } 20 "сообщение на 10 с закрылось само")
    }

    Step "Срок «конец вчерашнего дня»: отказ expired, «Не доставлено», не показано, журнала нет" {
      $exp = [DateTimeOffset]::new([DateTime]::Today).ToUnixTimeMilliseconds()
      $hold = [DateTimeOffset]::UtcNow.AddHours(12).ToUnixTimeMilliseconds()
      $r = Invoke-Phone @("note", "-child", "$($script:ChildId)", "-text", "Вчерашнее сообщение", "-show", "0", "-exp", "$exp", "-hold-until", "$hold")
      Assert-That ($r.Code -eq 2 -and -not $r.Result.ok -and [string]$r.Result.error -eq "expired") "Сообщение со вчерашним сроком: код $($r.Code), $($r.Result | ConvertTo-Json -Compress), ждали отказ expired"
      $id = [string]$r.Result.id
      Wait-NoteState $id "expired" 30
      $sw = [Diagnostics.Stopwatch]::StartNew()
      while ($sw.Elapsed.TotalSeconds -lt 5) {
        $g = Get-GuardState
        Assert-That ([string]$g.noteId -ne $id) "Истёкшее сообщение показано: $(Format-GuardState $g)"
        Start-Sleep -Milliseconds 300
      }
    }

    Step "Журнал родителя: «сообщение с телефона: «Пора ужинать»» один раз, истёкшего нет" {
      Use-Parent {
        Write-Log "Журнал: $((Get-Events | Where-Object { $_.text -match 'сообщение с телефона' } | ForEach-Object { $_.text }) -join ' | ')"
        $n = @(Find-Events 'сообщение с телефона: «Пора ужинать»').Count
        Assert-That ($n -eq 1) "Записей «сообщение с телефона: «Пора ужинать»»: $n, ждали одну"
        $late = @(Find-Events 'Вчерашнее сообщение').Count
        Assert-That ($late -eq 0) "Истёкшее сообщение в журнале: $late записей"
      }
    }
  } catch {
    Write-RelayLog
    throw
  } finally {
    Stop-Relay
  }

  Write-Log "S68: сообщение при выключенном компьютере принято и дождалось входа ребёнка, «+15» после запуска применена, номер меньше команды не мешает, истёкшее не показано"
}
