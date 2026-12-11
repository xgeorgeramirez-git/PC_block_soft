package service

import (
	"encoding/json"
	"strings"
	"testing"

	"pcblock/internal/core"
	"pcblock/internal/ipc"
	"pcblock/internal/remote"
)

// Лимиты и запретные часы с телефона (FR-48, протокол 5е, S69, S70): та же функция записи, что
// «Сохранить» окна (PL-83), сбой чтения — stale (PL-93), версии правил (R-9).

// rulesEnv — служба с привязанным телефоном; host и поколение связи.
type rulesEnv struct {
	h   *harness
	tok string
	id  int64
	gen int64
	seq int64
}

func newRulesEnv(t *testing.T, opts ...hopt) *rulesEnv {
	t.Helper()
	r := newTestRelay(t)
	h, tok := remoteHarness(t, opts...)
	pairPhone(t, h, tok, r)
	return &rulesEnv{h: h, tok: tok, id: h.childID(childSID), gen: h.remoteLink().Gen()}
}

func (e *rulesEnv) apply(c remote.Command) remote.RulesOutcome {
	e.h.t.Helper()
	if c.Seq == 0 {
		e.seq++
		c.Seq = e.seq
	}
	if c.Child == 0 {
		c.Child = e.id
	}
	return remoteHost{e.h.svc}.ApplyRules(e.gen, remote.GateOf(c), c)
}

func (e *rulesEnv) get() remote.RulesOutcome {
	e.h.t.Helper()
	out := e.apply(remote.Command{Op: remote.OpRulesGet})
	if out.Code != "" || out.Rules == nil {
		e.h.t.Fatalf("rulesGet: %+v", out)
	}
	return out
}

// setLimits — rulesSet только лимитов: дни из got с правкой edit.
func (e *rulesEnv) setLimits(got *remote.Rules, edit func(ls []remote.RuleLimit)) remote.RulesOutcome {
	e.h.t.Helper()
	ls := append([]remote.RuleLimit(nil), got.Limits...)
	edit(ls)
	return e.apply(remote.Command{Op: remote.OpRulesSet, HasLimits: true, Limits: ls, LimitsVer: got.LimitsVer})
}

func (e *rulesEnv) setForbid(ver string, ivs ...remote.RuleInterval) remote.RulesOutcome {
	e.h.t.Helper()
	return e.apply(remote.Command{Op: remote.OpRulesSet, HasForbid: true, Forbid: ivs, ForbidVer: ver})
}

func (e *rulesEnv) windowRules() ipc.ChildRules {
	e.h.t.Helper()
	var r ipc.ChildRules
	e.h.ok(adminPeer(), e.tok, ipc.CmdGetChildRules, ipc.ChildRequest{ChildID: e.id}, &r)
	return r
}

func (e *rulesEnv) windowForbid() []ipc.Interval {
	e.h.t.Helper()
	var r ipc.GetScheduleReply
	e.h.ok(adminPeer(), e.tok, ipc.CmdGetSchedule, ipc.GetScheduleRequest{ChildID: e.id}, &r)
	return r.Intervals
}

func (e *rulesEnv) settingsJournal() string {
	return strings.Join(e.h.journalTexts(evSettingsChanged), "|")
}

// Ловит (5е, R-9): rulesGet отдаёт не 7 дней, null вместо [] у пустых запретных часов, версии меняются
// от чтения к чтению (каждое сохранение телефона упало бы в changed); чтение не тратит seq.
func TestRulesGetFromPhone(t *testing.T) {
	e := newRulesEnv(t)
	a := e.get()
	if len(a.Rules.Limits) != 7 || a.Rules.Limits[0].Weekday != 1 || a.Rules.Limits[0].TotalMin != 60 || !a.Rules.Limits[0].GamesUnlimited {
		t.Fatalf("лимиты: %+v", a.Rules.Limits)
	}
	if a.Rules.Forbid == nil || len(a.Rules.Forbid) != 0 || a.Rules.Child != e.id {
		t.Fatalf("запретные часы: %#v, ребёнок %d", a.Rules.Forbid, a.Rules.Child)
	}
	if a.Rules.LimitsVer == "" || a.Rules.ForbidVer == "" || a.Rules.LimitsVer == a.Rules.ForbidVer {
		t.Fatalf("версии: %q %q", a.Rules.LimitsVer, a.Rules.ForbidVer)
	}
	if a.LastSeq != 1 || e.h.remoteStored().LastSeq != 1 {
		t.Fatalf("seq чтения: ответ %d, записан %d; ждали 1 (чтение тратит номер)", a.LastSeq, e.h.remoteStored().LastSeq)
	}
	b := e.get()
	if b.Rules.LimitsVer != a.Rules.LimitsVer || b.Rules.ForbidVer != a.Rules.ForbidVer {
		t.Fatalf("версии повторного чтения: %q/%q, ждали %q/%q", b.Rules.LimitsVer, b.Rules.ForbidVer, a.Rules.LimitsVer, a.Rules.ForbidVer)
	}
}

