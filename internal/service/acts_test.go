package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"pcblock/internal/core"
	"pcblock/internal/ipc"
	"pcblock/internal/remote"
)

// Действия телефона ждут компьютер (FR-49, D-126, протокол 1.7, раздел 5ж): ворота takeRemote,
// журнал действий remote.acts и итоги в отчёте (acts).

// actsEnv — служба с привязанным телефоном и ребёнком Миша; host и поколение связи.
type actsEnv struct {
	h   *harness
	tok string
	ph  opPhone
	id  int64
	gen int64
}

func newActsEnv(t *testing.T, opts ...hopt) *actsEnv {
	t.Helper()
	r := newTestRelay(t)
	h, tok := remoteHarness(t, opts...)
	ph := opsPhone(h, pairPhone(t, h, tok, r))
	return &actsEnv{h: h, tok: tok, ph: ph, id: h.childID(childSID), gen: h.remoteLink().Gen()}
}

func (e *actsEnv) host() remoteHost { return remoteHost{e.h.svc} }

// held — ворота ждущего действия op с id: exp — через 3 ч по настоящим часам, seq 1 (меньше любого
// принятого номера: ждущее действие номер не сверяет).
func (e *actsEnv) held(id, op string, child int64) remote.ActGate {
	return remote.ActGate{Seq: 1, Exp: e.h.real.Now().Add(3 * time.Hour).UnixMilli(), ID: id, Op: op, Child: child}
}

// storedActs — журнал действий в базе (как его прочитает служба после перезапуска).
func (h *harness) storedActs() []actRec {
	h.t.Helper()
	v, ok, _ := h.store.GetSetting(settingActs)
	if !ok {
		return nil
	}
	var out []actRec
	if err := json.Unmarshal([]byte(v), &out); err != nil {
		h.t.Fatal(err)
	}
	return out
}

// forgetActs — служба забывает прочитанный журнал действий (как после перезапуска).
func (h *harness) forgetActs() {
	h.svc.mu.Lock()
	h.svc.rem.acts = actsState{}
	h.svc.mu.Unlock()
}

// actsByID — итоги отчёта по id.
func actsByID(rows []remote.ActReport) map[string]remote.ActReport {
	out := map[string]remote.ActReport{}
	for _, r := range rows {
		out[r.ID] = r
	}
	return out
}

// Ловит (R-2, 5ж): ждущее «+15» сверяет seq с номером команд и, отправленное раньше выполненной
// команды, отклоняется как replay; или записывает свой seq, и следующая команда телефона —
// replay.
func TestHeldCmdIgnoresSeq(t *testing.T) {
	e := newActsEnv(t)
	host := e.host()
	if _, code, _ := host.ApplyCommand(e.gen, remote.ActGate{Seq: 5}, e.id, 15); code != "" {
		t.Fatalf("+15 с seq 5: %q", code)
	}
	msg, code, last := host.ApplyCommand(e.gen, e.held("a1", remote.OpExtra, e.id), e.id, 15)
	if code != "" || msg != "Добавлено 15 минут" || last != 5 {
		t.Fatalf("ждущее с seq 1: %q %q %d; ждали ok, lastSeq 5", msg, code, last)
	}
	if st := e.h.remoteStored(); st.LastSeq != 5 {
		t.Fatalf("ждущее записало номер: %d", st.LastSeq)
	}
	if _, code, _ := host.ApplyCommand(e.gen, remote.ActGate{Seq: 6}, e.id, 15); code != "" {
		t.Fatalf("команда 6 после ждущего: %q", code)
	}
	if st := e.h.engState(e.id); st.ExtraMin != 45 {
		t.Fatalf("доп. время %d, ждали 45", st.ExtraMin)
	}
}

// Ловит (Review Focus 1, PL-83): сервер выдал ждущее действие второй раз (ответ потерялся) — доп.
// время и журнал второй раз; или повтор отвечает не прежним итогом.
func TestHeldCmdRepeatSameID(t *testing.T) {
	e := newActsEnv(t)
	host := e.host()
	g := e.held("a1", remote.OpExtra, e.id)
	for i := 0; i < 2; i++ {
		if msg, code, _ := host.ApplyCommand(e.gen, g, e.id, 15); code != "" || msg != "Добавлено 15 минут" {
			t.Fatalf("выдача %d: %q %q", i+1, msg, code)
		}
	}
	if st := e.h.engState(e.id); st.ExtraMin != 15 {
		t.Fatalf("доп. время %d, ждали 15 (один раз)", st.ExtraMin)
	}
	if n := len(e.h.store.eventsOf(core.EvExtraTime)); n != 1 {
		t.Fatalf("журнал: %d записей, ждали 1", n)
	}
	st := e.h.storedActs()
	if len(st) != 1 || st[0].ID != "a1" || st[0].State != remote.ActDone || st[0].Message != "Добавлено 15 минут" || st[0].Op != remote.OpExtra || st[0].Child != e.id {
		t.Fatalf("журнал действий: %+v", st)
	}
	// Отказ тоже повторяется прежним итогом, без второй проверки.
	g2 := e.held("a2", remote.OpExtra, e.id)
	for i := 0; i < 2; i++ {
		if _, code, _ := host.ApplyCommand(e.gen, g2, e.id, 500); code != remote.ErrCodeRange {
			t.Fatalf("+500, выдача %d: %q", i+1, code)
		}
	}
	if len(e.h.storedActs()) != 2 {
		t.Fatalf("записей %d, ждали 2", len(e.h.storedActs()))
	}
}

