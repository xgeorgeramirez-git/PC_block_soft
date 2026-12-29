package core

import (
	"slices"
	"testing"
	"time"
)

// Перенос перерыва ребёнком (FB-54, D-135) и «Убрать перерыв» с телефона до начала (FB-55). Перерывы:
// после 60 мин, предупредить за 5, отдых 15; плашка в 16:00:00, перерыв в 16:05:00.

func moveRules(min int) Rules {
	r := restRules()
	r.Break.PostponeOn, r.Break.PostponeMin = true, min
	return r
}

// Ловит: перенос с плашки сдвигает начало не от прежнего начала; перед новым началом плашка не приходит
// снова; второй раз за цикл перенести можно; в следующем цикле перенос больше не доступен.
func TestPostponeFromPlateOncePerCycle(t *testing.T) {
	e, c := restEngine(t, moveRules(10))
	restLog(e, c, at(15, 59, 0), at(16, 1, 0), gameSample())
	c.Set(at(16, 1, 0))
	if d := e.Current(); d.PostponeMin != 10 || d.RestAtMs != at(16, 5, 0).UnixMilli() {
		t.Fatalf("после плашки: перенести на %d, начало %d", d.PostponeMin, d.RestAtMs)
	}
	d, start, ok := e.PostponeBreak()
	if !ok || !start.Equal(at(16, 15, 0)) || d.Lock != LockNone || d.PostponeMin != 0 || d.RestAtMs != at(16, 15, 0).UnixMilli() {
		t.Fatalf("перенос: ok %v, начало %v, %+v", ok, start, d)
	}
	if len(d.Events) != 1 || d.Events[0].Kind != EvRestMoved || d.Events[0].Details["text"] != "Перерыв перенесён на 10 минут" {
		t.Fatalf("журнал %+v", d.Events)
	}
	if _, _, again := e.PostponeBreak(); again {
		t.Fatal("второй перенос в том же цикле прошёл")
	}
	got := restLog(e, c, at(16, 1, 0), at(16, 16, 0), gameSample())
	if want := []string{"16:10:00 плашка", "16:15:00 перерыв"}; !slices.Equal(got, want) {
		t.Fatalf("после переноса %v, want %v", got, want)
	}
	if d := e.Current(); d.PostponeMin != 0 {
		t.Fatal("на экране перенесённого перерыва снова можно перенести")
	}
	if _, _, again := e.PostponeBreak(); again {
		t.Fatal("перенос с экрана перенесённого перерыва прошёл")
	}
	got = restLog(e, c, at(16, 16, 0), at(17, 31, 0), gameSample())
	if want := []string{"16:30:00 нет", "17:30:00 плашка"}; !slices.Equal(got, want) {
		t.Fatalf("следующий цикл %v, want %v", got, want)
	}
	if d := e.Current(); d.PostponeMin != 10 {
		t.Fatal("в новом цикле перенести нельзя")
	}
}

// Ловит: перенос с экрана перерыва оставляет экран; перерыв после переноса короче полного; короткий
// перенос (меньше «предупредить за») остаётся без плашки или она врёт о минутах.
func TestPostponeFromScreen(t *testing.T) {
	r := moveRules(5)
	r.Break.WarnMin = 10
	e, c := restEngine(t, r)
	if got := restLog(e, c, at(15, 59, 0), at(16, 12, 0), gameSample()); !slices.Equal(got, []string{"16:00:00 плашка", "16:10:00 перерыв"}) {
		t.Fatalf("до переноса %v", got)
	}
	c.Set(at(16, 12, 0))
	d, start, ok := e.PostponeBreak()
	if !ok || d.Lock != LockNone || !start.Equal(at(16, 17, 0)) {
		t.Fatalf("перенос с экрана: ok %v, экран %v, начало %v", ok, d.Lock, start)
	}
	d = e.Tick(gameSample())
	if !d.RestWarn || d.RestWarnS != 300 || d.RestText != "Через 5 минут перерыв на 15 минут. Сохрани игру" {
		t.Fatalf("плашка после переноса: %v, %d с, %q", d.RestWarn, d.RestWarnS, d.RestText)
	}
	got := restLog(e, c, at(16, 12, 1), at(16, 33, 0), gameSample())
	if want := []string{"16:17:00 перерыв", "16:32:00 нет"}; !slices.Equal(got, want) {
		t.Fatalf("после переноса %v, want %v", got, want)
	}
}