// Ловит (S69, PL-83): rulesSet пишет лимиты своим путём — окно не видит новых значений, остаток не
// пересчитан, журнал пишется не «с телефона» или дважды, телефон не получает новых правил и отчёта.
func TestRulesSetLimitsFromPhone(t *testing.T) {
	e := newRulesEnv(t)
	changed := e.h.countChanged()
	got := e.get().Rules
	out := e.setLimits(got, func(ls []remote.RuleLimit) {
		ls[0].TotalMin = 90
		ls[1].GamesUnlimited, ls[1].GamesMin = false, 30
	})
	if out.Code != "" || out.Msg != "Сохранено. Новые правила уже действуют" || !out.WithReport || out.Rules == nil {
		t.Fatalf("rulesSet: %+v", out)
	}
	if out.Rules.Limits[0].TotalMin != 90 || out.Rules.LimitsVer == got.LimitsVer || out.Rules.ForbidVer != got.ForbidVer {
		t.Fatalf("правила в ответе: %+v", out.Rules)
	}
	w := e.windowRules()
	if w.Limits[0].TotalMin != 90 || w.Limits[1].GamesUnlimited || w.Limits[1].GamesMin != 30 {
		t.Fatalf("окно: %+v", w.Limits[:2])
	}
	if st := e.h.status(); st.LimitS != 90*60 {
		t.Fatalf("лимит дня (пн) %d с, ждали 5400: правила не применены", st.LimitS)
	}
	if j := e.settingsJournal(); j != "Миша: лимиты изменены с телефона" {
		t.Fatalf("журнал: %q", j)
	}
	if changed() == 0 {
		t.Fatal("отчёт телефону не запрошен (remoteChanged)")
	}
}

// Ловит (S69, 5е): неверные правила телефона (25 ч) тратят seq, частично записываются или
// отвечают не тем текстом и полем, что окно.
func TestRulesSetInvalidLimits(t *testing.T) {
	e := newRulesEnv(t)
	got := e.get().Rules
	out := e.setLimits(got, func(ls []remote.RuleLimit) { ls[0].TotalMin = 25 * 60 })
	if out.Code != remote.ErrCodeInvalid || out.Field != "limits.1" || out.Msg != "Не больше 24 ч" {
		t.Fatalf("25 ч: %+v", out)
	}
	if out.LastSeq != 1 || e.h.remoteStored().LastSeq != 1 {
		t.Fatalf("seq потрачен: ответ %d, записан %d", out.LastSeq, e.h.remoteStored().LastSeq)
	}
	if w := e.windowRules(); w.Limits[0].TotalMin != 60 || e.settingsJournal() != "" {
		t.Fatalf("записано: %+v, журнал %q", w.Limits[0], e.settingsJournal())
	}
	// Игры больше 24 ч — у поля игр (тот же предел, что окно).
	out = e.setLimits(got, func(ls []remote.RuleLimit) { ls[2].GamesUnlimited, ls[2].GamesMin = false, 1441 })
	if out.Code != remote.ErrCodeInvalid || out.Field != "games.3" || out.Msg != "Не больше 24 ч" {
		t.Fatalf("игры 1441: %+v", out)
	}
}

// Ловит (S69, 5е): телефон сохраняет по старой загрузке и молча перезаписывает правила, изменённые в
// окне родителя; в ответе нет свежих правил для «Загрузить заново».
func TestRulesSetStaleVersion(t *testing.T) {
	e := newRulesEnv(t)
	got := e.get().Rules
	w := e.windowRules()
	w.Limits[0].TotalMin = 120
	e.h.ok(adminPeer(), e.tok, ipc.CmdSaveLimits, ipc.SaveLimitsRequest{ChildID: e.id, Limits: w.Limits}, nil)
	out := e.setLimits(got, func(ls []remote.RuleLimit) { ls[0].TotalMin = 90 })
	if out.Code != remote.ErrCodeChanged || out.Rules == nil || out.Rules.Limits[0].TotalMin != 120 {
		t.Fatalf("старая версия: %+v", out)
	}
	if w := e.windowRules(); w.Limits[0].TotalMin != 120 {
		t.Fatalf("окно перезаписано: %+v", w.Limits[0])
	}
	if strings.Contains(e.settingsJournal(), "с телефона") {
		t.Fatalf("журнал: %q", e.settingsJournal())
	}
}

