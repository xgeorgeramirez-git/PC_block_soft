package systray

import (
	"sync"
	"time"

	"pcblock/internal/core"
	"pcblock/internal/ipc"
)

// Сроки опроса службы значком.
const (
	// PollEvery — как часто значок спрашивает службу о состоянии ребёнка (FR-7: значок
	// появляется не позже 10 с, остаток обновляется заметно чаще минуты).
	PollEvery = 5 * time.Second
	// StaleAfter — через сколько без ответа службы цифры на значке считаются устаревшими:
	// «осталось 85» полчаса спустя после обрыва связи было бы неправдой.
	StaleAfter = 30 * time.Second
)

// Запасные подсказки паузы и «ограничения не действуют», если служба не прислала свою (те же
// слова, что у ipc).
const (
	tooltipPaused = "Пауза. Ограничения не действуют"
	tooltipSafe   = "Ограничения сейчас не действуют"
)

// Display — что показывает значок у часов.
type Display struct {
	Label   string   // надпись на значке; пустая у учётки не ребёнка и пока нет данных
	Status  Status   // цвет полосы мини-панели (прежний вид, П7)
	Tone    IconTone // цвет и знак значка у часов (ТЗ 8.2.1 п. 1)
	Tooltip string   // подсказка при наведении
}

// ceilMin переводит остаток в минуты единым правилом ядра (B-5): «осталось 5 с» показывает
// «1 мин», а не «0». То же правило применяет служба в ipc, поэтому значок и окно родителя
// не расходятся на минуту.
func ceilMin(seconds int) int {
	return core.RemainingMinutes(seconds)
}

// isPaused: ограничения не действуют без блокировки и без лимита (безопасный режим и учётка,
// ставшая администратором, R1).
func isPaused(st ipc.ChildStatus) bool {
	return st.Status == ipc.StatusSafe || st.Status == ipc.StatusAdmin
}

// isLocked: служба просит показать экран блокировки.
func isLocked(st ipc.ChildStatus) bool {
	return st.Lock != "" && st.Lock != ipc.LockNone
}

// DisplayFor собирает вид значка из состояния ребёнка. Надпись, цвет и подсказка считаются
// функциями format.go по числам службы; сами строки службы (Label, Tooltip) здесь не
// берутся, чтобы «1ч» вместо «85» при остатке от 100 минут решал только значок. К подсказке
// при идущем времени добавляются строки «Игры:» и «Видео:», если у ребёнка есть эти лимиты.
// Пауза, «ограничения не действуют» и запретные часы рисуются знаком без цифр (R-8);
// Status у паузы и запретных часов прежний (StatusNormal), полоса мини-панели не меняется (П7).
func DisplayFor(st ipc.ChildStatus) Display {
	switch st.Status {
	case ipc.StatusNotChild:
		return Display{Status: StatusNotChild, Tone: ToneNotChild, Tooltip: TrayTooltip(0, 0, false, false, true)}
	case ipc.StatusPaused:
		return Display{Status: StatusNormal, Tone: TonePause, Tooltip: orText(st.Tooltip, tooltipPaused)}
	case ipc.StatusForbidden:
		return Display{Status: StatusNormal, Tone: ToneForbidden, Tooltip: orText(st.Tooltip, core.ReasonForbidden)}
	case ipc.StatusSafe, ipc.StatusAdmin:
		return Display{Status: StatusPaused, Tone: TonePause, Tooltip: orText(st.Tooltip, tooltipSafe)}
	case ipc.StatusOK, ipc.StatusLow, ipc.StatusTimeUp, ipc.StatusBypass, ipc.StatusUnlimited:
	default:
		return waitingDisplay(tooltipWaiting) // пустой или незнакомый ответ: цифр не выдумываем
	}
	locked := isLocked(st)
	remMin := ceilMin(st.RemainingS)
	if locked {
		remMin = 0
	}
	unlimited := st.Unlimited
	d := Display{
		Label:   TrayLabel(remMin, unlimited),
		Status:  TrayStatus(remMin, unlimited, locked, false),
		Tone:    TrayTone(remMin, unlimited, locked),
		Tooltip: TrayTooltip(remMin*60, st.LimitS, unlimited, locked, false),
	}
	if (st.Status == ipc.StatusOK || st.Status == ipc.StatusLow) && !locked {
		// Строки игр и видео (ТЗ 8.2.1 п. 2, R6) — тем же правилом минут, что у службы.
		if hasGames(st) {
			d.Tooltip += "\nИгры: " + core.FormatDuration(ceilMin(st.GamesRemainingS)*60)
		}
		if hasVideo(st) {
			d.Tooltip += "\nВидео: " + core.FormatDuration(ceilMin(st.VideoRemainingS)*60)
		}
	}
	// Обход служба объясняет точнее, чем общий текст значка: «время закончилось» при
	// блокировке за обход было бы неправдой.
	if st.Status == ipc.StatusBypass && st.Tooltip != "" {
		d.Tooltip = st.Tooltip
	}
	return d
}

// orText — текст службы, а если его нет — запасной.
func orText(s, fallback string) string {
	if s != "" {
		return s
	}
	return fallback
}

// hasGames: у ребёнка отдельный лимит игр (R5) — то же правило, что у службы (ipc.hasGamesLimit).
func hasGames(st ipc.ChildStatus) bool {
	return !st.GamesUnlimited && (st.GamesLimitS > 0 || st.CloseGames)
}

// hasVideo: у ребёнка отдельный лимит «Видео и соцсетей» (R6) — правило ipc.hasVideoLimit.
func hasVideo(st ipc.ChildStatus) bool {
	return !st.VideoUnlimited && (st.VideoLimitS > 0 || st.CloseVideo)
}

// waitingDisplay — значок, пока службе нечего сказать: серый с тремя точками, без цифр.
func waitingDisplay(tooltip string) Display {
	return Display{Status: StatusNormal, Tone: ToneNoData, Tooltip: tooltip}
}

// Snapshot — что значок знает о ребёнке на данный момент.
type Snapshot struct {
	Status ipc.ChildStatus
	Has    bool // служба хотя бы раз ответила
	Failed bool // последний опрос не удался
	Fresh  bool // последний удачный ответ не старше StaleAfter
}

// Tracker помнит последний ответ службы и итог последнего опроса. Безопасен для вызова
// из нескольких горутин: опрашивает одна, читает поток окон.
type Tracker struct {
	mu     sync.Mutex
	st     ipc.ChildStatus
	has    bool
	lastOK time.Time
	failed bool
}

// OnStatus принимает успешный ответ службы.
func (t *Tracker) OnStatus(now time.Time, st ipc.ChildStatus) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.st, t.has, t.lastOK, t.failed = st, true, now, false
}

// OnError принимает неудачный опрос; последний удачный ответ остаётся до StaleAfter.
func (t *Tracker) OnError() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.failed = true
}

// Snapshot возвращает текущее знание.
func (t *Tracker) Snapshot(now time.Time) Snapshot {
	t.mu.Lock()
	defer t.mu.Unlock()
	return Snapshot{
		Status: t.st,
		Has:    t.has,
		Failed: t.failed,
		Fresh:  t.has && now.Sub(t.lastOK) <= StaleAfter,
	}
}

// Display возвращает вид значка: по свежему ответу, иначе без цифр.
func (t *Tracker) Display(now time.Time) Display {
	s := t.Snapshot(now)
	switch {
	case !s.Has && !s.Failed:
		return waitingDisplay(tooltipWaiting)
	case !s.Fresh:
		return waitingDisplay(tooltipNoData)
	}
	return DisplayFor(s.Status)
}
