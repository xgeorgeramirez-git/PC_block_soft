package core

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Перерыв на отдых (R27, D-62, FR-37, эталон G14). Ядро считает активные секунды выбранного
// вида к перерыву; когда набралось «через сколько», один раз отдаёт плашку «ПОРА ОТДОХНУТЬ» и
// ставит момент начала перерыва по часам («предупредить за» позже); перерыв идёт по часам до
// «отдыха» минут при любом выходе, выключении и перезапуске службы. «Сам отошёл» — тишина без
// засчитанных секунд не короче порога «засчитать как отдых» (по часам: разрыв тиков тоже тишина).
// Пауза снимает перерыв и предупреждение и замораживает счёт и тишину. Экран окончания и
// запретные часы сильнее перерыва (decide). Смена суток счёт не сбрасывает.

// BreakCounts — что считать к перерыву на отдых (R27): всё, кроме учёбы, или только игры.
type BreakCounts int

// Виды счёта к перерыву.
const (
	BreakAll   BreakCounts = iota // «Всё время, кроме учёбы» (игры, видео, прочее)
	BreakGames                    // «Только игры»
)

// String — ключ вида счёта для хранилища и канала: "all" или "games".
func (c BreakCounts) String() string {
	if c == BreakGames {
		return "games"
	}
	return "all"
}

// BreakCountsFromString разбирает ключ вида счёта; неизвестное — «всё, кроме учёбы».
func BreakCountsFromString(s string) BreakCounts {
	if s == "games" {
		return BreakGames
	}
	return BreakAll
}

// Пределы настроек «Отдых» (FR-37, таблица break_rules) и стандартный текст экрана перерыва.
const (
	BreakAfterMinMin, BreakAfterMinMax       = 15, 240
	BreakWarnMinMin, BreakWarnMinMax         = 1, 15
	BreakRestMinMin, BreakRestMinMax         = 5, 60
	BreakSelfRestMinMin, BreakSelfRestMinMax = 5, 120
	BreakPostponeMinMin, BreakPostponeMinMax = 5, 60
	BreakMessageMaxRunes                     = 120
	DefaultRestMessage                       = "Разомнись, попей воды, посмотри в окно"
)

// ErrBreakRules — настройки «Отдых» вне пределов FR-37.
var ErrBreakRules = errors.New("перерыв на отдых: настройки вне пределов")

// BreakRules — настройки «Отдых» ребёнка (FR-37, таблица break_rules). Нулевое значение —
// перерывы выключены. Message «» — стандартный текст (DefaultRestMessage).
type BreakRules struct {
	Enabled     bool
	AfterMin    int
	Counts      BreakCounts
	WarnMin     int
	RestMin     int
	SelfRestMin int
	Message     string
	// Перенос (FB-54, D-135): ребёнок сам один раз за цикл переносит перерыв на PostponeMin минут.
	PostponeOn  bool
	PostponeMin int
}

// DefaultBreakRules — настройки по умолчанию (FR-37): выключено, 60 / всё, кроме учёбы / 5 / 15 / 15,
// перенос ребёнком не разрешён (10 мин).
func DefaultBreakRules() BreakRules {
	return BreakRules{AfterMin: 60, Counts: BreakAll, WarnMin: 5, RestMin: 15, SelfRestMin: 15, PostponeMin: 10}
}

// Validate проверяет пределы FR-37 (и при выключенном переключателе: значения сохраняются).
// «Засчитать как отдых» не меньше «Отдыха»; сообщение — до 120 символов, пустое — стандартное.
func (b BreakRules) Validate() error {
	in := func(v, lo, hi int) bool { return v >= lo && v <= hi }
	switch {
	case !in(b.AfterMin, BreakAfterMinMin, BreakAfterMinMax),
		!in(b.WarnMin, BreakWarnMinMin, BreakWarnMinMax),
		!in(b.RestMin, BreakRestMinMin, BreakRestMinMax),
		!in(b.SelfRestMin, BreakSelfRestMinMin, BreakSelfRestMinMax),
		(b.PostponeOn || b.PostponeMin != 0) && !in(b.PostponeMin, BreakPostponeMinMin, BreakPostponeMinMax),
		b.SelfRestMin < b.RestMin,
		b.Counts != BreakAll && b.Counts != BreakGames,
		utf8.RuneCountInString(b.Message) > BreakMessageMaxRunes:
		return ErrBreakRules
	}
	return nil
}

