# S72. Остаток игр и видео в окне родителя и в отчёте телефону (8.3.2 п. 3, D-121, протокол связи 1.6, раздел 6).
# Часы ядра идут в 60 раз быстрее (минута ядра — секунда настоящего времени): час игры — около минуты. Тестовая
# программа game.exe — копия системной программы в папке WatchDir, «Игра» шагом мастера (как S12).
# Сервер связи pcblock-relay.exe на раннере (127.0.0.1:18080), тестовый телефон remote-phone.exe.
# Дано: лимит общий 4 ч, игры 1 ч, видео 30 мин; сыграно 1 ч (игра на переднем плане, пока игры не кончатся).
# Тогда: в карточке окна (GetToday) «Игры: время вышло» (gamesLeftS 0), «Видео и соцсети: осталось 30 мин из 30 мин»
# (videoLeftS 1800), общий остаток 3 ч (±1 мин часов ядра); в отчёте телефону gamesLeftSec 0, videoLeftSec 1800,
# leftSec — то же число, что у окна (PL-92). Когда: общий лимит «Без лимита». Тогда: в карточке общий без лимита,
# «Игры: время вышло»; в отчёте leftSec −1, gamesLeftSec 0.
# Снимки окна родителя «Сегодня» (смотрит visual-reviewer, «Игры: время вышло» красным, «Без общего лимита»):
# s72-today.png, s72-today-unlimited.png.
$ErrorActionPreference = "Stop"
. (Join-Path $PSScriptRoot "common.ps1")

function Get-Card { return @(List (Get-Today).children)[0] }

function Format-Card($c) {
  return "общий $($c.status.remainingS) с из $($c.status.limitS) (без лимита $($c.status.unlimited)); «$($c.gamesText)» gamesLeftS=$($c.gamesLeftS) gamesUsedS=$($c.gamesUsedS); «$($c.videoText)» videoLeftS=$($c.videoLeftS)"
}