// Ловит (S70, R7, R-1): пересекающиеся промежутки с телефона отклоняются или сохраняются как есть, а
// не объединяются, как в окне; журнал не «с телефона».
func TestRulesSetForbidMerged(t *testing.T) {
	e := newRulesEnv(t)
	ver := e.get().Rules.ForbidVer
	out := e.setForbid(ver, remote.RuleInterval{Weekday: 5, StartMin: 21 * 60, EndMin: 7 * 60})
	if out.Code != "" || len(out.Rules.Forbid) != 1 {
		t.Fatalf("пт 21:00–07:00: %+v", out)
	}
	out = e.setForbid(out.Rules.ForbidVer, remote.RuleInterval{Weekday: 5, StartMin: 21 * 60, EndMin: 7 * 60},
		remote.RuleInterval{Weekday: 5, StartMin: 22 * 60, EndMin: 23 * 60})
	want := []remote.RuleInterval{{Weekday: 5, StartMin: 21 * 60, EndMin: 7 * 60}}
	if out.Code != "" || !rulesEqual(out.Rules.Forbid, want) {
		t.Fatalf("пересекающийся: %+v", out.Rules)
	}
	if w := e.windowForbid(); len(w) != 1 || w[0].StartMin != 21*60 || w[0].EndMin != 7*60 {
		t.Fatalf("окно: %+v", w)
	}
	if j := e.settingsJournal(); j != "Миша: запретные часы изменены с телефона" {
		t.Fatalf("журнал: %q (второе сохранение то же самое — без записи)", j)
	}
}

// Ловит (S70, 5е): «с 10:00 до 10:00» с телефона записывается, тратит seq или отвечает без номера
// промежутка и поля «end», как у окна.
func TestRulesSetForbidInvalid(t *testing.T) {
	e := newRulesEnv(t)
	ver := e.get().Rules.ForbidVer
	out := e.setForbid(ver, remote.RuleInterval{Weekday: 5, StartMin: 21 * 60, EndMin: 7 * 60},
		remote.RuleInterval{Weekday: 6, StartMin: 600, EndMin: 600})
	if out.Code != remote.ErrCodeInvalid || out.Field != ipc.FieldEnd || out.ForbidIdx == nil || *out.ForbidIdx != 1 ||
		out.Msg != "Начало и конец совпадают" {
		t.Fatalf("10:00–10:00: %+v", out)
	}
	out = e.setForbid(ver, remote.RuleInterval{Weekday: 6, StartMin: 1440, EndMin: 600})
	if out.Code != remote.ErrCodeInvalid || out.Field != ipc.FieldStart || out.ForbidIdx == nil || *out.ForbidIdx != 0 ||
		out.Msg != "Время должно быть от 00:00 до 23:59" {
		t.Fatalf("24:00: %+v", out)
	}
	if e.h.remoteStored().LastSeq != 1 || len(e.windowForbid()) != 0 {
		t.Fatalf("seq %d, окно %+v", e.h.remoteStored().LastSeq, e.windowForbid())
	}
}

// Ловит (5е): сохранение тех же правил пишет журнал «изменены с телефона».
func TestRulesSetSameNoJournal(t *testing.T) {
	e := newRulesEnv(t)
	got := e.get().Rules
	out := e.apply(remote.Command{Op: remote.OpRulesSet, HasLimits: true, Limits: got.Limits, LimitsVer: got.LimitsVer,
		HasForbid: true, Forbid: got.Forbid, ForbidVer: got.ForbidVer})
	if out.Code != "" || out.Msg != "Сохранено. Новые правила уже действуют" {
		t.Fatalf("то же самое: %+v", out)
	}
	if j := e.settingsJournal(); j != "" {
		t.Fatalf("журнал: %q", j)
	}
}

// Ловит (PL-93, R-6, П1-20): правила не прочитались — телефон получает пустые правила или «сохранено»
// вместо stale; сбой записи после номера — не stale; неизвестный ребёнок — не no_child.
func TestRulesFailures(t *testing.T) {
	e := newRulesEnv(t)
	got := e.get().Rules
	e.h.store.mu.Lock()
	e.h.store.failLimits = true
	e.h.store.mu.Unlock()
	if out := e.apply(remote.Command{Op: remote.OpRulesGet}); out.Code != remote.ErrCodeStale || out.Rules != nil {
		t.Fatalf("get при сбое чтения: %+v", out)
	}
	if out := e.setLimits(got, func(ls []remote.RuleLimit) { ls[0].TotalMin = 90 }); out.Code != remote.ErrCodeStale {
		t.Fatalf("set при сбое чтения: %+v", out)
	}
	e.h.store.mu.Lock()
	e.h.store.failLimits, e.h.store.failSetLimits = false, true
	e.h.store.mu.Unlock()
	before := e.h.remoteStored().LastSeq
	out := e.setLimits(got, func(ls []remote.RuleLimit) { ls[0].TotalMin = 90 })
	if out.Code != remote.ErrCodeStale || e.h.remoteStored().LastSeq != before+1 {
		t.Fatalf("сбой записи: %+v, seq %d (до %d)", out, e.h.remoteStored().LastSeq, before)
	}
	if strings.Contains(e.settingsJournal(), "с телефона") {
		t.Fatalf("журнал при сбое записи: %q", e.settingsJournal())
	}
	e.h.store.mu.Lock()
	e.h.store.failSetLimits = false
	e.h.store.mu.Unlock()
	for _, op := range []string{remote.OpRulesGet, remote.OpRulesSet} {
		c := remote.Command{Op: op, Child: 999, HasLimits: op == remote.OpRulesSet, Limits: got.Limits, LimitsVer: got.LimitsVer}
		if out := e.apply(c); out.Code != remote.ErrCodeNoChild {
			t.Fatalf("%s неизвестного ребёнка: %+v", op, out)
		}
	}
}