// MessageText — сообщение на экране перерыва: свой текст родителя или стандартный.
func (b BreakRules) MessageText() string {
	if m := strings.TrimSpace(b.Message); m != "" {
		return m
	}
	return DefaultRestMessage
}

// BreakState — счёт к перерыву (таблица break_state; не по дням: идёт и через полночь).
// Моменты — UTC мс. Указатели не меняются на месте: ядро ставит новые значения.
type BreakState struct {
	CountedS     int    // засчитано к перерыву с прошлого отдыха, с
	QuietS       int    // тишина, накопленная до паузы (заморожена), с
	QuietSinceMs *int64 // с какого момента нет засчитанных секунд; nil — тишина не идёт
	BreakAtMs    *int64 // плашка показана: начало перерыва по часам; nil — предупреждения нет
	RestUntilMs  *int64 // конец идущего перерыва по часам; nil — перерыва нет
	Postponed    bool   // в этом цикле ребёнок уже перенёс перерыв (FB-54): до конца перерыва второй раз нельзя
	WarnDue      bool   // после переноса: плашку «ПОРА ОТДОХНУТЬ» показать ещё раз перед новым началом
}

// Warned сообщает, что плашка «ПОРА ОТДОХНУТЬ» уже показана к ближайшему перерыву.
func (b BreakState) Warned() bool { return b.BreakAtMs != nil }

// Виды событий журнала перерыва.
const (
	EvRestBreak = "rest_break" // начался перерыв на отдых (R27)
	EvRestEnded = "rest_ended" // родитель закончил перерыв паролем
	EvRestMoved = "rest_moved" // ребёнок перенёс перерыв (FB-54)
)

// Тексты перерыва.
const (
	ReasonRest       = "Перерыв на отдых"
	RestEndedText    = "Вы закончили перерыв"
	RestCancelText   = "Вы убрали перерыв до его начала"
	restAgainPrefix  = "Можно снова в "
	restPlateSuffix  = ". Сохрани игру"
	restBreakTextFmt = "Перерыв на отдых: %d мин после %d мин %s"
)

// RestUntilText — строка экрана перерыва «Можно снова в 16:20».
func RestUntilText(until time.Time) string { return restAgainPrefix + FormatClock(until) }

// RestPlateText — строка под плитками плашки «ПОРА ОТДОХНУТЬ» (8.2.2 п.7):
// «Через 5 минут перерыв на 15 минут. Сохрани игру».
func RestPlateText(warnMin, restMin int) string {
	return fmt.Sprintf("Через %d %s перерыв на %d %s", warnMin, minutesAcc(warnMin), restMin, minutesAcc(restMin)) + restPlateSuffix
}

// RestBreakText — запись журнала о начале перерыва: «Перерыв на отдых: 15 мин после 60 мин за
// компьютером» («… игр» в режиме «Только игры»).
func RestBreakText(b BreakRules) string {
	what := "за компьютером"
	if b.Counts == BreakGames {
		what = "игр"
	}
	return fmt.Sprintf(restBreakTextFmt, b.RestMin, b.AfterMin, what)
}

// RestMovedText — «Перерыв перенесён на 10 минут»: плашка ребёнку и запись журнала (FB-54).
func RestMovedText(min int) string {
	return fmt.Sprintf("Перерыв перенесён на %d %s", min, minutesAcc(min))
}

// PostponeLabel — подпись кнопки ребёнка «Перенести на 10 мин».
func PostponeLabel(min int) string { return fmt.Sprintf("Перенести на %d мин", min) }

// minutesAcc — «минуту», «минуты», «минут» для числа n («через 1 минуту», «на 15 минут»).
func minutesAcc(n int) string {
	if n%100 >= 11 && n%100 <= 14 {
		return "минут"
	}
	switch n % 10 {
	case 1:
		return "минуту"
	case 2, 3, 4:
		return "минуты"
	}
	return "минут"
}

// Break возвращает состояние счёта к перерыву для сохранения (break_state).
func (e *Engine) Break() BreakState {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.rest
}

// RestoreBreak ставит сохранённый счёт к перерыву (служба — сразу после NewEngine). Перерыв,
// который шёл по часам, продолжается до своего конца; закончившийся снимется на первом тике.
func (e *Engine) RestoreBreak(bs BreakState) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.rest = bs
}