// Ловит (5ж): действие, пришедшее после exp (компьютер включили на следующий день), выполняется;
// отказ не попадает в отчёт; повтор после отказа выполняет его.
func TestHeldCmdExpired(t *testing.T) {
	e := newActsEnv(t)
	host := e.host()
	now := e.h.real.Now().UnixMilli()
	late := remote.ActGate{Seq: 1, Exp: now - 1, ID: "late", Op: remote.OpExtra, Child: e.id}
	for i := 0; i < 2; i++ {
		if msg, code, _ := host.ApplyCommand(e.gen, late, e.id, 15); code != remote.ErrCodeExpired || msg != "" {
			t.Fatalf("после exp, выдача %d: %q %q", i+1, msg, code)
		}
	}
	if st := e.h.engState(e.id); st.ExtraMin != 0 || len(e.h.store.eventsOf(core.EvExtraTime)) != 0 {
		t.Fatalf("выполнено после exp: доп. время %d", st.ExtraMin)
	}
	// Ровно в exp — ещё в срок (часы компьютера не позже exp).
	edge := remote.ActGate{Seq: 1, Exp: now, ID: "edge", Op: remote.OpExtra, Child: e.id}
	if _, code, _ := host.ApplyCommand(e.gen, edge, e.id, 10); code != "" {
		t.Fatalf("в момент exp: %q", code)
	}
	got := actsByID(host.Acts())
	if a := got["late"]; a.State != remote.ActFailed || a.Error != remote.ErrCodeExpired || a.Op != remote.OpExtra || a.Child != e.id {
		t.Fatalf("отчёт late: %+v", a)
	}
	if a := got["edge"]; a.State != remote.ActDone || a.Message != "Добавлено 10 минут" {
		t.Fatalf("отчёт edge: %+v", a)
	}
}

// restartActs — служба остановлена и запущена заново на той же базе (связь включена в записи).
func restartActs(t *testing.T, e *actsEnv) *actsEnv {
	t.Helper()
	e.h.svc.Shutdown(e.h.real.Now())
	h2 := newHarness(t, withStore(e.h.store), withTestMode(TestMode{ClockSpeed: 1}))
	h2.real.Set(e.h.real.Now())
	h2.clock.Set(e.h.clock.Now())
	h2.start()
	t.Cleanup(func() { h2.svc.Shutdown(h2.real.Now()) })
	waitRemoteCond(t, "связь после перезапуска", 5*time.Second, func() bool { return h2.remoteLink() != nil })
	return &actsEnv{h: h2, id: e.id, gen: h2.remoteLink().Gen()}
}

// Ловит (Review Focus 1, 5ж): после перезапуска службы журнал действий потерян — повтор того же id
// добавляет время второй раз; действие, итог которого не записался (компьютер выключился), при
// повторе выполняется вместо «unknown».
func TestHeldCmdSurvivesRestart(t *testing.T) {
	e := newActsEnv(t)
	host := e.host()
	if _, code, _ := host.ApplyCommand(e.gen, e.held("a1", remote.OpExtra, e.id), e.id, 15); code != "" {
		t.Fatal(code)
	}
	// Итог второго действия не записался: в базе остаётся «взято» без итога.
	writes := 0
	e.h.store.mu.Lock()
	e.h.store.setSettingErr = func(key string) error {
		if key != settingActs {
			return nil
		}
		writes++
		if writes == 2 {
			return errors.New("диск")
		}
		return nil
	}
	e.h.store.mu.Unlock()
	if msg, code, _ := host.ApplyCommand(e.gen, e.held("a2", remote.OpExtra, e.id), e.id, 10); code != "" || msg != "Добавлено 10 минут" {
		t.Fatalf("a2: %q %q", msg, code)
	}
	e.h.store.mu.Lock()
	e.h.store.setSettingErr = nil
	e.h.store.mu.Unlock()

	e2 := restartActs(t, e)
	host2 := e2.host()
	if msg, code, _ := host2.ApplyCommand(e2.gen, e.held("a1", remote.OpExtra, e.id), e.id, 15); code != "" || msg != "Добавлено 15 минут" {
		t.Fatalf("повтор a1 после перезапуска: %q %q", msg, code)
	}
	if msg, code, _ := host2.ApplyCommand(e2.gen, e.held("a2", remote.OpExtra, e.id), e.id, 10); code != remote.ErrCodeUnknown || msg != "" {
		t.Fatalf("повтор a2 без итога: %q %q, ждали unknown", msg, code)
	}
	if st := e2.h.engState(e.id); st.ExtraMin != 25 {
		t.Fatalf("доп. время после повторов %d, ждали 25", st.ExtraMin)
	}
	// «Взято» без итога в отчёте — unknown (не сразу: действие могло ещё идти).
	if a, ok := actsByID(host2.Acts())["a2"]; ok {
		t.Fatalf("свежее «взято» в отчёте: %+v", a)
	}
	e2.h.real.Advance(actBusy + time.Second)
	if a := actsByID(host2.Acts())["a2"]; a.State != remote.ActUnknown || a.Message != "" || a.Error != "" {
		t.Fatalf("a2 в отчёте: %+v, ждали unknown", a)
	}
}

