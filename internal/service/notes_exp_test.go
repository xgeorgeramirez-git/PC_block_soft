package service

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"pcblock/internal/ipc"
	"pcblock/internal/remote"
)

// Сообщение с exp (протокол 1.6, раздел 5а, D-120, FB-44): ждёт ребёнка до конца дня.

// expNote — сообщение с exp, как его отдаёт CheckNote (Exp разобран).
func expNote(seq, child int64, id string, exp time.Time) remote.Note {
	return remote.Note{Seq: seq, Child: child, ID: id, Text: "Пора ужинать", Exp: exp.UnixMilli()}
}

// expHarness — служба с привязанным телефоном и ребёнком в сеансе; родитель вышел.
func expHarness(t *testing.T) (*harness, *testRelay, *testPhone, int64) {
	t.Helper()
	r := newTestRelay(t)
	h, tok := remoteHarness(t)
	h.childLogsIn()
	ph := pairPhone(t, h, tok, r)
	h.ok(adminPeer(), tok, ipc.CmdLogout, nil, nil)
	return h, r, ph, h.childID(childSID)
}

// Ловит (FB-44, дефект 0.8.4): сообщение с exp гаснет через 10 минут, как сообщение 1.5, и ребёнок,
// вошедший через 3 часа, его не видит; стражу уходит срок ожидания 10 минут вместо «до exp» (П1-11),
// и страж забывает его раньше срока.
func TestNoteExpWaitsUntilExp(t *testing.T) {
	h, _, _, id := expHarness(t)
	host := remoteHost{h.svc}
	h.svc.OnSession(SessionDisconnect, childSession, h.real.Now())
	exp := h.real.Now().Add(3 * time.Hour)
	if code, _ := host.ApplyNote(h.remoteLink().Gen(), expNote(1, id, "e1", exp)); code != "" {
		t.Fatalf("сообщение с exp: %q", code)
	}
	if st := h.storedNotes(); len(st) != 1 || st[0].ExpMs != exp.UnixMilli() {
		t.Fatalf("срок не записан в очередь (перезапуск службы его потеряет): %+v", st)
	}
	h.real.Advance(2*time.Hour + 59*time.Minute)
	h.svc.Housekeep(h.real.Now())
	if got := h.noteStates()["e1"]; got != remote.NoteQueued {
		t.Fatalf("за минуту до exp: %q, ждали queued", got)
	}
	if got := noteCmds(h.poll(activeSample)); len(got) != 0 {
		t.Fatalf("показ в отключённом сеансе: %+v", got)
	}
	h.svc.OnSession(SessionConnect, childSession, h.real.Now())
	got := noteCmds(h.poll(activeSample))
	if len(got) != 1 || got[0].ID != "e1" || got[0].WaitS != 60 {
		t.Fatalf("после входа: %+v; ждали e1 с WaitS 60 (до exp)", got)
	}
	h.real.Advance(61 * time.Second)
	h.svc.Housekeep(h.real.Now())
	if got := h.noteStates()["e1"]; got != remote.NoteExpired {
		t.Fatalf("после exp: %q, ждали expired", got)
	}
	if got := noteCmds(h.poll(activeSample)); len(got) != 0 {
		t.Fatalf("погасшее отдано стражу: %+v", got)
	}
}

// Ловит (R-2, S68): сообщение с exp сверяет seq с номером команд — «+15», отправленная после него и
// применённая раньше (компьютер был выключен), делает его «replay»; или сообщение записывает свой seq
// и следующая команда телефона отклоняется.
func TestNoteExpIgnoresSeq(t *testing.T) {
	h, _, _, id := expHarness(t)
	host := remoteHost{h.svc}
	gen := h.remoteLink().Gen()
	if _, code, _ := host.ApplyCommand(gen, remote.ActGate{Seq: 5}, id, 15); code != "" {
		t.Fatalf("+15: %q", code)
	}
	code, last := host.ApplyNote(gen, expNote(1, id, "e1", h.real.Now().Add(time.Hour)))
	if code != "" {
		t.Fatalf("сообщение с seq 1 после команды 5: %q, ждали ok", code)
	}
	if st := h.remoteStored(); st.LastSeq != 5 || last != 5 {
		t.Fatalf("seq после сообщения: записан %d, ответ %d; ждали 5 (сообщение номер не трогает)", st.LastSeq, last)
	}
	if code, _ := host.ApplyNote(gen, expNote(9, id, "e2", h.real.Now().Add(time.Hour))); code != "" {
		t.Fatalf("второе: %q", code)
	}
	if _, code, _ := host.ApplyCommand(gen, remote.ActGate{Seq: 6}, id, 15); code != "" {
		t.Fatalf("команда 6 после сообщения с seq 9: %q (сообщение записало свой номер)", code)
	}
}