// CancelBreak — родитель с телефона убирает перерыв (FB-55): идущий — как EndBreak, а если плашка
// «ПОРА ОТДОХНУТЬ» уже показана и перерыв только приближается, он не начнётся; счёт к перерыву с нуля.
// ok = false — перерыва нет и он не объявлен; ahead — убран ещё не начавшийся.
func (e *Engine) CancelBreak() (d Decision, ok, ahead bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.now()
	closed := e.advance(now)
	e.restStep(now)
	text := RestEndedText
	if _, on := e.restActive(now); !on {
		if e.rest.BreakAtMs == nil {
			return e.finish(e.decide(e.acc.State(), false), closed), false, false
		}
		ahead, text = true, RestCancelText
	}
	e.rest = BreakState{}
	e.saveNow = true
	e.pending = append(e.pending, Event{Kind: EvRestEnded, Details: map[string]any{"text": text, "ahead": ahead}})
	return e.finish(e.decide(e.acc.State(), false), closed), true, ahead
}

// canPostpone — ребёнок может сейчас перенести перерыв (FB-54): разрешено в настройках, в этом цикле ещё
// не переносил, плашка уже показана или перерыв идёт. Ограничения сильнее перерыва проверяет decide.
func (e *Engine) canPostpone(now time.Time) bool {
	if !e.restOn() || !e.rules.Break.PostponeOn || e.rest.Postponed || e.pausedAt(now) {
		return false
	}
	_, on := e.restActive(now)
	return on || e.rest.BreakAtMs != nil
}

// PostponeBreak — ребёнок сам переносит перерыв на PostponeMin минут, один раз за цикл (FB-54, D-135).
// До начала — начало позже на столько минут; во время перерыва экран уходит, а перерыв целиком начнётся
// через столько минут от нажатия. Перед новым началом плашка покажется ещё раз. at — новое начало; ok =
// false — переносить нечего или нельзя, ничего не меняется.
func (e *Engine) PostponeBreak() (d Decision, at time.Time, ok bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.now()
	closed := e.advance(now)
	e.restStep(now)
	if !e.canPostpone(now) {
		return e.finish(e.decide(e.acc.State(), false), closed), time.Time{}, false
	}
	n := e.rules.Break.PostponeMin
	from := now
	if _, on := e.restActive(now); !on {
		from = time.UnixMilli(*e.rest.BreakAtMs)
	}
	at = from.Add(time.Duration(n) * time.Minute).In(e.loc)
	r := &e.rest
	r.BreakAtMs, r.RestUntilMs = msPtr(at), nil
	r.Postponed, r.WarnDue = true, true
	r.QuietS, r.QuietSinceMs = 0, nil // тишина к переносу не относится: отсчёт «сам отошёл» с этого момента
	e.saveNow = true
	e.pending = append(e.pending, Event{Kind: EvRestMoved, Details: map[string]any{
		"min": n, "at_ms": at.UnixMilli(), "text": RestMovedText(n)}})
	return e.finish(e.decide(e.acc.State(), false), closed), at, true
}

// EndBreak — родитель паролем закончил перерыв (R27): экран исчезает, счёт к перерыву с нуля,
// событие EvRestEnded в журнал. ok = false — перерыва сейчас нет, ничего не меняется.
func (e *Engine) EndBreak() (Decision, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.now()
	closed := e.advance(now)
	e.restStep(now)
	if _, on := e.restActive(now); !on {
		return e.finish(e.decide(e.acc.State(), false), closed), false
	}
	e.rest = BreakState{}
	e.saveNow = true
	e.pending = append(e.pending, Event{Kind: EvRestEnded, Details: map[string]any{"text": RestEndedText}})
	return e.finish(e.decide(e.acc.State(), false), closed), true
}

// restOn — перерывы включены и правила прочитаны (R18: в безопасном режиме ограничений нет).
func (e *Engine) restOn() bool { return e.rules.Break.Enabled && !e.rules.Broken }

// pausedAt — пауза активна в момент now (R11).
func (e *Engine) pausedAt(now time.Time) bool {
	until, ok := e.pauseUntil(e.acc.State())
	return ok && now.Before(until)
}