// Ловит (Review Focus 2, PL-98): ждущий rulesSet по устаревшей версии перезаписывает правила,
// изменённые на компьютере, или отказ changed не попадает в отчёт.
func TestHeldRulesChanged(t *testing.T) {
	e := newRulesEnv(t)
	got := e.get().Rules
	ls := append([]remote.RuleLimit(nil), got.Limits...)
	ls[0].TotalMin = 90
	c := remote.Command{Op: remote.OpRulesSet, Child: e.id, HasLimits: true, Limits: ls, LimitsVer: "old-version"}
	g := remote.ActGate{Seq: 1, Exp: e.h.real.Now().Add(time.Hour).UnixMilli(), ID: "r1", Op: remote.OpRulesSet, Child: e.id}
	for i := 0; i < 2; i++ {
		out := remoteHost{e.h.svc}.ApplyRules(e.gen, g, c)
		if out.Code != remote.ErrCodeChanged || out.Rules == nil || out.Rules.LimitsVer != got.LimitsVer {
			t.Fatalf("выдача %d: %+v", i+1, out)
		}
	}
	if w := e.windowRules(); w.Limits[0].TotalMin != 60 || e.settingsJournal() != "" {
		t.Fatalf("правила перезаписаны: %+v, журнал %q", w.Limits[0], e.settingsJournal())
	}
	if a := actsByID(remoteHost{e.h.svc}.Acts())["r1"]; a.State != remote.ActFailed || a.Error != remote.ErrCodeChanged || a.Op != remote.OpRulesSet {
		t.Fatalf("отчёт: %+v", a)
	}
}

// Ловит (П3а): ждущий rulesSet с неверными правилами отсекается проверкой до ворот — отказ invalid
// не записан по id, телефон не узнаёт его из acts; повтор не отвечает тем же полем.
func TestHeldRulesInvalidRecorded(t *testing.T) {
	e := newRulesEnv(t)
	got := e.get().Rules
	ls := append([]remote.RuleLimit(nil), got.Limits...)
	ls[0].TotalMin = 25 * 60
	c := remote.Command{Op: remote.OpRulesSet, Child: e.id, HasLimits: true, Limits: ls, LimitsVer: got.LimitsVer}
	g := remote.ActGate{Seq: 1, Exp: e.h.real.Now().Add(time.Hour).UnixMilli(), ID: "inv", Op: remote.OpRulesSet, Child: e.id}
	for i := 0; i < 2; i++ {
		out := remoteHost{e.h.svc}.ApplyRules(e.gen, g, c)
		if out.Code != remote.ErrCodeInvalid || out.Field != "limits.1" || out.Msg != "Не больше 24 ч" {
			t.Fatalf("выдача %d: %+v", i+1, out)
		}
	}
	a := actsByID(remoteHost{e.h.svc}.Acts())["inv"]
	if a.State != remote.ActFailed || a.Error != remote.ErrCodeInvalid || a.Message != "Не больше 24 ч" {
		t.Fatalf("отчёт: %+v", a)
	}
	if len(e.h.storedActs()) != 1 {
		t.Fatalf("записей %d", len(e.h.storedActs()))
	}
	// Промежуток запретных часов — с номером промежутка и при повторе.
	c = remote.Command{Op: remote.OpRulesSet, Child: e.id, HasForbid: true, Forbid: []remote.RuleInterval{{Weekday: 1, StartMin: 60, EndMin: 120}, {Weekday: 2, StartMin: 60, EndMin: 60}}, ForbidVer: got.ForbidVer}
	g.ID = "inv2"
	for i := 0; i < 2; i++ {
		out := remoteHost{e.h.svc}.ApplyRules(e.gen, g, c)
		if out.Code != remote.ErrCodeInvalid || out.ForbidIdx == nil || *out.ForbidIdx != 1 || out.Field != ipc.FieldEnd {
			t.Fatalf("промежуток, выдача %d: %+v", i+1, out)
		}
	}
}

