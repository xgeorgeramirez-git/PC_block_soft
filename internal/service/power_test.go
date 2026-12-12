package service

import (
	"encoding/json"
	"sync"
	"testing"
	"time"

	"pcblock/internal/ipc"
	"pcblock/internal/remote"
)

// Последний отчёт перед выключением и сном (протокол 1.6, раздел 7, D-119, R-4, П1-14, R-10).

// reportOf проверяет подпись отчёта компьютера и разбирает его.
func reportOf(t *testing.T, ph *testPhone, s remote.Signed) remote.Report {
	t.Helper()
	data, err := remote.Verify(ph.pcPub, s)
	if err != nil {
		t.Fatal(err)
	}
	var rep remote.Report
	if err := json.Unmarshal(data, &rep); err != nil {
		t.Fatal(err)
	}
	return rep
}

// powerReports — отчёты с признаком питания, по порядку прихода.
func powerReports(t *testing.T, r *testRelay, ph *testPhone) []remote.Report {
	t.Helper()
	r.mu.Lock()
	all := append([]remote.Signed(nil), r.reports...)
	r.mu.Unlock()
	var out []remote.Report
	for _, s := range all {
		if rep := reportOf(t, ph, s); rep.Power != "" {
			out = append(out, rep)
		}
	}
	return out
}

// Ловит (D-119, R-4): при остановке службы телефон не получает отчёта «выключен» (связь выключается
// раньше), отчёт уходит до записи учёта дня (на телефоне остаток старше, чем в базе), отчёт под
// s.mu (взаимная блокировка с Host.Children — тест зависнет), команда телефона применяется, пока идёт
// последний отчёт; PrepareShutdown и Shutdown шлют его дважды.
func TestShutdownSendsFinalReportAfterSave(t *testing.T) {
	r := newTestRelay(t)
	h, tok := remoteHarness(t)
	ph := pairPhone(t, h, tok, r)
	id := h.childID(childSID)
	gen := h.remoteLink().Gen()
	h.store.mu.Lock()
	savesBefore := len(h.store.saves)
	h.store.mu.Unlock()
	var mu sync.Mutex
	savedAtReport, cmdCode := -1, ""
	r.mu.Lock()
	r.onReport = func(s remote.Signed) {
		if reportOf(t, ph, s).Power == "" {
			return
		}
		h.store.mu.Lock()
		n := len(h.store.saves)
		h.store.mu.Unlock()
		_, code, _ := remoteHost{h.svc}.ApplyCommand(gen, remote.ActGate{Seq: 50}, id, 15)
		mu.Lock()
		savedAtReport, cmdCode = n, code
		mu.Unlock()
	}
	r.mu.Unlock()
	at := h.real.Now()
	done := make(chan struct{})
	go func() {
		h.svc.PrepareShutdown(at)
		h.svc.Shutdown(at)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("остановка службы не закончилась за 10 с: последний отчёт под блокировкой службы?")
	}
	reps := powerReports(t, r, ph)
	if len(reps) != 1 || reps[0].Power != remote.PowerOff || reps[0].PowerMs != at.UnixMilli() {
		t.Fatalf("отчёты с power: %+v; ждали один «off» в момент остановки", reps)
	}
	if len(reps[0].Children) != 1 || reps[0].Children[0].ID != id {
		t.Fatalf("последний отчёт без ребёнка: %+v", reps[0].Children)
	}
	mu.Lock()
	defer mu.Unlock()
	if savedAtReport <= savesBefore {
		t.Fatalf("учёт дня не записан до последнего отчёта: записей до остановки %d, к отчёту %d", savesBefore, savedAtReport)
	}
	if cmdCode != remote.ErrCodeStale {
		t.Fatalf("команда во время последнего отчёта: %q, ждали stale", cmdCode)
	}
	if st := h.remoteStored(); st.LastSeq == 50 {
		t.Fatal("номер команды записан во время остановки")
	}
}

// Ловит (S67, R-4): сервер связи не отвечает — остановка службы ждёт дольше 5 с сверх обычного
// (Windows может не дождаться выключения), или последний отчёт повторяется.
func TestShutdownFinalReportBounded(t *testing.T) {
	r := newTestRelay(t)
	h, tok := remoteHarness(t)
	ph := pairPhone(t, h, tok, r)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	r.mu.Lock()
	r.onReport = func(s remote.Signed) {
		if reportOf(t, ph, s).Power != "" {
			select {
			case <-release:
			case <-time.After(10 * time.Second):
			}
		}
	}
	r.mu.Unlock()
	start := time.Now()
	h.svc.Shutdown(h.real.Now())
	if d := time.Since(start); d > finalReportWait+1500*time.Millisecond {
		t.Fatalf("остановка %s при недоступном сервере, ждали не больше %s + обычное", d, finalReportWait)
	}
	if n := len(powerReports(t, r, ph)); n != 1 {
		t.Fatalf("последних отчётов %d, ждали 1 (без повторов)", n)
	}
}

