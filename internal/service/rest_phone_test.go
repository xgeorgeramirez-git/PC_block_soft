package service

import (
	"strings"
	"testing"

	"pcblock/internal/core"
	"pcblock/internal/ipc"
	"pcblock/internal/remote"
)

// «Закончить перерыв» с телефона (FR-42, R27, D-123, протокол 5б, S73): та же функция, что кнопка
// экрана перерыва (PL-83); в отчёте — идёт ли перерыв и его конец (П1-12).

// restRemoteHarness — ребёнок в сеансе, перерывы 15 / всё / 1 / 5 / 5 (как restHarness), телефон
// привязан; перерыв ещё не начался (счёт 899 с).
func restRemoteHarness(t *testing.T) (*harness, string, int64) {
	t.Helper()
	r := newTestRelay(t)
	h, tok := remoteHarness(t, withChild(childSID, "Миша", 180), func(h *harness) {
		id := h.childID(childSID)
		h.store.SetBreakRules(id, core.BreakRules{Enabled: true, AfterMin: 15, Counts: core.BreakAll, WarnMin: 1, RestMin: 5, SelfRestMin: 5})
		h.store.SaveBreakState(id, core.BreakState{CountedS: 899})
	})
	h.childLogsIn()
	pairPhone(t, h, tok, r)
	return h, tok, h.childID(childSID)
}

func (h *harness) childReport() remote.ChildReport {
	h.t.Helper()
	return remoteHost{h.svc}.Children(false)[0]
}

// Ловит (S73, D-123, PL-83): команда телефона снимает перерыв не той функцией, что экран перерыва
// (страж остаётся на экране, счёт к перерыву не с нуля, журнал не «с телефона»), повтор пишет журнал
// второй раз; отчёт не говорит, что перерыв идёт и до скольки (кнопки на телефоне нет).
func TestEndBreakFromPhone(t *testing.T) {
	h, _, id := restRemoteHarness(t)
	host := remoteHost{h.svc}
	gen := h.remoteLink().Gen()
	if rep := h.childReport(); rep.Rest != remote.RestNone || rep.RestUntilMs != 0 {
		t.Fatalf("до перерыва: rest %q до %d", rep.Rest, rep.RestUntilMs)
	}
	if msg, code, _ := host.ApplyEndBreak(gen, remote.ActGate{Seq: 1}, id); code != "" || msg != "Перерыва сейчас нет" {
		t.Fatalf("без перерыва: %q %q", msg, code)
	}
	reps := h.run(65, activeSample)
	st := reps[len(reps)-1].Status
	if st.Lock != ipc.LockRest || st.RestUntilMs == 0 {
		t.Fatalf("перерыв не начался: %+v", st)
	}
	if rep := h.childReport(); rep.Rest != remote.RestActive || rep.RestUntilMs != st.RestUntilMs {
		t.Fatalf("во время перерыва: rest %q до %d, экран до %d", rep.Rest, rep.RestUntilMs, st.RestUntilMs)
	}
	changed := h.countChanged()
	msg, code, last := host.ApplyEndBreak(gen, remote.ActGate{Seq: 2}, id)
	if code != "" || msg != "Перерыв закончен" || last != 2 {
		t.Fatalf("команда: %q %q %d", msg, code, last)
	}
	if st := h.poll(activeSample).Status; st.Lock != ipc.LockNone {
		t.Fatalf("страж после команды: %+v (экран перерыва остался)", st)
	}
	if b := h.store.breakOf(id); b.RestUntilMs != nil || b.CountedS != 0 {
		t.Fatalf("сохранено %+v, ждали счёт с нуля", b)
	}
	if rep := h.childReport(); rep.Rest != remote.RestNone || rep.RestUntilMs != 0 {
		t.Fatalf("после: rest %q до %d", rep.Rest, rep.RestUntilMs)
	}
	if changed() == 0 {
		t.Fatal("отчёт телефону не запрошен")
	}
	if msg, code, _ := host.ApplyEndBreak(gen, remote.ActGate{Seq: 3}, id); code != "" || msg != "Перерыва сейчас нет" {
		t.Fatalf("повтор: %q %q", msg, code)
	}
	if got := strings.Join(h.journalTexts(core.EvRestEnded), "|"); got != "Миша: перерыв на отдых закончен с телефона" {
		t.Fatalf("журнал: %q", got)
	}
	if _, code, _ := host.ApplyEndBreak(gen, remote.ActGate{Seq: 4}, 999); code != remote.ErrCodeNoChild {
		t.Fatalf("неизвестный ребёнок: %q", code)
	}
	if _, code, _ := host.ApplyEndBreak(gen, remote.ActGate{Seq: 4}, id); code != remote.ErrCodeReplay {
		t.Fatalf("повтор seq: %q", code)
	}
}

// Ловит (П1-12): запретные часы поверх перерыва — отчёт говорит «перерыв идёт», и телефон показывает
// «Закончить перерыв», хотя на экране ребёнка запрет.
func TestRestReportFollowsScreen(t *testing.T) {
	h, tok, id := restRemoteHarness(t)
	h.run(65, activeSample)
	if rep := h.childReport(); rep.Rest != remote.RestActive {
		t.Fatalf("перерыв: %q", rep.Rest)
	}
	now := h.clock.Now().In(tzMSK)
	from := now.Hour()*60 + now.Minute()
	iv := ipc.Interval{Weekday: int(core.WeekdayOf(now)), StartMin: from, EndMin: (from + 120) % 1440}
	h.ok(adminPeer(), tok, ipc.CmdSaveSchedule, ipc.SaveScheduleRequest{ChildID: id, Intervals: []ipc.Interval{iv}}, nil)
	h.step(activeSample)
	st := h.poll(activeSample).Status
	rep := h.childReport()
	if st.Lock != ipc.LockForbidden {
		t.Fatalf("экран %q, ждали запретные часы поверх перерыва", st.Lock)
	}
	if rep.Rest != remote.RestNone || rep.RestUntilMs != 0 {
		t.Fatalf("на экране запрет, а в отчёте rest %q до %d: кнопка «Закончить перерыв» не по экрану", rep.Rest, rep.RestUntilMs)
	}
}

// Ловит (регресс окна после выноса endBreak): «Закончить перерыв» окна родителя пишет журнал
// «с телефона» или не снимает экран.
func TestEndBreakWindowAfterRefactor(t *testing.T) {
	h, tok, id := restRemoteHarness(t)
	h.run(65, activeSample)
	var cr ipc.CardReply
	h.ok(adminPeer(), tok, ipc.CmdEndBreak, ipc.ChildRequest{ChildID: id}, &cr)
	if cr.Card.Status.Lock != ipc.LockNone || cr.Message != "Перерыв закончен" {
		t.Fatalf("окно: %+v", cr)
	}
	if got := strings.Join(h.journalTexts(core.EvRestEnded), "|"); got != "Миша: вы закончили перерыв" {
		t.Fatalf("журнал: %q", got)
	}
}