// Ловит (раздел 5а): сервер выдал ждущее сообщение снова (ответ потерялся) — служба ставит его в
// очередь второй раз, ребёнок видит два окна, журнал пишется дважды.
func TestNoteExpRepeatSameID(t *testing.T) {
	h, _, _, id := expHarness(t)
	host := remoteHost{h.svc}
	gen := h.remoteLink().Gen()
	n := expNote(1, id, "e1", h.real.Now().Add(time.Hour))
	for i := 0; i < 2; i++ {
		if code, _ := host.ApplyNote(gen, n); code != "" {
			t.Fatalf("приём %d: %q", i+1, code)
		}
	}
	if got := len(h.journalTexts(evRemoteNote)); got != 1 {
		t.Fatalf("журнал: %d записей, ждали 1", got)
	}
	shown := 0
	for i := 0; i < 3; i++ {
		shown += len(noteCmds(h.step(activeSample)))
	}
	if shown != 1 || len(h.storedNotes()) != 1 {
		t.Fatalf("показов %d, записей %d; ждали по одному", shown, len(h.storedNotes()))
	}
}

// Ловит (R-3, П1-19, S68): сообщение пришло после exp — показывается ребёнку, пишется в журнал или
// не попадает в отчёт («Не доставлено» телефону); повтор того же id после этого отвечает ok.
func TestNoteExpArrivedLate(t *testing.T) {
	h, _, _, id := expHarness(t)
	host := remoteHost{h.svc}
	gen := h.remoteLink().Gen()
	n := expNote(1, id, "late", h.real.Now().Add(-time.Minute))
	if code, _ := host.ApplyNote(gen, n); code != remote.ErrCodeExpired {
		t.Fatalf("после exp: %q, ждали expired", code)
	}
	if got := len(h.journalTexts(evRemoteNote)); got != 0 {
		t.Fatalf("журнал у непоказанного: %d", got)
	}
	reps := host.Notes()
	if len(reps) != 1 || reps[0].ID != "late" || reps[0].State != remote.NoteExpired {
		t.Fatalf("отчёт: %+v", reps)
	}
	if st := h.storedNotes(); len(st) != 1 || st[0].Text != "" {
		t.Fatalf("запись: %+v (текст непоказанного не хранится)", st)
	}
	if got := noteCmds(h.step(activeSample)); len(got) != 0 {
		t.Fatalf("показ: %+v", got)
	}
	if code, _ := host.ApplyNote(gen, n); code != remote.ErrCodeExpired {
		t.Fatalf("повтор: %q, ждали прежний итог expired", code)
	}
	if st := h.storedNotes(); len(st) != 1 {
		t.Fatalf("повтор записан второй раз: %+v", st)
	}
}