// Ловит (раздел 6): отчёт несёт не те итоги (старше суток, не по убыванию времени, больше 20, без
// отказов) или null вместо [].
func TestActsInReport(t *testing.T) {
	e := newActsEnv(t)
	host := e.host()
	if got := host.Acts(); got == nil || len(got) != 0 {
		t.Fatalf("пустой журнал: %#v, ждали []", got)
	}
	if _, code, _ := host.ApplyCommand(e.gen, e.held("old", remote.OpExtra, e.id), e.id, 5); code != "" {
		t.Fatal(code)
	}
	e.h.real.Advance(25 * time.Hour)
	for i := 0; i < remote.MaxActs+3; i++ {
		e.h.real.Advance(time.Second)
		delta := 1
		if i == 0 {
			delta = 500 // range
		}
		host.ApplyCommand(e.gen, e.held(fmt.Sprintf("n%02d", i), remote.OpExtra, e.id), e.id, delta)
	}
	got := host.Acts()
	if len(got) != remote.MaxActs {
		t.Fatalf("строк %d, ждали %d", len(got), remote.MaxActs)
	}
	if got[0].ID != "n22" || got[remote.MaxActs-1].ID != "n03" {
		t.Fatalf("порядок: первая %s, последняя %s; ждали n22 … n03", got[0].ID, got[remote.MaxActs-1].ID)
	}
	for i := 1; i < len(got); i++ {
		if got[i].AtMs > got[i-1].AtMs {
			t.Fatalf("не по убыванию atMs: %+v", got)
		}
	}
	if a := got[0]; a.State != remote.ActDone || a.Message != "Добавлено 1 минуту" || a.Op != remote.OpExtra || a.Child != e.id || a.AtMs != e.h.real.Now().UnixMilli() {
		t.Fatalf("строка n22: %+v", a)
	}
	// Отказ — в отчёте (до урезания — среди последних 23).
	e.h.real.Advance(time.Second)
	host.ApplyCommand(e.gen, e.held("bad", remote.OpExtra, e.id), e.id, -500)
	if a := host.Acts()[0]; a.ID != "bad" || a.State != remote.ActFailed || a.Error != remote.ErrCodeRange {
		t.Fatalf("отказ: %+v", a)
	}
	for _, a := range host.Acts() {
		if a.ID == "old" {
			t.Fatalf("итог старше суток в отчёте: %+v", a)
		}
	}
}

// Ловит (PL-93): журнал действий не прочитался или не записался — ждущее действие выполняется «на
// всякий случай» (после перезапуска повтор выполнил бы его второй раз), а не stale.
func TestActsBrokenStale(t *testing.T) {
	e := newActsEnv(t)
	host := e.host()
	e.h.forgetActs()
	e.h.store.mu.Lock()
	e.h.store.failGetSetting = true
	e.h.store.mu.Unlock()
	if msg, code, _ := host.ApplyCommand(e.gen, e.held("a1", remote.OpExtra, e.id), e.id, 15); code != remote.ErrCodeStale || msg != "" {
		t.Fatalf("журнал не прочитан: %q %q", msg, code)
	}
	if _, _, final := host.RecordAct(e.gen, e.held("r1", remote.OpExtra, e.id), remote.ErrCodeRange); final {
		t.Fatal("RecordAct при непрочитанном журнале — окончательный итог")
	}
	if got := host.Acts(); got == nil || len(got) != 0 {
		t.Fatalf("отчёт при непрочитанном журнале: %#v", got)
	}
	e.h.store.mu.Lock()
	e.h.store.failGetSetting = false
	e.h.store.setSettingErr = func(key string) error {
		if key == settingActs {
			return errors.New("диск")
		}
		return nil
	}
	e.h.store.mu.Unlock()
	if _, code, _ := host.ApplyCommand(e.gen, e.held("a1", remote.OpExtra, e.id), e.id, 15); code != remote.ErrCodeStale {
		t.Fatalf("«взято» не записано: %q", code)
	}
	if _, code, _ := host.ApplyCommand(e.gen, remote.ActGate{Seq: 1, Exp: 1, ID: "late", Op: remote.OpExtra, Child: e.id}, e.id, 15); code != remote.ErrCodeStale {
		t.Fatalf("expired не записан: %q, ждали stale (сервер выдаст снова)", code)
	}
	if st := e.h.engState(e.id); st.ExtraMin != 0 {
		t.Fatalf("выполнено без записи: %d", st.ExtraMin)
	}
	e.h.store.mu.Lock()
	e.h.store.setSettingErr = nil
	e.h.store.mu.Unlock()
	if _, code, _ := host.ApplyCommand(e.gen, e.held("a1", remote.OpExtra, e.id), e.id, 15); code != "" {
		t.Fatalf("после починки: %q", code)
	}
	if st := e.h.engState(e.id); st.ExtraMin != 15 || len(e.h.storedActs()) != 1 {
		t.Fatalf("доп. время %d, записей %d", st.ExtraMin, len(e.h.storedActs()))
	}
}