// restActive возвращает конец перерыва, если в момент now он идёт по часам. Учитывает и
// наступивший момент начала, который тик ещё не перевёл в перерыв (Current между тиками).
func (e *Engine) restActive(now time.Time) (time.Time, bool) {
	if !e.restOn() || e.pausedAt(now) {
		return time.Time{}, false
	}
	var until time.Time
	switch {
	case e.rest.RestUntilMs != nil:
		until = time.UnixMilli(*e.rest.RestUntilMs)
	case e.rest.BreakAtMs != nil && !now.Before(time.UnixMilli(*e.rest.BreakAtMs)) && !e.selfRestBy(time.UnixMilli(*e.rest.BreakAtMs)):
		until = time.UnixMilli(*e.rest.BreakAtMs).Add(time.Duration(e.rules.Break.RestMin) * time.Minute)
	default:
		return time.Time{}, false
	}
	return until.In(e.loc), now.Before(until)
}

// quietAt — сколько секунд подряд к моменту now не было засчитанных к перерыву секунд.
func (e *Engine) quietAt(now time.Time) int {
	q := e.rest.QuietS
	if e.rest.QuietSinceMs != nil {
		if d := now.Sub(time.UnixMilli(*e.rest.QuietSinceMs)); d > 0 {
			q += int(d / time.Second)
		}
	}
	return q
}

// selfRestBy: тишина достигла порога «засчитать как отдых» не позже момента t (R27, «сам
// отошёл»). Начало перерыва в t тогда не наступает: ребёнок уже отдохнул, счёт с нуля, как если
// бы тик пришёл в момент достижения порога (тиков могло не быть: компьютер выключен).
func (e *Engine) selfRestBy(t time.Time) bool {
	return e.quietAt(t) >= e.rules.Break.SelfRestMin*60
}

func msPtr(t time.Time) *int64 {
	ms := t.UnixMilli()
	return &ms
}

// restStep переводит счёт к перерыву по часам на момент now (перед решением тика и командами):
// тишина достигла порога не позже момента начала — сам отошёл, перерыва нет (selfRestBy);
// выключено — счёт пуст; пауза — снимает перерыв и предупреждение, тишина замораживается;
// наступил момент начала — перерыв до «начало + отдых» (сохранить сразу, RF14-2; если он уже
// весь прошёл по часам, пока никого не было, — просто счёт с нуля); перерыв кончился — счёт с
// нуля; тишина не короче порога «засчитать как отдых» — сам отошёл: счёт с нуля, плашка снята.
func (e *Engine) restStep(now time.Time) {
	if !e.restOn() {
		if e.rest != (BreakState{}) {
			e.saveNow = true // выключили: пустой счёт сразу в базу, иначе перезапуск вернёт старый
		}
		e.rest = BreakState{}
		return
	}
	r := &e.rest
	if e.pausedAt(now) {
		if r.BreakAtMs != nil || r.RestUntilMs != nil {
			e.saveNow = true
			if r.CountedS < e.rules.Break.AfterMin*60 {
				r.Postponed = false // пауза сняла сам перерыв: дальше новый цикл
			}
		}
		r.WarnDue = false
		r.QuietS = e.quietAt(now)
		r.QuietSinceMs, r.BreakAtMs, r.RestUntilMs = nil, nil, nil
		return
	}
	b := e.rules.Break
	if r.BreakAtMs != nil && !now.Before(time.UnixMilli(*r.BreakAtMs)) && e.selfRestBy(time.UnixMilli(*r.BreakAtMs)) {
		r.clearCycle() // сам отошёл раньше начала: перерыва нет, плашка снята
		e.saveNow = true
	}
	if r.BreakAtMs != nil && !now.Before(time.UnixMilli(*r.BreakAtMs)) {
		until := time.UnixMilli(*r.BreakAtMs).Add(time.Duration(b.RestMin) * time.Minute)
		moved := r.Postponed
		*r = BreakState{}
		e.saveNow = true
		if now.Before(until) {
			r.RestUntilMs, r.Postponed = msPtr(until), moved // тот же цикл: второй раз не перенести
			e.pending = append(e.pending, Event{Kind: EvRestBreak, Details: map[string]any{
				"rest_min": b.RestMin, "after_min": b.AfterMin, "until_ms": until.UnixMilli(), "text": RestBreakText(b),
			}})
		}
	}
	if r.RestUntilMs != nil {
		if now.Before(time.UnixMilli(*r.RestUntilMs)) {
			return
		}
		*r = BreakState{}
		e.saveNow = true
	}
	if (r.CountedS > 0 || r.BreakAtMs != nil) && e.quietAt(now) >= b.SelfRestMin*60 {
		if r.BreakAtMs != nil {
			e.saveNow = true
		}
		r.clearCycle()
	}
}