// Ловит (П1-7, правило 16): окно после выноса общей функции перестало писать «изменены лимиты
// времени» при сохранении тех же значений или пишет её дважды.
func TestWindowSaveLimitsJournalUnchanged(t *testing.T) {
	e := newRulesEnv(t)
	w := e.windowRules()
	e.h.ok(adminPeer(), e.tok, ipc.CmdSaveLimits, ipc.SaveLimitsRequest{ChildID: e.id, Limits: w.Limits}, nil)
	var sched ipc.SaveScheduleReply
	e.h.ok(adminPeer(), e.tok, ipc.CmdSaveSchedule, ipc.SaveScheduleRequest{ChildID: e.id, Intervals: []ipc.Interval{}}, &sched)
	if j := e.settingsJournal(); j != "Миша: изменены лимиты времени|Миша: изменены запретные часы" {
		t.Fatalf("журнал окна: %q", j)
	}
}

// Ловит (R-9): версия зависит не от правил, а от порядка или кэша (окно поменяло — версия та же).
func TestRulesVersions(t *testing.T) {
	r := core.Rules{}
	for i := range r.Week {
		r.Week[i] = core.LimitOf(60)
	}
	a, b := rulesVersions(r)
	r.Week[0] = core.LimitOf(90)
	c, d := rulesVersions(r)
	if a == c || b != d || len(a) != 22 {
		t.Fatalf("версии: %q→%q, %q→%q", a, c, b, d)
	}
	r.Schedule = []core.Interval{{Weekday: 5, StartMin: 1320, EndMin: 1380}, {Weekday: 5, StartMin: 1260, EndMin: 420}}
	_, f1 := rulesVersions(r)
	r.Schedule = []core.Interval{{Weekday: 5, StartMin: 1260, EndMin: 420}}
	_, f2 := rulesVersions(r)
	if f1 != f2 || f1 == d {
		t.Fatalf("версия запретных часов — не от нормализованных: %q %q", f1, f2)
	}
}

func rulesEqual(a, b []remote.RuleInterval) bool {
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	return string(ja) == string(jb)
}

// Ловит (S69, полный путь связи): ответ cmdr на rulesSet не несёт новых правил и отчёта с новым
// лимитом, rulesGet тратит не тот номер или идёт мимо Host.ApplyRules.
func TestRulesThroughLink(t *testing.T) {
	r := newTestRelay(t)
	h, tok := remoteHarness(t)
	ph := pairPhone(t, h, tok, r)
	id := h.childID(childSID)
	cmd := func(seq int64, op string, raw map[string]string) remote.CmdResult {
		c := remote.Command{V: remote.ProtoVersion, T: remote.TypeCmd, PC: ph.pcID, Phone: ph.id, Seq: seq,
			TS: h.real.Now().UnixMilli(), Child: id, Op: op}
		if v, ok := raw["limits"]; ok {
			c.LimitsRaw, c.LimitsVerRaw = json.RawMessage(v), json.RawMessage(raw["limitsVer"])
		}
		return ph.sendCmd(ph.key, c)
	}
	got := cmd(1, remote.OpRulesGet, nil)
	if !got.OK || got.Rules == nil || len(got.Rules.Limits) != 7 {
		t.Fatalf("rulesGet: %+v", got)
	}
	ls := got.Rules.Limits
	ls[0].TotalMin = 90
	raw, _ := json.Marshal(ls)
	ver, _ := json.Marshal(got.Rules.LimitsVer)
	res := cmd(2, remote.OpRulesSet, map[string]string{"limits": string(raw), "limitsVer": string(ver)})
	if !res.OK || res.Message != "Сохранено. Новые правила уже действуют" || res.Rules == nil || res.Rules.Limits[0].TotalMin != 90 {
		t.Fatalf("rulesSet: %+v", res)
	}
	if res.Report == nil || len(res.Report.Children) != 1 || res.Report.Children[0].LeftSec != 90*60 {
		t.Fatalf("отчёт в ответе: %+v", res.Report)
	}
}