// Ловит (PL-64, PL-93): испорченная запись журнала действий считалась пустым журналом — сервер
// выдаёт уже выполненное действие снова, и оно проходит второй раз; строка в журнал работы на каждое
// действие; испорченная запись затирается раньше, чем истёк срок хранения всех записей, которые в
// ней могли быть (граница забывается при перезапуске службы); или служба застревает навсегда.
func TestActsCorruptStale(t *testing.T) {
	e := newActsEnv(t)
	host := e.host()
	const garbage = `[{"id":"a1","state":"done"` // оборвана посреди записи
	e.h.store.SetSetting(settingActs, garbage)
	e.h.forgetActs()
	for i := 0; i < 3; i++ {
		if msg, code, _ := host.ApplyCommand(e.gen, e.held("a1", remote.OpExtra, e.id), e.id, 15); code != remote.ErrCodeStale || msg != "" {
			t.Fatalf("испорченный журнал, выдача %d: %q %q; ждали stale", i+1, msg, code)
		}
		e.h.real.Advance(2 * time.Minute) // мимо предела частоты строк журнала работы
	}
	if _, _, final := host.RecordAct(e.gen, e.held("r1", remote.OpExtra, e.id), remote.ErrCodeRange); final {
		t.Fatal("RecordAct при испорченном журнале — окончательный итог")
	}
	if got := host.Acts(); got == nil || len(got) != 0 {
		t.Fatalf("отчёт при испорченном журнале: %#v", got)
	}
	if st := e.h.engState(e.id); st.ExtraMin != 0 {
		t.Fatalf("выполнено при испорченном журнале: доп. время %d", st.ExtraMin)
	}
	if n := strings.Count(e.h.logText(), "журнал действий испорчен"); n != 1 {
		t.Fatalf("строк о порче %d, ждали 1:\n%s", n, e.h.logText())
	}
	if v, _, _ := e.h.store.GetSetting(settingActs); v != garbage {
		t.Fatalf("испорченная запись затёрта до срока: %q", v)
	}
	// Перезапуск службы: граница не сдвигается и не забывается. Последнее изменение записи — не позже
	// первой встречи порчи (дальше служба её не пишет): всё, что в ней могло быть, хранится не дольше
	// exp ≤ ts + 26 ч, ts ≤ взятие + 5 мин, и сутки с итога.
	e.h.forgetActs()
	e.h.real.Advance(remote.MaxNoteHold + remote.MaxSkew - 7*time.Minute) // за минуту до границы
	if _, code, _ := host.ApplyCommand(e.gen, e.held("a1", remote.OpExtra, e.id), e.id, 15); code != remote.ErrCodeStale {
		t.Fatalf("до границы после перезапуска: %q, ждали stale", code)
	}
	e.h.real.Advance(2 * time.Minute)
	if msg, code, _ := host.ApplyCommand(e.gen, e.held("a1", remote.OpExtra, e.id), e.id, 15); code != "" || msg != "Добавлено 15 минут" {
		t.Fatalf("после границы: %q %q, ждали выполнено", msg, code)
	}
	if st := e.h.engState(e.id); st.ExtraMin != 15 {
		t.Fatalf("доп. время %d, ждали 15", st.ExtraMin)
	}
	if st := e.h.storedActs(); len(st) != 1 || st[0].ID != "a1" || st[0].State != remote.ActDone {
		t.Fatalf("журнал после сброса: %+v", st)
	}
	if n := strings.Count(e.h.logText(), "журнал действий начат заново"); n != 1 {
		t.Fatalf("строк о сбросе %d, ждали 1:\n%s", n, e.h.logText())
	}
	// Порча снова — новая граница от новой встречи, а не прежняя.
	e.h.store.SetSetting(settingActs, garbage)
	e.h.forgetActs()
	if _, code, _ := host.ApplyCommand(e.gen, e.held("a2", remote.OpExtra, e.id), e.id, 15); code != remote.ErrCodeStale {
		t.Fatalf("новая порча: %q, ждали stale", code)
	}
}

// Ловит (П3в): журнал действий растёт без предела или вытесняет живые записи (их повтор выполнился
// бы второй раз); переполненный — пишет новое вместо stale.
func TestActsFullStale(t *testing.T) {
	e := newActsEnv(t)
	host := e.host()
	now := e.h.real.Now().UnixMilli()
	list := make([]actRec, 0, actStoreMax)
	for i := 0; i < actStoreMax; i++ {
		list = append(list, actRec{ID: fmt.Sprintf("x%04d", i), Child: e.id, Op: remote.OpExtra, State: remote.ActDone, Message: "Добавлено 1 минуту", AtMs: now - int64(i), ExpMs: now + 3_600_000})
	}
	raw, _ := json.Marshal(list)
	e.h.store.SetSetting(settingActs, string(raw))
	e.h.forgetActs()
	if _, code, _ := host.ApplyCommand(e.gen, e.held("new", remote.OpExtra, e.id), e.id, 15); code != remote.ErrCodeStale {
		t.Fatalf("сверх предела: %q, ждали stale", code)
	}
	if _, _, final := host.RecordAct(e.gen, e.held("new2", remote.OpExtra, e.id), remote.ErrCodeRange); final {
		t.Fatal("RecordAct сверх предела записан")
	}
	if msg, code, _ := host.ApplyCommand(e.gen, e.held("x0000", remote.OpExtra, e.id), e.id, 1); code != "" || msg != "Добавлено 1 минуту" {
		t.Fatalf("повтор живой записи при полном журнале: %q %q", msg, code)
	}
	if st := e.h.engState(e.id); st.ExtraMin != 0 || len(e.h.storedActs()) != actStoreMax {
		t.Fatalf("доп. время %d, записей %d", st.ExtraMin, len(e.h.storedActs()))
	}
	// Срок хранения прошёл (exp прошёл и сутки с итога) — запись вытесняется, новое принимается.
	e.h.real.Advance(25 * time.Hour)
	if _, code, _ := host.ApplyCommand(e.gen, e.held("new", remote.OpExtra, e.id), e.id, 15); code != "" {
		t.Fatalf("после срока хранения: %q", code)
	}
	if st := e.h.storedActs(); len(st) != 1 || st[0].ID != "new" {
		t.Fatalf("после вытеснения: %d записей", len(st))
	}
}