// clearCycle — цикл к перерыву закончился без экрана (сам отошёл): счёт с нуля, плашка снята, перенос снова
// доступен. Накопленная тишина остаётся: её сбрасывает первая засчитанная секунда.
func (b *BreakState) clearCycle() {
	b.CountedS, b.BreakAtMs, b.Postponed, b.WarnDue = 0, nil, false, false
}

// restWarn на тике без другого ограничения ставит предупреждение «ПОРА ОТДОХНУТЬ», когда к
// перерыву набралось «через сколько» минут (один раз на перерыв: момент начала сохраняется
// сразу и не ставится, пока он есть). Под экраном блокировки, в «только учёбе» и в паузе не ставит.
func (e *Engine) restWarn(d *Decision, now time.Time) {
	r := &e.rest
	if !e.restOn() || d.Lock != LockNone || d.StudyOnly || e.pausedAt(now) || r.RestUntilMs != nil {
		return
	}
	b := e.rules.Break
	if r.BreakAtMs != nil {
		// После переноса (FB-54): та же плашка ещё раз за «предупредить за» до нового начала.
		left := int((time.UnixMilli(*r.BreakAtMs).Sub(now) + time.Second - 1) / time.Second)
		if r.WarnDue && left > 0 && left <= b.WarnMin*60 {
			r.WarnDue = false
			e.saveNow = true
			d.RestWarn, d.RestWarnS, d.RestText = true, left, RestPlateText((left+59)/60, b.RestMin)
		}
		return
	}
	if r.CountedS < b.AfterMin*60 {
		return
	}
	r.BreakAtMs = msPtr(now.Add(time.Duration(b.WarnMin) * time.Minute))
	e.saveNow = true
	d.RestWarn, d.RestWarnS, d.RestText = true, b.WarnMin*60, RestPlateText(b.WarnMin, b.RestMin)
	e.restAhead(d, now)
}

// restAhead — объявленный, но не начавшийся перерыв в решении: момент начала (страж снимает плашку, когда
// перерыв убрали, телефон показывает «Убрать перерыв») и сколько минут ребёнок может его перенести.
func (e *Engine) restAhead(d *Decision, now time.Time) {
	if !e.restOn() || e.pausedAt(now) {
		return
	}
	if _, on := e.restActive(now); !on && e.rest.BreakAtMs != nil && now.Before(time.UnixMilli(*e.rest.BreakAtMs)) {
		d.RestAtMs = *e.rest.BreakAtMs
	}
	if e.canPostpone(now) && (d.Lock == LockNone || d.Lock == LockRest) {
		d.PostponeMin = e.rules.Break.PostponeMin
	}
}

// restCount засчитывает секунду тика к перерыву (R27): секунда засчитана учётом (R2), не учёба,
// в режиме «Только игры» — игра. Незасчитанная секунда начинает тишину (если она ещё не идёт).
// В паузе и в перерыве счёт и тишина стоят.
func (e *Engine) restCount(now time.Time, counted bool, cat Category) {
	if !e.restOn() || e.pausedAt(now) {
		return
	}
	if _, on := e.restActive(now); on {
		return
	}
	r := &e.rest
	if counted && cat != CatStudy && (e.rules.Break.Counts == BreakAll || cat == CatGames) {
		r.CountedS++
		r.QuietS = 0
		r.QuietSinceMs = msPtr(now.Add(time.Second)) // тишина начнётся после этой секунды
		return
	}
	if r.QuietSinceMs == nil {
		r.QuietSinceMs = msPtr(now)
	}
}

// restDecide заполняет экран перерыва, если он идёт и нет более сильного экрана (R27).
func (e *Engine) restDecide(d *Decision, now time.Time) {
	defer e.restAhead(d, now)
	until, on := e.restActive(now)
	if !on || d.Lock != LockNone || d.StudyOnly {
		return
	}
	d.Lock, d.Reason, d.Until = LockRest, ReasonRest, RestUntilText(until)
	d.RestUntilMs = until.UnixMilli()
	d.RestLeftS = int((until.Sub(now) + time.Second - 1) / time.Second)
	d.RestMessage = e.rules.Break.MessageText()
}