// Ловит (NFR-1, раздел 7): связь включена, но телефон не привязан — остановка шлёт отчёт в сеть.
func TestShutdownNoPhoneNoFinalReport(t *testing.T) {
	r := newTestRelay(t)
	h, tok := remoteHarness(t)
	h.setRemote(tok, true, r.url())
	waitRemoteCond(t, "регистрация компьютера", 5*time.Second, func() bool { return h.remoteView(tok).State == ipc.RemoteStateOnline })
	h.svc.Shutdown(h.real.Now())
	if n := r.reportCount(); n != 0 {
		t.Fatalf("отчётов без телефона: %d", n)
	}
}

// Ловит (D-119, R-10): уход в сон не шлёт отчёт «спит», выключает связь (после сна телефон ждёт
// повторной регистрации), не сохраняет учёт до отчёта; выход из сна не возвращает обычный отчёт;
// при вошедшем ребёнке пишется «выключен».
func TestPowerSuspendResume(t *testing.T) {
	r := newTestRelay(t)
	h, tok := remoteHarness(t)
	h.childLogsIn()
	ph := pairPhone(t, h, tok, r)
	h.store.mu.Lock()
	savesBefore := len(h.store.saves)
	h.store.mu.Unlock()
	at := h.real.Now()
	h.svc.OnPower(PowerSuspend, at)
	reps := powerReports(t, r, ph)
	if len(reps) != 1 || reps[0].Power != remote.PowerSleep || reps[0].PowerMs != at.UnixMilli() {
		t.Fatalf("отчёты с power: %+v; ждали один «sleep»", reps)
	}
	h.store.mu.Lock()
	saved := len(h.store.saves) > savesBefore
	h.store.mu.Unlock()
	if !saved {
		t.Fatal("учёт дня не сохранён перед сном")
	}
	if h.remoteLink() == nil {
		t.Fatal("связь выключена после сна")
	}
	before := r.reportCount()
	h.svc.OnPower(PowerResume, h.real.Now())
	waitRemoteCond(t, "обычный отчёт после сна", 5*time.Second, func() bool {
		return r.reportCount() > before && r.lastReport(t, ph).Power == ""
	})
}

// Ловит (R-10, быстрый запуск Windows 11): «Завершение работы» приходит службе событием сна —
// без вошедших пользователей телефон должен увидеть «выключен», а не «спит»; после включения
// (событие выхода из сна) обычные отчёты не возвращаются — телефон весь день пишет «выключен».
func TestPowerSuspendNoUsersIsOff(t *testing.T) {
	r := newTestRelay(t)
	h, tok := remoteHarness(t)
	ph := pairPhone(t, h, tok, r)
	h.svc.OnPower(PowerSuspend, h.real.Now())
	if reps := powerReports(t, r, ph); len(reps) != 1 || reps[0].Power != remote.PowerOff {
		t.Fatalf("отчёты с power: %+v; ждали «off» (никто не вошёл)", reps)
	}
	if h.remoteLink() == nil {
		t.Fatal("связь выключена после сна без вошедших пользователей")
	}
	before := r.reportCount()
	h.svc.OnPower(PowerResume, h.real.Now())
	waitRemoteCond(t, "обычный отчёт после включения из быстрого запуска", 5*time.Second, func() bool {
		return r.reportCount() > before && r.lastReport(t, ph).Power == ""
	})
}

// Ловит (S67): тестовое событие TestPower не доходит до того же пути, что событие диспетчера служб,
// или идёт под блокировкой службы (взаимная блокировка с отчётом).
func TestTestPowerCommand(t *testing.T) {
	r := newTestRelay(t)
	h, tok := remoteHarness(t)
	h.childLogsIn()
	ph := pairPhone(t, h, tok, r)
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.ok(adminPeer(), "", ipc.CmdTestPower, ipc.TestPowerRequest{Event: ipc.TestPowerSuspend}, nil)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("TestPower suspend не закончилась: отчёт под блокировкой службы?")
	}
	if reps := powerReports(t, r, ph); len(reps) != 1 || reps[0].Power != remote.PowerSleep {
		t.Fatalf("отчёты с power: %+v", reps)
	}
	before := r.reportCount()
	h.ok(adminPeer(), "", ipc.CmdTestPower, ipc.TestPowerRequest{Event: ipc.TestPowerResume}, nil)
	waitRemoteCond(t, "отчёт после TestPower resume", 5*time.Second, func() bool { return r.reportCount() > before })
	if rep := h.do(adminPeer(), "", ipc.CmdTestPower, ipc.TestPowerRequest{Event: "hibernate"}); rep.OK {
		t.Fatalf("неизвестное событие принято: %+v", rep)
	}
}