// Ловит (5ж, П3): отказ связи до службы (range, stale по ts) не записан по id — телефон не узнаёт
// его из acts; повтор отвечает не прежним итогом; чужое поколение пишет.
func TestRecordAct(t *testing.T) {
	e := newActsEnv(t)
	host := e.host()
	g := e.held("r1", remote.OpBankAdd, e.id)
	for i := 0; i < 2; i++ {
		if msg, code, final := host.RecordAct(e.gen, g, remote.ErrCodeRange); msg != "" || code != remote.ErrCodeRange || !final {
			t.Fatalf("range, выдача %d: %q %q %v", i+1, msg, code, final)
		}
	}
	// stale по ts — окончательный итог, и повтор — тоже (иначе сервер выдаёт его до exp).
	gs := e.held("s1", remote.OpExtra, e.id)
	for i := 0; i < 2; i++ {
		if _, code, final := host.RecordAct(e.gen, gs, remote.ErrCodeStale); code != remote.ErrCodeStale || !final {
			t.Fatalf("stale, выдача %d: %q %v", i+1, code, final)
		}
	}
	// Часы компьютера догнали, повтор s1 прошёл проверку ts: прежний stale — окончательный (особый код
	// ворот, связь отвечает им как stale), без эффекта.
	if _, code, _ := host.ApplyCommand(e.gen, gs, e.id, 15); code != remote.ErrCodeStaleFinal {
		t.Fatalf("повтор stale через Apply: %q", code)
	}
	// Выполненное раньше — прежний итог, ничего не переписано.
	ga := e.held("a1", remote.OpExtra, e.id)
	host.ApplyCommand(e.gen, ga, e.id, 15)
	if msg, code, final := host.RecordAct(e.gen, ga, remote.ErrCodeRange); msg != "Добавлено 15 минут" || code != "" || !final {
		t.Fatalf("повтор выполненного: %q %q %v", msg, code, final)
	}
	if _, _, final := host.RecordAct(e.gen+1000, e.held("r9", remote.OpExtra, e.id), remote.ErrCodeRange); final {
		t.Fatal("чужое поколение записало итог")
	}
	got := actsByID(host.Acts())
	if a := got["r1"]; a.State != remote.ActFailed || a.Error != remote.ErrCodeRange || a.Op != remote.OpBankAdd || a.Child != e.id {
		t.Fatalf("r1: %+v", a)
	}
	if a := got["s1"]; a.State != remote.ActFailed || a.Error != remote.ErrCodeStale {
		t.Fatalf("s1: %+v", a)
	}
	if a := got["a1"]; a.State != remote.ActDone {
		t.Fatalf("a1 переписан: %+v", a)
	}
	if _, ok := got["r9"]; ok || len(e.h.storedActs()) != 3 {
		t.Fatalf("записей %d", len(e.h.storedActs()))
	}
}

// Ловит (PL-93, Review Focus 1): сбой записи после «взято» (копилка не записалась) отвечает stale —
// сервер выдаёт действие снова, и повтор при живой базе кладёт минуты, хотя первая попытка могла
// пройти наполовину; или отвечает ok.
func TestHeldStoreFailureUnknown(t *testing.T) {
	e := newActsEnv(t)
	host := e.host()
	e.h.store.mu.Lock()
	e.h.store.failAppendBonus = true
	e.h.store.mu.Unlock()
	g := e.held("b1", remote.OpBankAdd, e.id)
	if msg, code, _ := host.ApplyBank(e.gen, g, e.id, remote.OpBankAdd, 30); code != remote.ErrCodeUnknown || msg != "" {
		t.Fatalf("сбой копилки: %q %q, ждали unknown", msg, code)
	}
	e.h.store.mu.Lock()
	e.h.store.failAppendBonus = false
	e.h.store.mu.Unlock()
	if _, code, _ := host.ApplyBank(e.gen, g, e.id, remote.OpBankAdd, 30); code != remote.ErrCodeUnknown {
		t.Fatalf("повтор: %q", code)
	}
	if e.h.bonusOf(e.id) != 0 {
		t.Fatalf("копилка %d", e.h.bonusOf(e.id))
	}
	// Сбой чтения до эффекта (правила не прочитались) — запись снята, сервер выдаст снова, повтор
	// выполнит (а не «итог неизвестен»).
	h := e.h
	rules := host.ApplyRules(e.gen, remote.ActGate{Seq: 1}, remote.Command{Op: remote.OpRulesGet, Child: e.id}).Rules
	ls := append([]remote.RuleLimit(nil), rules.Limits...)
	ls[0].TotalMin = 90
	c := remote.Command{Op: remote.OpRulesSet, Child: e.id, HasLimits: true, Limits: ls, LimitsVer: rules.LimitsVer}
	gr := e.held("r1", remote.OpRulesSet, e.id)
	h.store.mu.Lock()
	h.store.failLimits = true
	h.store.mu.Unlock()
	if out := host.ApplyRules(e.gen, gr, c); out.Code != remote.ErrCodeStale {
		t.Fatalf("сбой чтения до эффекта: %+v, ждали stale", out)
	}
	for _, r := range h.storedActs() {
		if r.ID == "r1" {
			t.Fatalf("запись после сбоя до эффекта осталась: %+v", r)
		}
	}
	h.store.mu.Lock()
	h.store.failLimits = false
	h.store.mu.Unlock()
	if out := host.ApplyRules(e.gen, gr, c); out.Code != "" || out.Msg != textSaved {
		t.Fatalf("повтор после починки: %+v", out)
	}
}