// Ловит: перенос работает без разрешения родителя, без плашки, в паузе или с выключенными перерывами.
func TestPostponeDenied(t *testing.T) {
	e, c := restEngine(t, restRules()) // не разрешён
	restLog(e, c, at(15, 59, 0), at(16, 6, 0), gameSample())
	if d := e.Current(); d.PostponeMin != 0 {
		t.Fatal("кнопка без разрешения")
	}
	if _, _, ok := e.PostponeBreak(); ok {
		t.Fatal("перенос без разрешения")
	}
	e, _ = restEngine(t, moveRules(10))
	if _, _, ok := e.PostponeBreak(); ok {
		t.Fatal("перенос до плашки")
	}
	e, c = restEngine(t, moveRules(10))
	restLog(e, c, at(15, 59, 0), at(16, 1, 0), gameSample())
	if _, err := e.Pause(at(17, 0, 0)); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := e.PostponeBreak(); ok {
		t.Fatal("перенос в паузе")
	}
}

// Ловит: перенос теряется при перезапуске службы (второй раз снова можно, плашка не повторяется).
func TestPostponeSurvivesRestart(t *testing.T) {
	e, c := restEngine(t, moveRules(10))
	restLog(e, c, at(15, 59, 0), at(16, 1, 0), gameSample())
	e.PostponeBreak()
	if !e.DueSave(at(16, 1, 1)) {
		t.Fatal("перенос не сохраняется сразу")
	}
	saved, _ := e.State()
	e2 := NewEngine(c, msk, moveRules(10), saved, "")
	e2.RestoreBreak(e.Break())
	if _, _, ok := e2.PostponeBreak(); ok {
		t.Fatal("после перезапуска перенос второй раз")
	}
	if got := restLog(e2, c, at(16, 1, 0), at(16, 16, 0), gameSample()); !slices.Equal(got, []string{"16:10:00 плашка", "16:15:00 перерыв"}) {
		t.Fatalf("после перезапуска %v", got)
	}
}

// Ловит: ребёнок перенёс перерыв и сам ушёл отдыхать — перерыв всё равно начался или новый цикл без права
// переноса.
func TestPostponeThenSelfRest(t *testing.T) {
	e, c := restEngine(t, moveRules(30))
	restLog(e, c, at(15, 59, 0), at(16, 1, 0), gameSample())
	e.PostponeBreak()
	if got := restLog(e, c, at(16, 1, 0), at(16, 40, 0), idleSample()); len(got) != 0 {
		t.Fatalf("сам отошёл, а видел %v", got)
	}
	if b := e.Break(); b.CountedS != 0 || b.Postponed || b.WarnDue || b.BreakAtMs != nil {
		t.Fatalf("после отдыха %+v, want новый цикл", b)
	}
}

// Ловит (FB-55): «Убрать перерыв» до начала не снимает его или счёт не с нуля; без объявленного перерыва
// отвечает «убран».
func TestCancelBreakAhead(t *testing.T) {
	e, c := restEngine(t, restRules())
	if _, ok, _ := e.CancelBreak(); ok {
		t.Fatal("убран перерыв, которого нет")
	}
	restLog(e, c, at(15, 59, 0), at(16, 1, 0), gameSample())
	d, ok, ahead := e.CancelBreak()
	if !ok || !ahead || d.RestAtMs != 0 || len(d.Events) != 1 || d.Events[0].Kind != EvRestEnded {
		t.Fatalf("до начала: ok %v, ahead %v, %+v", ok, ahead, d)
	}
	if got := restLog(e, c, at(16, 1, 0), at(17, 0, 0), gameSample()); len(got) != 0 {
		t.Fatalf("после отмены %v", got)
	}
	if got := restLog(e, c, at(17, 0, 0), at(17, 7, 0), gameSample()); !slices.Equal(got, []string{"17:01:00 плашка", "17:06:00 перерыв"}) {
		t.Fatalf("следующий цикл %v", got)
	}
	c.Set(at(17, 7, 0))
	if d, ok, ahead := e.CancelBreak(); !ok || ahead || d.Lock != LockNone {
		t.Fatalf("идущий: ok %v, ahead %v, экран %v", ok, ahead, d.Lock)
	}
	_ = time.Second
}