Invoke-Scenario "S72" "Остаток игр и видео: «Игры: время вышло» в окне и у телефона, «Без общего лимита»" {
  Initialize-Scenario 60
  try {
    Step "Имитация ввода доходит до сеанса" {
      Test-InputSim
    }

    Step "Тестовая игра game.exe; лимит 4 ч, игры 1 ч, видео 30 мин, часы на паузе; телефон привязан" {
      $script:GamePath = New-TestApp "game"
      Start-Child 240 $true 60 @(@{ path = $script:GamePath; category = "games" }) 30
      Wait-ProgramsReady
      $st = Get-Status
      Assert-That ([int64]$st.gamesLimitS -eq 3600 -and [int64]$st.videoLimitS -eq 1800 -and [int64]$st.limitS -eq 14400) "Лимиты: общий $($st.limitS), игры $($st.gamesLimitS), видео $($st.videoLimitS) с; ждали 14400, 3600, 1800"
      $script:ChildId = Connect-Phone "Pixel-S72"
    }

    Step "Час игры: игры кончились, часы на паузе" {
      $script:Game = Start-TestApp $script:GamePath
      Start-Sleep -Seconds 2
      Set-TestForeground $script:Game
      Resume-Clock
      $st = Wait-Status { param($st) $st.closeGames } 150 "игры закрыты (closeGames)"
      Suspend-Clock
      $script:PausedAt = [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds()
      $st = Get-Status
      Write-Log "Игры кончились: остаток игр $($st.gamesRemainingS) с, видео $($st.videoRemainingS) с, общий $($st.remainingS) с; часы остановлены"
    }

    Step "Окно «Сегодня»: «Игры: время вышло», видео 30 мин из 30 мин, общий 3 ч; телефон — те же числа" {
      $card = Use-Parent { Get-Card }
      Write-Log "Карточка окна: $(Format-Card $card)"
      Assert-That ([string]$card.gamesText -eq "Игры: время вышло" -and [int64]$card.gamesLeftS -eq 0) "Игры в карточке: «$($card.gamesText)», gamesLeftS $($card.gamesLeftS); ждали «Игры: время вышло» и 0"
      Assert-That ([string]$card.videoText -eq "Видео и соцсети: осталось 30 мин из 30 мин" -and [int64]$card.videoLeftS -eq 1800) "Видео в карточке: «$($card.videoText)», videoLeftS $($card.videoLeftS)"
      Assert-Between ([int64]$card.status.remainingS) 10740 10860 "Общий остаток в карточке после часа игры, с (3 ч ±1 мин)"
      
      Wait-Until { $script:Ch = Get-ReportChild $script:ChildId $script:PausedAt; $null -ne $script:Ch } 75 "отчёт телефону после конца игр" 1000
      $ch = $script:Ch
      Write-Log "Отчёт телефону: leftSec=$($ch.leftSec) gamesLeftSec=$($ch.gamesLeftSec) gamesSec=$($ch.gamesSec) gamesLimSec=$($ch.gamesLimSec) videoLeftSec=$($ch.videoLeftSec) videoLimSec=$($ch.videoLimSec)"
      Assert-That ([int64]$ch.gamesLeftSec -eq 0) "gamesLeftSec в отчёте $($ch.gamesLeftSec), ждали 0 («Игры: время вышло»)"
      Assert-That ([int64]$ch.videoLeftSec -eq 1800) "videoLeftSec в отчёте $($ch.videoLeftSec), ждали 1800"
      Assert-That ([int64]$ch.leftSec -eq [int64]$card.status.remainingS) "Общий остаток: в отчёте $($ch.leftSec) с, в окне $($card.status.remainingS) с (одно число)"
      $h = Invoke-Phone @("status", "-human")
      Save-ParentWindow "s72-today" ""
    }

    Step "Общий лимит «Без лимита»: в окне без общего лимита и «Игры: время вышло», в отчёте leftSec −1" {
      $since = [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds()
      $card = Use-Parent {
        $r = Send-Parent "GetChildRules" @{ childId = $script:ChildId }
        Assert-Reply $r "GetChildRules"
        $ls = @(List $r.payload.limits | ForEach-Object {
            @{ weekday = [int]$_.weekday; totalMin = [int]$_.totalMin; unlimited = $true
              gamesMin = [int]$_.gamesMin; gamesUnlimited = [bool]$_.gamesUnlimited; videoMin = [int]$_.videoMin; videoUnlimited = [bool]$_.videoUnlimited }
          })
        Assert-Reply (Send-Parent "SaveLimits" @{ childId = $script:ChildId; limits = $ls }) "SaveLimits общий без лимита"
        Get-Card
      }
      Write-Log "Карточка без общего лимита: $(Format-Card $card)"
      Assert-That ($card.status.unlimited -eq $true) "Общий лимит в карточке не «без лимита»: $(Format-Card $card)"
      Assert-That ([string]$card.gamesText -eq "Игры: время вышло" -and [int64]$card.gamesLeftS -eq 0) "Игры без общего лимита: «$($card.gamesText)», gamesLeftS $($card.gamesLeftS)"
      Wait-Until { $script:Ch = Get-ReportChild $script:ChildId $since; $null -ne $script:Ch -and [int64]$script:Ch.leftSec -lt 0 } 75 "отчёт телефону без общего лимита (leftSec −1)" 1000
      Write-Log "Отчёт без общего лимита: leftSec=$($script:Ch.leftSec) gamesLeftSec=$($script:Ch.gamesLeftSec) videoLeftSec=$($script:Ch.videoLeftSec)"
      Assert-That ([int64]$script:Ch.gamesLeftSec -eq 0) "gamesLeftSec без общего лимита $($script:Ch.gamesLeftSec), ждали 0"
      Save-ParentWindow "s72-today-unlimited" ""
    }
  } catch {
    Write-RelayLog
    throw
  } finally {
    Stop-TestApps
    Stop-Relay
  }

  Write-Log "S72: «Игры: время вышло» и остаток видео в окне и в отчёте телефону одним числом, общий 3 ч, без общего лимита — leftSec −1"
}