// Ловит (П2): повтор ждущего promoGen отвечает без новых кодов (телефон не покажет «Скопировать
// все») или придумывает коды второй раз.
func TestHeldPromoRepeat(t *testing.T) {
	e := newActsEnv(t)
	host := e.host()
	c := remote.Command{Op: remote.OpPromoGen, Count: 3, Len: 6, Charset: "letters", Min: 15}
	g := e.held("p1", remote.OpPromoGen, 0)
	first := host.ApplyPromo(e.gen, g, c)
	if first.Code != "" || len(first.Codes) != 3 || first.List == nil || len(first.List.Active) != 3 {
		t.Fatalf("promoGen: %+v", first)
	}
	again := host.ApplyPromo(e.gen, g, c)
	if again.Code != "" || again.Msg != first.Msg || !reflect.DeepEqual(again.Codes, first.Codes) || again.List == nil || len(again.List.Active) != 3 {
		t.Fatalf("повтор: %+v, первый %+v", again, first)
	}
	if n := len(e.h.store.eventsOf(evPromoGenerate)); n != 1 {
		t.Fatalf("журнал: %d", n)
	}
	// Отказ promo_exists — со списком и при повторе.
	cc := remote.Command{Op: remote.OpPromoCreate, Code: first.Codes[0], Min: 30}
	gc := e.held("p2", remote.OpPromoCreate, 0)
	for i := 0; i < 2; i++ {
		out := host.ApplyPromo(e.gen, gc, cc)
		if out.Code != remote.ErrCodePromoExists || out.List == nil || len(out.List.Active) != 3 {
			t.Fatalf("promo_exists, выдача %d: %+v", i+1, out)
		}
	}
}

// Ловит (П2, все Apply*): одно из действий идёт мимо ворот — сверяет seq (ждущее с seq 1 после
// команды 5 — replay) или выполняется второй раз при повторе id.
func TestHeldAllOpsGate(t *testing.T) {
	e := newActsEnv(t, withPrograms(typicalScan()))
	host := e.host()
	if _, code, _ := host.ApplyCommand(e.gen, remote.ActGate{Seq: 5}, e.id, 5); code != "" {
		t.Fatal(code)
	}
	h := e.h
	h.store.AddPendingAttempt(PendingProgram{Path: pathSuperGame, Name: "SuperGame"}, e.id, h.real.Now().UnixMilli())
	if _, err := h.store.CreatePromo("DEL1", 30); err != nil {
		t.Fatal(err)
	}
	rules := remoteHost{h.svc}.ApplyRules(e.gen, remote.ActGate{Seq: 6}, remote.Command{Op: remote.OpRulesGet, Child: e.id}).Rules
	ls := append([]remote.RuleLimit(nil), rules.Limits...)
	ls[0].TotalMin = 90
	type res struct{ msg, code string }
	cases := []struct {
		name string
		op   string
		run  func(g remote.ActGate) res
	}{
		{"noForbidden", remote.OpNoForbidden, func(g remote.ActGate) res {
			m, c, _ := host.ApplyNoForbidden(e.gen, g, e.id)
			return res{m, c}
		}},
		{"breakSet", remote.OpBreakSet, func(g remote.ActGate) res { m, c, _ := host.ApplyBreakSet(e.gen, g, e.id, true); return res{m, c} }},
		{"endBreak", remote.OpEndBreak, func(g remote.ActGate) res { m, c, _ := host.ApplyEndBreak(e.gen, g, e.id); return res{m, c} }},
		{"bankAdd", remote.OpBankAdd, func(g remote.ActGate) res {
			m, c, _ := host.ApplyBank(e.gen, g, e.id, remote.OpBankAdd, 30)
			return res{m, c}
		}},
		{"bankClear", remote.OpBankClear, func(g remote.ActGate) res {
			m, c, _ := host.ApplyBank(e.gen, g, e.id, remote.OpBankClear, 0)
			return res{m, c}
		}},
		{"promoCreate", remote.OpPromoCreate, func(g remote.ActGate) res {
			o := host.ApplyPromo(e.gen, g, remote.Command{Op: remote.OpPromoCreate, Code: "NEW1", Min: 30})
			return res{o.Msg, o.Code}
		}},
		{"promoDelete", remote.OpPromoDelete, func(g remote.ActGate) res {
			o := host.ApplyPromo(e.gen, g, remote.Command{Op: remote.OpPromoDelete, Code: "DEL1"})
			return res{o.Msg, o.Code}
		}},
		{"decide", remote.OpDecide, func(g remote.ActGate) res {
			m, c, _ := host.ApplyDecide(e.gen, g, remote.PendingKey(pathSuperGame), "games")
			return res{m, c}
		}},
		{"rulesSet", remote.OpRulesSet, func(g remote.ActGate) res {
			o := host.ApplyRules(e.gen, g, remote.Command{Op: remote.OpRulesSet, Child: e.id, HasLimits: true, Limits: ls, LimitsVer: rules.LimitsVer})
			return res{o.Msg, o.Code}
		}},
	}
	for _, tc := range cases {
		g := e.held("g-"+tc.name, tc.op, e.id)
		first := tc.run(g)
		if first.code != "" {
			t.Fatalf("%s: %+v, ждали ok (seq 1 после 5 — не replay)", tc.name, first)
		}
		if again := tc.run(g); again != first {
			t.Fatalf("%s: повтор %+v, первый %+v", tc.name, again, first)
		}
	}
	if st := h.remoteStored(); st.LastSeq != 6 {
		t.Fatalf("ждущие записали номер: %d", st.LastSeq)
	}
	if b := h.bonusOf(e.id); b != 0 {
		t.Fatalf("копилка %d: положили и обнулили по разу — 0", b)
	}
	if n := len(h.store.eventsOf(evBonusGrant)); n != 1 {
		t.Fatalf("начислений %d", n)
	}
	got := actsByID(host.Acts())
	for _, tc := range cases {
		if a := got["g-"+tc.name]; a.State != remote.ActDone || a.Op != tc.op || a.Message == "" {
			t.Fatalf("%s в отчёте: %+v", tc.name, a)
		}
	}
}