// Ловит (П1-5): за день пришло больше noteStoreMax сообщений — урезание списка удаляет запись
// первого, ещё не истёкшего, и его повтор от сервера показывается второй раз.
func TestNoteExpPruneKeepsLiveIDs(t *testing.T) {
	h, _, _, id := expHarness(t)
	host := remoteHost{h.svc}
	gen := h.remoteLink().Gen()
	exp := h.real.Now().Add(10 * time.Hour)
	for i := 0; i <= noteStoreMax; i++ {
		if code, _ := host.ApplyNote(gen, expNote(1, id, fmt.Sprintf("n%02d", i), exp)); code != "" {
			t.Fatalf("сообщение %d: %q", i, code)
		}
		// Ребёнок прочитал: запись законченная, но id нужен до exp.
		h.poll(activeSample, ipc.GuardEvent{Kind: ipc.GuardEvNoteDone, NoteID: fmt.Sprintf("n%02d", i)})
	}
	if code, _ := host.ApplyNote(gen, expNote(1, id, "n00", exp)); code != "" {
		t.Fatalf("повтор первого: %q", code)
	}
	if got := len(h.journalTexts(evRemoteNote)); got != noteStoreMax+1 {
		t.Fatalf("журнал: %d, ждали %d (повтор первого — без записи)", got, noteStoreMax+1)
	}
	if got := h.noteStates()["n00"]; got != remote.NoteRead {
		t.Fatalf("первое: %q, ждали read (запись жива до exp)", got)
	}
}

// Ловит (S68): ждущее сообщение с exp теряет срок после перезапуска службы и гаснет через 10 минут.
func TestNoteExpSurvivesRestart(t *testing.T) {
	h, _, _, id := expHarness(t)
	h.svc.OnSession(SessionLock, childSession, h.real.Now())
	if code, _ := (remoteHost{h.svc}).ApplyNote(h.remoteLink().Gen(), expNote(1, id, "e1", h.real.Now().Add(2*time.Hour))); code != "" {
		t.Fatal(code)
	}
	h.svc.Shutdown(h.real.Now())
	h2 := newHarness(t, withStore(h.store), withTestMode(TestMode{ClockSpeed: 1}))
	h2.real.Set(h.real.Now())
	h2.clock.Set(h.clock.Now())
	h2.start()
	t.Cleanup(func() { h2.svc.Shutdown(h2.real.Now()) })
	h2.real.Advance(time.Hour)
	h2.svc.Housekeep(h2.real.Now())
	if got := h2.noteStates()["e1"]; got != remote.NoteQueued {
		t.Fatalf("через час после перезапуска: %q, ждали queued", got)
	}
}

// Ловит (регресс S57, PL-94): сообщение без exp (телефон до 0.8.5) после правок ждёт дольше 10 минут.
func TestNoteWithoutExpStillTenMinutes(t *testing.T) {
	h, _, _, id := expHarness(t)
	h.svc.OnSession(SessionLock, childSession, h.real.Now())
	if code, _ := (remoteHost{h.svc}).ApplyNote(h.remoteLink().Gen(), remote.Note{Seq: 1, Child: id, ID: "old", Text: "x"}); code != "" {
		t.Fatal(code)
	}
	h.real.Advance(noteWait - time.Second)
	h.svc.Housekeep(h.real.Now())
	if got := h.noteStates()["old"]; got != remote.NoteQueued {
		t.Fatalf("до 10 мин: %q", got)
	}
	h.real.Advance(time.Second)
	h.svc.Housekeep(h.real.Now())
	if got := h.noteStates()["old"]; got != remote.NoteExpired {
		t.Fatalf("на 10 мин: %q", got)
	}
}

// Ловит (S68, полный путь связи): exp из подписанных данных не доходит до службы (CheckNote →
// ApplyNote), и сообщение, отправленное до «+15», отклоняется как replay, а не принимается.
func TestNoteExpThroughLink(t *testing.T) {
	h, _, ph, id := expHarness(t)
	if res := ph.command(5, id, 15, h.real.Now()); !res.OK {
		t.Fatalf("+15: %+v", res)
	}
	exp := h.real.Now().Add(3 * time.Hour).UnixMilli()
	n := remote.Note{V: remote.ProtoVersion, T: remote.TypeNote, PC: ph.pcID, Phone: ph.id, Seq: 1,
		TS: h.real.Now().UnixMilli(), ExpRaw: json.RawMessage(fmt.Sprint(exp)), Child: id, ID: "via", Text: "Пора ужинать"}
	if res := ph.sendNote(n); !res.OK {
		t.Fatalf("сообщение с exp и seq 1 после команды 5: %+v", res)
	}
	if st := h.storedNotes(); len(st) != 1 || st[0].ExpMs != exp {
		t.Fatalf("exp не дошёл до очереди: %+v", st)
	}
}