// heldOp — ждущее действие с exp и id через связь (подпись, CheckCommand, ответ cmdr).
func (p opPhone) heldOp(id string, seq, child int64, op string, delta int, ts time.Time, exp int64) remote.CmdResult {
	p.t.Helper()
	c := remote.Command{V: remote.ProtoVersion, T: remote.TypeCmd, PC: p.pcID, Phone: p.id, Seq: seq, TS: ts.UnixMilli(),
		ExpRaw: json.RawMessage(fmt.Sprint(exp)), IDRaw: json.RawMessage(`"` + id + `"`), Child: child, Delta: delta, Op: op}
	return p.sendCmd(p.key, c)
}

// Ловит (S68, полный путь связи): exp и id из подписанных данных не доходят до ворот службы —
// ждущее «+15» с seq 1 после команды 5 отклоняется как replay; отказ по ts не записан в acts.
func TestHeldThroughLink(t *testing.T) {
	e := newActsEnv(t)
	now := e.h.real.Now()
	exp := now.Add(3 * time.Hour).UnixMilli()
	if res := e.ph.command(5, e.id, 15, now); !res.OK {
		t.Fatalf("+15: %+v", res)
	}
	res := e.ph.heldOp("viaLink1", 1, e.id, "", 15, now, exp)
	if !res.OK || res.Message != "Добавлено 15 минут" {
		t.Fatalf("ждущее через связь: %+v", res)
	}
	if res := e.ph.heldOp("viaLink1", 1, e.id, "", 15, now, exp); !res.OK || res.Message != "Добавлено 15 минут" {
		t.Fatalf("повтор через связь: %+v", res)
	}
	if st := e.h.engState(e.id); st.ExtraMin != 30 {
		t.Fatalf("доп. время %d, ждали 30", st.ExtraMin)
	}
	// Часы телефона на 10 мин впереди компьютера — stale, записан по id и в отчёте; повтор — тоже ответ.
	ahead := now.Add(10 * time.Minute)
	for i := 0; i < 2; i++ {
		if res := e.ph.heldOp("ahead1", 1, e.id, "", 15, ahead, ahead.Add(time.Hour).UnixMilli()); res.OK || res.Error != remote.ErrCodeStale {
			t.Fatalf("ts впереди, выдача %d: %+v", i+1, res)
		}
	}
	got := actsByID(e.host().Acts())
	if a := got["ahead1"]; a.State != remote.ActFailed || a.Error != remote.ErrCodeStale {
		t.Fatalf("отчёт ahead1: %+v", a)
	}
	if a := got["viaLink1"]; a.State != remote.ActDone || a.Op != remote.OpExtra {
		t.Fatalf("отчёт viaLink1: %+v", a)
	}
	if !strings.Contains(fmt.Sprint(e.h.storedActs()), "ahead1") {
		t.Fatal("отказ по ts не в базе")
	}
}
