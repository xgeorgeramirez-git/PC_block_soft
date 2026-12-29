package remote

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// ---------- поддельные часы, сон и Host ----------

type fakeClock struct{ ms atomic.Int64 }

func newClock() *fakeClock {
	c := &fakeClock{}
	c.ms.Store(1763490000000)
	return c
}
func (c *fakeClock) Now() time.Time           { return time.UnixMilli(c.ms.Load()) }
func (c *fakeClock) Add(d time.Duration)      { c.ms.Add(d.Milliseconds()) }
func (c *fakeClock) Ms() int64                { return c.ms.Load() }
func (c *fakeClock) At(d time.Duration) int64 { return c.ms.Load() + d.Milliseconds() }

type sleeper struct {
	mu   sync.Mutex
	got  []time.Duration
	hook func(time.Duration)
}

func (s *sleeper) Sleep(ctx context.Context, d time.Duration) bool {
	s.mu.Lock()
	s.got = append(s.got, d)
	hook := s.hook
	s.mu.Unlock()
	if hook != nil {
		hook(d)
	}
	select {
	case <-ctx.Done():
		return false
	case <-time.After(time.Millisecond):
		return true
	}
}

func (s *sleeper) list() []time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]time.Duration(nil), s.got...)
}

// fakeHost — как служба: своя блокировка mu (s.mu), каждый метод берёт её сам.
type fakeHost struct {
	mu         sync.Mutex
	link       *Link
	st         State
	saves      int
	staleSaves int
	applied    []string
	events     []string
	logs       []string
	children   []ChildReport
	notes      []NoteReport
	pending    []PendingReport
	onApply    func()
	beforeLock func() // ApplyCommand до блокировки
	noteCode   string // ApplyNote отвечает этим кодом (временный отказ службы)
	// Ждущие действия (протокол 1.7, 5ж): ворота каждого Apply*, итоги по id, вызовы RecordAct.
	gates      []ActGate
	acts       map[string]fakeAct
	recorded   []string // RecordAct: "id:code"
	heldStale  bool     // Apply* ждущего отвечает stale (временный отказ: журнал не прочитался)
	actsBroken bool     // RecordAct не записал (final false)
	actRows    []ActReport
	forceStale atomic.Bool
	panicOnce  atomic.Bool
	applyEnter atomic.Int32
	loadEnter  atomic.Int32
}

func newFakeHost() *fakeHost {
	return &fakeHost{children: []ChildReport{{ID: 3, Name: "Миша", UsedSec: 60, LeftSec: 600}}, acts: map[string]fakeAct{}}
}

// fakeAct — записанный итог ждущего действия.
type fakeAct struct{ msg, code string }

// run — ворота фейка (как служба T3, под h.mu): без exp — takeSeq и тело; с exp — seq не трогается,
// повтор id — прежний итог без тела, итог тела записывается по id. last — номер для ответа.
func (h *fakeHost) run(gen int64, g ActGate, body func(tag string) (string, string)) (string, string, int64) {
	h.gates = append(h.gates, g)
	if !g.Held() {
		if code, last := h.takeSeq(gen, g.Seq); code != "" {
			return "", code, last
		}
		msg, code := body(fmt.Sprint(g.Seq))
		return msg, code, g.Seq
	}
	if gen != h.link.Gen() || h.heldStale {
		return "", ErrCodeStale, h.st.LastSeq
	}
	if r, ok := h.acts[g.ID]; ok {
		if r.code == ErrCodeStale {
			return r.msg, ErrCodeStaleFinal, h.st.LastSeq // как служба: прежний stale по ts — окончательный
		}
		return r.msg, r.code, h.st.LastSeq
	}
	msg, code := body(g.ID)
	h.acts[g.ID] = fakeAct{msg, code}
	return msg, code, h.st.LastSeq
}

func (h *fakeHost) RecordAct(gen int64, g ActGate, code string) (string, string, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.recorded = append(h.recorded, g.ID+":"+code)
	if h.actsBroken {
		return "", ErrCodeStale, false
	}
	if r, ok := h.acts[g.ID]; ok {
		return r.msg, r.code, true
	}
	h.acts[g.ID] = fakeAct{"", code}
	return "", code, true
}

func cloneState(st State) State {
	if st.Phone != nil {
		p := *st.Phone
		st.Phone = &p
	}
	return st
}

func (h *fakeHost) LoadState() State {
	h.loadEnter.Add(1)
	h.mu.Lock()
	defer h.mu.Unlock()
	return cloneState(h.st)
}

func (h *fakeHost) SaveState(gen int64, st State) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if gen != h.link.Gen() || h.forceStale.Load() {
		h.staleSaves++
		return ErrStale
	}
	h.st = cloneState(st)
	h.saves++
	return nil
}

func (h *fakeHost) ApplyCommand(gen int64, g ActGate, childID int64, delta int) (string, string, int64) {
	h.applyEnter.Add(1)
	if h.beforeLock != nil {
		h.beforeLock()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.onApply != nil {
		h.onApply()
	}
	return h.run(gen, g, func(tag string) (string, string) {
		if childID != 3 {
			return "", ErrCodeNoChild
		}
		if delta == 0 || delta > 240 || delta < -240 {
			return "", ErrCodeRange
		}
		h.applied = append(h.applied, fmt.Sprintf("%s:%+d", tag, delta))
		return fmt.Sprintf("Добавлено %d минут", delta), ""
	})
}

func (h *fakeHost) ApplyNoForbidden(gen int64, g ActGate, childID int64) (string, string, int64) {
	h.applyEnter.Add(1)
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.run(gen, g, func(tag string) (string, string) {
		if childID != 3 {
			return "", ErrCodeNoChild
		}
		h.applied = append(h.applied, tag+":noForbidden")
		h.children[0].Forbid = ForbidCleared
		return "Запрет на сегодня снят", ""
	})
}

func (h *fakeHost) ApplyNote(gen int64, n Note) (string, int64) {
	h.applyEnter.Add(1)
	h.mu.Lock()
	defer h.mu.Unlock()
	if gen != h.link.Gen() {
		return ErrCodeStale, h.st.LastSeq
	}
	if h.st.Phone == nil {
		return ErrCodeNotPaired, h.st.LastSeq
	}
	if h.noteCode != "" {
		return h.noteCode, h.st.LastSeq
	}
	if n.Exp > 0 { // как служба 0.8.5 (R-2): seq не сверяется и не пишется, повтор — по id
		if n.Child != 3 {
			return ErrCodeNoChild, h.st.LastSeq
		}
		for _, r := range h.notes {
			if r.ID == n.ID {
				return "", h.st.LastSeq
			}
		}
		h.applied = append(h.applied, fmt.Sprintf("exp:note:%s:%d", n.ID, n.Exp))
		h.notes = append(h.notes, NoteReport{ID: n.ID, Child: n.Child, State: NoteQueued, AtMs: 1})
		return "", h.st.LastSeq
	}
	if n.Seq <= h.st.LastSeq {
		return ErrCodeReplay, h.st.LastSeq
	}
	h.st.LastSeq = n.Seq
	if n.Child != 3 {
		return ErrCodeNoChild, n.Seq
	}
	h.applied = append(h.applied, fmt.Sprintf("%d:note:%s:%s:%d:%s:%d", n.Seq, n.ID, n.Text, n.ShowSec, n.Sticker, n.Sound))
	h.notes = append(h.notes, NoteReport{ID: n.ID, Child: n.Child, State: NoteQueued, AtMs: 1})
	return "", n.Seq
}

// takeSeq — общая часть новых команд фейка: поколение, номер, запись номера до эффекта.
func (h *fakeHost) takeSeq(gen, seq int64) (string, int64) {
	if gen != h.link.Gen() {
		return ErrCodeStale, h.st.LastSeq
	}
	if seq <= h.st.LastSeq {
		return ErrCodeReplay, h.st.LastSeq
	}
	h.st.LastSeq = seq
	return "", seq
}

func (h *fakeHost) ApplyBank(gen int64, g ActGate, childID int64, op string, delta int) (string, string, int64) {
	h.applyEnter.Add(1)
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.run(gen, g, func(tag string) (string, string) {
		if childID != 3 {
			return "", ErrCodeNoChild
		}
		h.applied = append(h.applied, fmt.Sprintf("%s:%s:%d", tag, op, delta))
		if op == OpBankClear {
			h.children[0].BankMin = 0
			return "Копилка обнулена", ""
		}
		h.children[0].BankMin += delta
		return fmt.Sprintf("Положено %d минут. В копилке %d мин", delta, h.children[0].BankMin), ""
	})
}

func (h *fakeHost) ApplyPromo(gen int64, g ActGate, c Command) PromoOutcome {
	h.applyEnter.Add(1)
	h.mu.Lock()
	defer h.mu.Unlock()
	h.gates = append(h.gates, g)
	if code, last := h.takeSeq(gen, c.Seq); code != "" {
		return PromoOutcome{Code: code, LastSeq: last}
	}
	h.applied = append(h.applied, fmt.Sprintf("%d:%s:%s:%d:%d:%d:%s", c.Seq, c.Op, c.Code, c.Min, c.Count, c.Len, c.Charset))
	list := &PromoList{Active: []PromoActive{{Code: "SUMMER", Min: 30, CreatedMs: 1}}, Used: []PromoUsed{}}
	switch {
	case c.Op == OpPromoCreate && c.Code == "TAKEN":
		return PromoOutcome{Code: ErrCodePromoExists, LastSeq: c.Seq, List: list}
	case c.Op == OpPromoDelete && c.Code == "GONE":
		return PromoOutcome{Code: ErrCodeNotFound, LastSeq: c.Seq, List: list}
	case c.Op == OpPromoGen && c.Count == 50:
		return PromoOutcome{Code: ErrCodePromoGen, LastSeq: c.Seq, List: list} // список при promo_gen не уходит
	case c.Op == OpPromoGen:
		return PromoOutcome{Msg: "Готово", LastSeq: c.Seq, List: list, Codes: []string{"K7PX", "M3QA"}}
	}
	return PromoOutcome{Msg: "ok " + c.Op, LastSeq: c.Seq, List: list}
}

func (h *fakeHost) ApplyDecide(gen int64, g ActGate, key, cat string) (string, string, int64) {
	h.applyEnter.Add(1)
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.run(gen, g, func(tag string) (string, string) {
		h.applied = append(h.applied, fmt.Sprintf("%s:decide:%s:%s", tag, key, cat))
		for i, p := range h.pending {
			if p.ID == key {
				h.pending = append(h.pending[:i], h.pending[i+1:]...)
				return p.Name + ": игра", ""
			}
		}
		return "", ErrCodeNotFound
	})
}

// ApplyEndBreak — «Закончить перерыв» (D-123): как ApplyNoForbidden; перерыва нет — ok без изменений.
// ApplyBreakSet — перерывы включить или выключить (FB-55).
func (h *fakeHost) ApplyBreakSet(gen int64, g ActGate, childID int64, on bool) (string, string, int64) {
	h.applyEnter.Add(1)
	h.mu.Lock()
	defer h.mu.Unlock()
	if childID != 3 {
		return "", ErrCodeNoChild, h.st.LastSeq
	}
	h.st.LastSeq = g.Seq
	h.applied = append(h.applied, fmt.Sprintf("%d:breakSet=%v", g.Seq, on))
	h.children[0].Breaks = BreaksOff
	if on {
		h.children[0].Breaks = BreaksOn
	}
	return "Готово", "", h.st.LastSeq
}

func (h *fakeHost) ApplyEndBreak(gen int64, g ActGate, childID int64) (string, string, int64) {
	h.applyEnter.Add(1)
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.run(gen, g, func(tag string) (string, string) {
		if childID != 3 {
			return "", ErrCodeNoChild
		}
		h.applied = append(h.applied, tag+":endBreak")
		if h.children[0].Rest != RestActive {
			return "Перерыва сейчас нет", ""
		}
		h.children[0].Rest, h.children[0].RestUntilMs = RestNone, 0
		return "Перерыв закончен", ""
	})
}

// ApplyRules — как служба 0.8.5 (протокол 5е): проверка полей окна до seq (invalid), затем seq,
// ребёнок, версии (changed), запись. Правила фейка: rules, версии "L1"/"F1"; Forbid nil — проверка,
// что связь отдаёт телефону [], а не null.
func (h *fakeHost) ApplyRules(gen int64, g ActGate, c Command) RulesOutcome {
	h.applyEnter.Add(1)
	h.mu.Lock()
	defer h.mu.Unlock()
	h.gates = append(h.gates, g)
	rules := func() *Rules {
		return &Rules{Child: 3, LimitsVer: "L1", Limits: []RuleLimit{{Weekday: 1, TotalMin: 60}}, ForbidVer: "F1"}
	}
	if c.Op == OpRulesSet {
		for i, l := range c.Limits {
			if l.TotalMin > 1440 {
				return RulesOutcome{Code: ErrCodeInvalid, Msg: "Не больше 24 ч", Field: fmt.Sprintf("limits.%d", i), LastSeq: h.st.LastSeq}
			}
		}
		for i, iv := range c.Forbid {
			if iv.StartMin == iv.EndMin {
				idx := i
				return RulesOutcome{Code: ErrCodeInvalid, Msg: "Начало и конец совпадают", Field: "end", ForbidIdx: &idx, LastSeq: h.st.LastSeq}
			}
		}
	}
	if code, last := h.takeSeq(gen, c.Seq); code != "" {
		return RulesOutcome{Code: code, LastSeq: last}
	}
	if c.Child != 3 {
		return RulesOutcome{Code: ErrCodeNoChild, LastSeq: c.Seq}
	}
	h.applied = append(h.applied, fmt.Sprintf("%d:%s:%v:%s:%v:%s", c.Seq, c.Op, c.HasLimits, c.LimitsVer, c.HasForbid, c.ForbidVer))
	if c.Op == OpRulesGet {
		return RulesOutcome{LastSeq: c.Seq, Rules: rules()}
	}
	if c.HasLimits && c.LimitsVer != "L1" || c.HasForbid && c.ForbidVer != "F1" {
		return RulesOutcome{Code: ErrCodeChanged, LastSeq: c.Seq, Rules: rules()}
	}
	return RulesOutcome{Msg: "Сохранено. Новые правила уже действуют", LastSeq: c.Seq, Rules: rules(), WithReport: true}
}

func (h *fakeHost) Pending() ([]PendingReport, int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]PendingReport(nil), h.pending...), len(h.pending)
}

func (h *fakeHost) Notes() []NoteReport {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]NoteReport(nil), h.notes...)
}

func (h *fakeHost) Acts() []ActReport {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]ActReport(nil), h.actRows...)
}

func (h *fakeHost) Children(withToday bool) []ChildReport {
	if h.panicOnce.CompareAndSwap(true, false) {
		panic("сбой в Children")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	out := append([]ChildReport(nil), h.children...)
	if !withToday {
		for i := range out {
			out[i].Today = nil
		}
	}
	return out
}

func (h *fakeHost) Event(kind, detail string) {
	h.mu.Lock()
	h.events = append(h.events, kind+":"+detail)
	h.mu.Unlock()
}

func (h *fakeHost) Logf(format string, args ...any) {
	h.mu.Lock()
	h.logs = append(h.logs, fmt.Sprintf(format, args...))
	h.mu.Unlock()
}

func (h *fakeHost) get() (st State, applied, events []string, stale int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return cloneState(h.st), append([]string(nil), h.applied...), append([]string(nil), h.events...), h.staleSaves
}

// ---------- запуск ----------

type rig struct {
	t     *testing.T
	r     *miniRelay
	h     *fakeHost
	l     *Link
	clock *fakeClock
	sl    *sleeper
	tick  time.Duration
	sleep func(ctx context.Context, d time.Duration) bool // nil — g.sl.Sleep (пауза 1 мс)
}

func newRig(t *testing.T, prep func(*rig)) *rig {
	t.Helper()
	g := &rig{t: t, r: newMiniRelay(t), h: newFakeHost(), clock: newClock(), sl: &sleeper{}, tick: 5 * time.Millisecond}
	if prep != nil {
		prep(g)
	}
	u, err := ValidateURL(g.r.srv.URL, true)
	if err != nil {
		t.Fatal(err)
	}
	sleep := g.sl.Sleep
	if g.sleep != nil {
		sleep = g.sleep
	}
	g.l = NewLink(Config{URL: u, Host: g.h, Now: g.clock.Now, Sleep: sleep, ReportEvery: time.Hour, tick: g.tick})
	g.h.link = g.l
	t.Cleanup(func() {
		g.l.Stop()
		if !g.l.Wait(2 * time.Second) {
			t.Error("горутины связи не завершились")
		}
	})
	return g
}

func (g *rig) start() int64 {
	gen := g.l.Start()
	waitFor(g.t, "регистрация и опрос", func() bool { return g.l.Status().Online })
	return gen
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("не дождались: %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// pairedState — компьютер уже зарегистрирован на мини-ящике и привязан к телефону ph1.
func pairedState(t *testing.T, r *miniRelay, phone *ecdsa.PrivateKey, lastSeq int64) (State, *ecdsa.PrivateKey) {
	pcKey := mustKey(t)
	priv, _ := MarshalPriv(pcKey)
	r.mu.Lock()
	r.pcs["tok-x"] = "pc-x"
	r.mu.Unlock()
	return State{PCID: "pc-x", PCToken: "tok-x", PCKey: priv, LastSeq: lastSeq,
		Phone: &Phone{ID: "ph1", Name: "Pixel", Pub: MarshalPub(&phone.PublicKey), PairedAtMs: 1}}, pcKey
}

// ---------- тестовый телефон ----------

type testPhone struct {
	t      *testing.T
	r      *miniRelay
	id     string
	key    *ecdsa.PrivateKey
	pcPub  []byte
	commit []byte
	nPhone []byte
	sas    string
}

func newPhone(t *testing.T, r *miniRelay, id string) *testPhone {
	return &testPhone{t: t, r: r, id: id, key: mustKey(t)}
}

func (p *testPhone) pubDER() []byte {
	der, _ := unb64(MarshalPub(&p.key.PublicKey))
	return der
}

const noReply = 150 * time.Millisecond

func (p *testPhone) pair1(wantReply bool) {
	p.t.Helper()
	wait := 2 * time.Second
	if !wantReply {
		wait = noReply
	}
	rep, ok := p.r.sendFrom(p.id, KindPair1, Pair1{PhonePub: MarshalPub(&p.key.PublicKey), Name: "Pixel 7"}, wait)
	if ok != wantReply {
		p.t.Fatalf("pair1 от %s: ответ %v, ожидали %v", p.id, ok, wantReply)
	}
	if !ok {
		return
	}
	var b Pair1R
	if rep.Kind != KindPair1R || json.Unmarshal(rep.Body, &b) != nil {
		p.t.Fatalf("ответ на pair1: %+v", rep)
	}
	p.pcPub, _ = unb64(b.PCPub)
	p.commit, _ = unb64(b.Commit)
}

func (p *testPhone) pair2(wantReply bool) {
	p.t.Helper()
	wait := 2 * time.Second
	if !wantReply {
		wait = noReply
	}
	p.nPhone = make([]byte, NonceLen)
	rand.Read(p.nPhone)
	rep, ok := p.r.sendFrom(p.id, KindPair2, Pair2{NPhone: b64(p.nPhone)}, wait)
	if ok != wantReply {
		p.t.Fatalf("pair2 от %s: ответ %v, ожидали %v", p.id, ok, wantReply)
	}
	if !ok {
		return
	}
	var b Pair2R
	if rep.Kind != KindPair2R || json.Unmarshal(rep.Body, &b) != nil {
		p.t.Fatalf("ответ на pair2: %+v", rep)
	}
	nPc, _ := unb64(b.NPc)
	if !bytes.Equal(Commit(p.pcPub, p.pubDER(), nPc), p.commit) {
		p.sas = "обязательство не сошлось"
		return
	}
	p.sas = SAS(p.pcPub, p.pubDER(), nPc, p.nPhone)
}

func (g *rig) startPairing() string {
	g.t.Helper()
	g.l.StartPairing()
	waitFor(g.t, "код привязки", func() bool { return g.l.PairInfo().Code != "" })
	pi := g.l.PairInfo()
	if pi.Stage != StageCode || pi.Code != g.r.currentCode() || pi.ExpiresMs != g.clock.At(10*time.Minute) {
		g.t.Fatalf("код: %+v (на сервере %s)", pi, g.r.currentCode())
	}
	return pi.Code
}

func (g *rig) waitStage(stage string) PairInfo {
	g.t.Helper()
	waitFor(g.t, "этап "+stage, func() bool { return g.l.PairInfo().Stage == stage })
	return g.l.PairInfo()
}

// toCompare — привязка дошла до сверки числа.
func (g *rig) toCompare(p *testPhone) {
	g.t.Helper()
	g.startPairing()
	p.pair1(true)
	if pi := g.l.PairInfo(); pi.Stage != StageWaitNonce || pi.Code != "" {
		g.t.Fatalf("после pair1: %+v", pi)
	}
	p.pair2(true)
	pi := g.waitStage(StageCompare)
	if pi.SAS != p.sas || len(pi.SAS) != 6 || pi.PhoneName != "Pixel 7" {
		g.t.Fatalf("числа сверки: компьютер %q, телефон %q (%+v)", pi.SAS, p.sas, pi)
	}
}

// ---------- привязка ----------

func TestLinkPairingHappy(t *testing.T) {
	oldPhone := mustKey(t)
	var pcKey *ecdsa.PrivateKey
	g := newRig(t, func(g *rig) { g.h.st, pcKey = pairedState(t, g.r, oldPhone, 9) })
	g.start()
	p := newPhone(t, g.r, "ph-new")
	g.toCompare(p)
	pcDER, _ := unb64(MarshalPub(&pcKey.PublicKey))
	if !bytes.Equal(p.pcPub, pcDER) {
		t.Fatal("в pair1r не ключ компьютера")
	}
	_, _, unpairs, _ := g.r.snapshot()
	if len(unpairs) != 0 {
		t.Fatalf("прежний телефон отвязан до «Совпадает»: %v", unpairs)
	}
	g.l.ConfirmPairing(true)
	g.waitStage(StageDone)
	st, _, events, _ := g.h.get()
	if st.Phone == nil || st.Phone.ID != "ph-new" || st.Phone.Name != "Pixel 7" || st.LastSeq != 0 || st.Phone.PairedAtMs != g.clock.Ms() {
		t.Fatalf("состояние после привязки: %+v %+v", st, st.Phone)
	}
	if !bytes.Equal(mustUnb64(t, st.Phone.Pub), p.pubDER()) {
		t.Fatal("записан не тот ключ телефона")
	}
	if len(events) != 1 || events[0] != "paired:Pixel 7" {
		t.Fatalf("события: %v", events)
	}
	waitFor(t, "отвязка прежнего и отчёт", func() bool {
		_, _, u, reps := g.r.snapshot()
		return len(u) == 1 && u[0] == "ph1" && len(reps) >= 2
	})
	_, _, _, reps := g.r.snapshot()
	data, err := Verify(&pcKey.PublicKey, reps[len(reps)-1])
	if err != nil {
		t.Fatal(err)
	}
	var rep Report
	json.Unmarshal(data, &rep)
	if rep.T != TypeReport || rep.Phone != "ph-new" || rep.PC != "pc-x" || len(rep.Children) != 1 {
		t.Fatalf("отчёт после привязки: %+v", rep)
	}
	// Подтверждение после «done» ничего не меняет.
	g.l.ConfirmPairing(true)
	g.l.ConfirmPairing(false)
	time.Sleep(20 * time.Millisecond)
	if st2, _, ev, _ := g.h.get(); st2.Phone.ID != "ph-new" || len(ev) != 1 {
		t.Fatal("повторное подтверждение что-то изменило")
	}
}

func mustUnb64(t *testing.T, s string) []byte {
	b, err := unb64(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Конечный автомат привязки (протокол, раздел 4): любое нарушение порядка отменяет привязку
// и гасит токен телефона текущей привязки.
func TestLinkPairingViolations(t *testing.T) {
	cases := []struct {
		name    string
		run     func(g *rig, p *testPhone)
		err     string
		unpairs []string
	}{
		{"второй pair1", func(g *rig, p *testPhone) {
			g.startPairing()
			p.pair1(true)
			newPhone(g.t, g.r, "ph2").pair1(false)
		}, PairErrAborted, []string{"ph1"}},
		{"второй pair1 на сверке", func(g *rig, p *testPhone) {
			g.toCompare(p)
			newPhone(g.t, g.r, "ph2").pair1(false)
		}, PairErrAborted, []string{"ph1"}},
		{"второй pair2", func(g *rig, p *testPhone) {
			g.toCompare(p)
			p.pair2(false)
		}, PairErrAborted, []string{"ph1"}},
		{"pair2 от чужого phoneId", func(g *rig, p *testPhone) {
			g.startPairing()
			p.pair1(true)
			newPhone(g.t, g.r, "ph2").pair2(false)
		}, PairErrAborted, []string{"ph1"}},
		{"pair2 до pair1r", func(g *rig, p *testPhone) {
			g.startPairing()
			p.pair2(false)
		}, PairErrAborted, nil},
		{"неверный pair1", func(g *rig, p *testPhone) {
			g.startPairing()
			if _, ok := g.r.sendFrom("ph1", KindPair1, map[string]string{"phonePub": "AAAA"}, noReply); ok {
				g.t.Fatal("ответ на неверный pair1")
			}
		}, PairErrBadPhone, nil},
		{"не совпадает", func(g *rig, p *testPhone) {
			g.toCompare(p)
			g.l.ConfirmPairing(false)
		}, PairErrMismatch, []string{"ph1"}},
		{"сверка 10 мин", func(g *rig, p *testPhone) {
			g.toCompare(p)
			g.clock.Add(10*time.Minute + time.Second)
		}, PairErrExpired, []string{"ph1"}},
		{"ожидание pair2 10 мин", func(g *rig, p *testPhone) {
			g.startPairing()
			p.pair1(true)
			g.clock.Add(10*time.Minute + time.Second)
		}, PairErrExpired, []string{"ph1"}},
		{"код 10 мин", func(g *rig, p *testPhone) {
			g.startPairing()
			g.clock.Add(10*time.Minute + time.Second)
			g.waitStage(StageFailed)
			p.pair1(false) // истёкший код не принимается
		}, PairErrExpired, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			g := newRig(t, nil)
			g.start()
			p := newPhone(t, g.r, "ph1")
			c.run(g, p)
			pi := g.waitStage(StageFailed)
			if pi.Error != c.err || pi.Code != "" || pi.SAS != "" {
				t.Fatalf("итог привязки: %+v, нужна ошибка %s", pi, c.err)
			}
			if c.unpairs != nil {
				waitFor(t, "отвязка брошенного телефона", func() bool { _, _, u, _ := g.r.snapshot(); return len(u) >= len(c.unpairs) })
			}
			time.Sleep(20 * time.Millisecond)
			_, _, unpairs, _ := g.r.snapshot()
			if strings.Join(unpairs, ",") != strings.Join(c.unpairs, ",") {
				t.Fatalf("отвязаны %v, нужно %v", unpairs, c.unpairs)
			}
			// «Совпадает» после отмены не привязывает.
			g.l.ConfirmPairing(true)
			p.pair2(false)
			time.Sleep(20 * time.Millisecond)
			if st, _, ev, _ := g.h.get(); st.Phone != nil || len(ev) != 0 {
				t.Fatalf("после отмены привязан телефон: %+v %v", st.Phone, ev)
			}
		})
	}
}

func TestLinkCancelPairing(t *testing.T) {
	g := newRig(t, nil)
	g.start()
	p := newPhone(t, g.r, "ph1")
	g.startPairing()
	p.pair1(true)
	g.l.CancelPairing()
	if pi := g.waitStage(StageIdle); pi.Error != "" {
		t.Fatalf("%+v", pi)
	}
	waitFor(t, "отвязка", func() bool { _, _, u, _ := g.r.snapshot(); return len(u) == 1 && u[0] == "ph1" })
	// Новая привязка после отмены — новый код.
	g.startPairing()
	if _, codes, _, _ := g.r.snapshot(); codes != 2 {
		t.Fatalf("кодов %d", codes)
	}
}

// Код привязки виден ≤ 2 с, даже если опрос висит (отдельная горутина отправки).
func TestPairCodeWhilePollHangs(t *testing.T) {
	g := newRig(t, nil)
	g.start()
	g.r.mu.Lock()
	g.r.hangPoll = true
	n := g.r.polls
	g.r.mu.Unlock()
	waitFor(t, "висящий опрос", func() bool { g.r.mu.Lock(); defer g.r.mu.Unlock(); return g.r.polls > n })
	start := time.Now()
	g.l.StartPairing()
	if pi := g.l.PairInfo(); pi.Stage != StageCode {
		t.Fatalf("StartPairing сразу не показал этап кода: %+v", pi)
	}
	for g.l.PairInfo().Code == "" {
		if time.Since(start) > 2*time.Second {
			t.Fatal("код не появился за 2 с при висящем опросе")
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// Посредник подменяет ключи в обе стороны: числа сверки на компьютере и телефоне различаются.
func TestLinkMITM(t *testing.T) {
	g := newRig(t, nil)
	g.start()
	mitmPhone, mitmPC := mustKey(t), mustKey(t)
	mitmPCDER := mustUnb64(t, MarshalPub(&mitmPC.PublicKey))
	nFake := bytes.Repeat([]byte{7}, NonceLen)
	var realPhoneDER []byte
	g.r.mu.Lock()
	g.r.toPC = func(m *Msg) {
		if m.Kind == KindPair1 {
			var b Pair1
			json.Unmarshal(m.Body, &b)
			realPhoneDER = mustUnb64(t, b.PhonePub)
			b.PhonePub = MarshalPub(&mitmPhone.PublicKey)
			m.Body, _ = json.Marshal(b)
		}
	}
	g.r.toPhone = func(m *Msg) {
		switch m.Kind {
		case KindPair1R: // своё обязательство под свой ключ: nPc компьютера посредник ещё не знает
			m.Body, _ = json.Marshal(Pair1R{PCPub: b64(mitmPCDER), Commit: b64(Commit(mitmPCDER, realPhoneDER, nFake))})
		case KindPair2R:
			m.Body, _ = json.Marshal(Pair2R{NPc: b64(nFake)})
		}
	}
	g.r.mu.Unlock()
	p := newPhone(t, g.r, "ph1")
	g.startPairing()
	p.pair1(true)
	p.pair2(true)
	pi := g.waitStage(StageCompare)
	if p.sas == "" || len(p.sas) != 6 || pi.SAS == p.sas {
		t.Fatalf("посредник не обнаружен: компьютер %q, телефон %q", pi.SAS, p.sas)
	}
}

// ---------- команды ----------

func TestLinkCommandTable(t *testing.T) {
	phone, stranger := mustKey(t), mustKey(t)
	var pcKey *ecdsa.PrivateKey
	g := newRig(t, func(g *rig) { g.h.st, pcKey = pairedState(t, g.r, phone, 4) })
	g.start()
	now := g.clock.Ms()
	base := Command{V: 1, T: TypeCmd, PC: "pc-x", Phone: "ph1", Seq: 5, TS: now, Child: 3, Delta: 15}
	sign := func(k *ecdsa.PrivateKey, c Command) (Signed, []byte) {
		raw, _ := json.Marshal(c)
		s, _ := Sign(k, raw)
		return s, raw
	}
	with := func(f func(*Command)) Command { c := base; f(&c); return c }
	type tc struct {
		name    string
		from    string
		key     *ecdsa.PrivateKey
		cmd     Command
		mangle  func(*Signed)
		code    string
		lastSeq int64
		applied int
		unpair  bool
	}
	cases := []tc{
		{"верная", "ph1", phone, base, nil, "", 5, 1, false},
		{"чужой ключ", "ph1", stranger, with(func(c *Command) { c.Seq = 6 }), nil, ErrCodeBadSig, 5, 1, false},
		{"испорченная подпись", "ph1", phone, with(func(c *Command) { c.Seq = 6 }), func(s *Signed) {
			sig := mustUnb64(t, s.Sig)
			sig[len(sig)-1] ^= 0x55
			s.Sig = b64(sig)
		}, ErrCodeBadSig, 5, 1, false},
		{"старый seq", "ph1", phone, with(func(c *Command) { c.Seq = 3 }), nil, ErrCodeReplay, 5, 1, false},
		{"равный seq", "ph1", phone, base, nil, ErrCodeReplay, 5, 1, false},
		{"ts −6 мин", "ph1", phone, with(func(c *Command) { c.Seq = 6; c.TS = now - 6*60000 }), nil, ErrCodeStale, 5, 1, false},
		{"ts +6 мин", "ph1", phone, with(func(c *Command) { c.Seq = 6; c.TS = now + 6*60000 }), nil, ErrCodeStale, 5, 1, false},
		{"чужой pc", "ph1", phone, with(func(c *Command) { c.Seq = 6; c.PC = "pc-y" }), nil, ErrCodeNotPaired, 5, 1, false},
		{"чужой phone", "ph1", phone, with(func(c *Command) { c.Seq = 6; c.Phone = "ph2" }), nil, ErrCodeNotPaired, 5, 1, false},
		{"отчёт вместо команды", "ph1", phone, with(func(c *Command) { c.Seq = 6; c.T = TypeReport }), nil, ErrCodeBadSig, 5, 1, false},
		{"минус", "ph1", phone, with(func(c *Command) { c.Seq = 9; c.Delta = -15 }), nil, "", 9, 2, false},
		{"нет ребёнка", "ph1", phone, with(func(c *Command) { c.Seq = 10; c.Child = 99 }), nil, ErrCodeNoChild, 10, 2, false},
		{"предел", "ph1", phone, with(func(c *Command) { c.Seq = 11; c.Delta = 241 }), nil, ErrCodeRange, 11, 2, false},
		{"нет привязки", "ph1", phone, with(func(c *Command) { c.Seq = 12 }), nil, ErrCodeNotPaired, 0, 2, true},
	}
	for _, c := range cases {
		if c.unpair {
			g.h.mu.Lock()
			g.h.st.Phone, g.h.st.LastSeq = nil, 0
			g.h.mu.Unlock()
		}
		s, raw := sign(c.key, c.cmd)
		if c.mangle != nil {
			c.mangle(&s)
		}
		rep, ok := g.r.sendFrom(c.from, KindCmd, s, 2*time.Second)
		if !ok || rep.Kind != KindCmdR {
			t.Fatalf("%s: нет ответа cmdr (%+v)", c.name, rep)
		}
		var sr Signed
		json.Unmarshal(rep.Body, &sr)
		data, err := Verify(&pcKey.PublicKey, sr)
		if err != nil {
			t.Fatalf("%s: ответ без подписи компьютера", c.name)
		}
		var res CmdResult
		json.Unmarshal(data, &res)
		wantSeq := c.cmd.Seq
		if c.code == ErrCodeBadSig || c.unpair { // данные не проверены: seq из них не повторяется
			wantSeq = 0
		}
		if res.T != TypeCmdR || res.V != 1 || res.Cmd != HashData(raw) || res.PC != "pc-x" || res.Phone != c.from || res.Seq != wantSeq || res.TS != g.clock.Ms() {
			t.Fatalf("%s: поля ответа %+v", c.name, res)
		}
		if res.OK != (c.code == "") || res.Error != c.code {
			t.Fatalf("%s: ответ ok=%v error=%q, нужно %q", c.name, res.OK, res.Error, c.code)
		}
		if res.OK {
			if res.LastSeq != nil || res.Report == nil || res.Report.Phone != "ph1" || !strings.HasPrefix(res.Message, "Добавлено") {
				t.Fatalf("%s: удачный ответ %+v", c.name, res)
			}
		} else if res.LastSeq == nil || *res.LastSeq != c.lastSeq {
			t.Fatalf("%s: lastSeq %v, нужно %d", c.name, res.LastSeq, c.lastSeq)
		}
		_, applied, _, _ := g.h.get()
		if len(applied) != c.applied {
			t.Fatalf("%s: применено %v", c.name, applied)
		}
	}
	if _, applied, _, _ := g.h.get(); strings.Join(applied, " ") != "5:+15 9:-15" {
		t.Fatalf("применены %v", applied)
	}
	// Отклонённые проверкой (до Host) не доходят до ApplyCommand: зашли только 4 (2 верных, нет ребёнка, предел).
	if n := g.h.applyEnter.Load(); n != 4 {
		t.Fatalf("ApplyCommand вызван %d раз", n)
	}
}

// Сообщение ребёнку (раздел 5а): проверки как у команды, плюс текст и showSec; seq общий с командами;
// ответ noter подписан компьютером, cmd — хэш данных; удачный — с отчётом, где сообщение в очереди.
func TestLinkNoteTable(t *testing.T) {
	phone, stranger := mustKey(t), mustKey(t)
	var pcKey *ecdsa.PrivateKey
	g := newRig(t, func(g *rig) { g.h.st, pcKey = pairedState(t, g.r, phone, 4) })
	g.start()
	now := g.clock.Ms()
	base := Note{V: 1, T: TypeNote, PC: "pc-x", Phone: "ph1", Seq: 5, TS: now, Child: 3, ID: "n-1", Text: "  Иди ужинать ", ShowSec: 0}
	with := func(f func(*Note)) Note { n := base; f(&n); return n }
	type tc struct {
		name    string
		kind    string
		key     *ecdsa.PrivateKey
		data    any
		code    string
		lastSeq int64
		applied string
	}
	cmd := Command{V: 1, T: TypeCmd, PC: "pc-x", Phone: "ph1", Seq: 7, TS: now, Child: 3, Delta: 15}
	cases := []tc{
		{"верное", KindNote, phone, base, "", 5, "5:note:n-1:Иди ужинать:0::1"},
		{"повтор seq", KindNote, phone, with(func(n *Note) { n.ID = "n-2" }), ErrCodeReplay, 5, ""},
		{"чужой ключ", KindNote, stranger, with(func(n *Note) { n.Seq = 6 }), ErrCodeBadSig, 5, ""},
		{"команда как сообщение", KindNote, phone, cmd, ErrCodeBadSig, 5, ""},
		{"сообщение как команда", KindCmd, phone, with(func(n *Note) { n.Seq = 6 }), ErrCodeBadSig, 5, ""},
		{"пустой текст", KindNote, phone, with(func(n *Note) { n.Seq = 6; n.Text = "  \n " }), ErrCodeRange, 5, ""},
		{"301 знак", KindNote, phone, with(func(n *Note) { n.Seq = 6; n.Text = strings.Repeat("я", 301) }), ErrCodeRange, 5, ""},
		{"6 переводов строк", KindNote, phone, with(func(n *Note) { n.Seq = 6; n.Text = "a\nb\nc\nd\ne\nf\ng" }), ErrCodeRange, 5, ""},
		{"showSec 15", KindNote, phone, with(func(n *Note) { n.Seq = 6; n.ShowSec = 15 }), ErrCodeRange, 5, ""},
		{"пустой id", KindNote, phone, with(func(n *Note) { n.Seq = 6; n.ID = "" }), ErrCodeRange, 5, ""},
		{"ts −6 мин", KindNote, phone, with(func(n *Note) { n.Seq = 6; n.TS = now - 6*60000 }), ErrCodeStale, 5, ""},
		{"чужой pc", KindNote, phone, with(func(n *Note) { n.Seq = 6; n.PC = "pc-y" }), ErrCodeNotPaired, 5, ""},
		{"команда после сообщения", KindCmd, phone, cmd, "", 7, "7:+15"},
		{"сообщение после команды, seq команды", KindNote, phone, with(func(n *Note) { n.Seq = 7; n.ID = "n-3" }), ErrCodeReplay, 7, ""},
		{"нет ребёнка", KindNote, phone, with(func(n *Note) { n.Seq = 8; n.Child = 99 }), ErrCodeNoChild, 8, ""},
		{"на 300 знаков, 5 строк, 60 с", KindNote, phone, with(func(n *Note) {
			n.Seq, n.ID, n.ShowSec = 9, "n_4", 60
			n.Text = "1\n2\n3\n4\n5\n" + strings.Repeat("ж", 290)
		}), "", 9, "9:note:n_4:1\n2\n3\n4\n5\n" + strings.Repeat("ж", 290) + ":60::1"},
		// Стикер и звук (FB-28): неверный вид — range (не bad_sig), номер не тратится; верный — как есть.
		{"звук строкой", KindNote, phone, with(func(n *Note) { n.Seq, n.ID, n.SoundRaw = 10, "n-5", json.RawMessage(`"2"`) }), ErrCodeRange, 9, ""},
		{"стикер числом", KindNote, phone, with(func(n *Note) { n.Seq, n.ID, n.StickerRaw = 10, "n-5", json.RawMessage(`33`) }), ErrCodeRange, 9, ""},
		{"стикер и звук", KindNote, phone, with(func(n *Note) {
			n.Seq, n.ID, n.StickerRaw, n.SoundRaw = 10, "n-5", json.RawMessage(`"033"`), json.RawMessage(`0`)
		}), "", 10, "10:note:n-5:Иди ужинать:0:033:0"},
	}
	for _, c := range cases {
		raw, _ := json.Marshal(c.data)
		s, _ := Sign(c.key, raw)
		_, before, _, _ := g.h.get()
		rep, ok := g.r.sendFrom("ph1", c.kind, s, 2*time.Second)
		wantKind := KindNoteR
		if c.kind == KindCmd {
			wantKind = KindCmdR
		}
		if !ok || rep.Kind != wantKind {
			t.Fatalf("%s: нет ответа %s (%+v)", c.name, wantKind, rep)
		}
		var sr Signed
		json.Unmarshal(rep.Body, &sr)
		data, err := Verify(&pcKey.PublicKey, sr)
		if err != nil {
			t.Fatalf("%s: ответ без подписи компьютера", c.name)
		}
		var res CmdResult
		json.Unmarshal(data, &res)
		wantT := TypeNoteR
		if c.kind == KindCmd {
			wantT = TypeCmdR
		}
		if res.T != wantT || res.Cmd != HashData(raw) || res.PC != "pc-x" || res.Phone != "ph1" {
			t.Fatalf("%s: поля ответа %+v", c.name, res)
		}
		if res.OK != (c.code == "") || res.Error != c.code {
			t.Fatalf("%s: ok=%v error=%q, нужно %q", c.name, res.OK, res.Error, c.code)
		}
		if !res.OK && (res.LastSeq == nil || *res.LastSeq != c.lastSeq) {
			t.Fatalf("%s: lastSeq %v, нужно %d", c.name, res.LastSeq, c.lastSeq)
		}
		if res.OK && (res.Report == nil || res.LastSeq != nil) {
			t.Fatalf("%s: удачный ответ без отчёта: %+v", c.name, res)
		}
		if c.kind == KindNote && res.OK && (len(res.Report.Notes) == 0 || res.Report.Notes[len(res.Report.Notes)-1].State != NoteQueued) {
			t.Fatalf("%s: в отчёте нет сообщения в очереди: %+v", c.name, res.Report.Notes)
		}
		_, after, _, _ := g.h.get()
		if c.applied == "" && len(after) != len(before) || c.applied != "" && (len(after) != len(before)+1 || after[len(after)-1] != c.applied) {
			t.Fatalf("%s: применено %q, нужно %q", c.name, after, c.applied)
		}
	}
	if st, _, _, _ := g.h.get(); st.LastSeq != 10 {
		t.Fatalf("LastSeq %d", st.LastSeq)
	}
}

// Ловит (протокол 1.6, D-120, R-2, П1-1): сообщение с exp, ждавшее на сервере, после «+15» с
// бо́льшим номером отклоняется как replay; повторная выдача того же id показывается второй раз;
// временный отказ службы (stale) отвечается телефону и сервер удаляет ждущее сообщение, хотя оно
// применилось бы через минуту; окончательный отказ (range, no_child, expired) остаётся без ответа.
func TestLinkNoteExp(t *testing.T) {
	phone := mustKey(t)
	var pcKey *ecdsa.PrivateKey
	g := newRig(t, func(g *rig) { g.h.st, pcKey = pairedState(t, g.r, phone, 10) })
	g.start()
	now := g.clock.Ms()
	exp := now + 3*3600000
	note := func(seq, ts int64, id, expRaw string, child int64) []byte {
		n := Note{V: 1, T: TypeNote, PC: "pc-x", Phone: "ph1", Seq: seq, TS: ts, Child: child, ID: id, Text: "Иди ужинать"}
		if expRaw != "" {
			n.ExpRaw = json.RawMessage(expRaw)
		}
		raw, _ := json.Marshal(n)
		return raw
	}
	expS := fmt.Sprint(exp)
	send := func(raw []byte) (CmdResult, bool) {
		t.Helper()
		s, _ := Sign(phone, raw)
		rep, ok := g.r.sendFrom("ph1", KindNote, s, noReply*2)
		if !ok {
			return CmdResult{}, false
		}
		var sr Signed
		json.Unmarshal(rep.Body, &sr)
		data, err := Verify(&pcKey.PublicKey, sr)
		if err != nil {
			t.Fatal("ответ без подписи компьютера")
		}
		var res CmdResult
		json.Unmarshal(data, &res)
		if res.Cmd != HashData(raw) || res.T != TypeNoteR {
			t.Fatalf("ответ не на это сообщение: %s", data)
		}
		return res, true
	}
	if res, _ := g.cmdReply(phone, pcKey, cmdData(11, now, 3, `"delta":15`)); !res.OK {
		t.Fatalf("+15: %+v", res)
	}
	steps := []struct {
		name   string
		raw    []byte
		reply  bool
		code   string
		stale  bool // служба отвечает stale
		before int  // сколько записей применено после шага
	}{
		{"после +15, seq 5", note(5, now-2*3600000, "n-1", expS, 3), true, "", false, 2},
		{"повтор того же id", note(5, now-2*3600000, "n-1", expS, 3), true, "", false, 2},
		{"служба: stale", note(6, now, "n-2", expS, 3), false, "", true, 2},
		{"ts через 6 мин", note(6, now+6*60000, "n-2", expS, 3), false, "", false, 2},
		{"после stale — принято", note(6, now, "n-2", expS, 3), true, "", false, 3},
		{"exp строкой", note(7, now, "n-3", `"`+expS+`"`, 3), true, ErrCodeRange, false, 3},
		{"нет ребёнка", note(7, now, "n-3", expS, 99), true, ErrCodeNoChild, false, 3},
		{"без exp, ts −6 мин: ответ как в 1.5", note(12, now-6*60000, "n-4", "", 3), true, ErrCodeStale, false, 3},
	}
	for _, st := range steps {
		g.h.mu.Lock()
		g.h.noteCode = ""
		if st.stale {
			g.h.noteCode = ErrCodeStale
		}
		g.h.mu.Unlock()
		res, ok := send(st.raw)
		if ok != st.reply {
			t.Fatalf("%s: ответ %v, нужно %v (%+v)", st.name, ok, st.reply, res)
		}
		if ok && (res.Error != st.code || res.OK != (st.code == "")) {
			t.Fatalf("%s: %+v, нужно %q", st.name, res, st.code)
		}
		if _, applied, _, _ := g.h.get(); len(applied) != st.before {
			t.Fatalf("%s: применено %v", st.name, applied)
		}
	}
	want := "11:+15 exp:note:n-1:" + expS + " exp:note:n-2:" + expS
	if st, applied, _, _ := g.h.get(); strings.Join(applied, " ") != want || st.LastSeq != 11 {
		t.Fatalf("применены %v, LastSeq %d", applied, st.LastSeq)
	}
	if g.h.logsWith("сообщение не принято, ждёт повтора") == 0 {
		t.Fatal("временный отказ не записан в журнал работы")
	}
}

// Host вызывается без мьютекса Link: ApplyCommand зовёт методы Link — не зависает.
func TestLinkHostCallsWithoutLinkLock(t *testing.T) {
	phone := mustKey(t)
	g := newRig(t, func(g *rig) { g.h.st, _ = pairedState(t, g.r, phone, 0) })
	g.h.onApply = func() {
		_ = g.l.Status()
		_ = g.l.PairInfo()
		g.l.Changed()
		g.l.StartPairing()
		g.l.CancelPairing()
	}
	g.start()
	raw, _ := json.Marshal(Command{V: 1, T: TypeCmd, PC: "pc-x", Phone: "ph1", Seq: 1, TS: g.clock.Ms(), Child: 3, Delta: 5})
	s, _ := Sign(phone, raw)
	if _, ok := g.r.sendFrom("ph1", KindCmd, s, 2*time.Second); !ok {
		t.Fatal("нет ответа: взаимоблокировка Host ↔ Link")
	}
}

// Stop под блокировкой службы, пока ApplyCommand ждёт её: Stop не зависает, старое поколение
// отброшено (команда не применена), новый Start работает.
func TestStopWhileApplyWaits(t *testing.T) {
	phone := mustKey(t)
	g := newRig(t, func(g *rig) { g.h.st, _ = pairedState(t, g.r, phone, 0) })
	g.start()
	cmd := func(seq int64) Signed {
		raw, _ := json.Marshal(Command{V: 1, T: TypeCmd, PC: "pc-x", Phone: "ph1", Seq: seq, TS: g.clock.Ms(), Child: 3, Delta: 5})
		s, _ := Sign(phone, raw)
		return s
	}
	entered, locked := make(chan struct{}), make(chan struct{})
	var once sync.Once
	g.h.beforeLock = func() { once.Do(func() { close(entered); <-locked }) }
	done := make(chan bool, 1)
	go func() { _, ok := g.r.sendFrom("ph1", KindCmd, cmd(1), noReply); done <- ok }()
	<-entered
	g.h.mu.Lock() // обработчик службы держит s.mu, ApplyCommand ждёт её
	close(locked)
	stopped := make(chan struct{})
	go func() { g.l.Stop(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		g.h.mu.Unlock()
		t.Fatal("Stop завис под блокировкой службы")
	}
	if g.l.Gen() != 0 || g.l.Status().Running {
		t.Fatal("после Stop связь числится запущенной")
	}
	g.h.mu.Unlock()
	if !g.l.Wait(time.Second) {
		t.Fatal("горутины старого поколения не завершились")
	}
	if ok := <-done; ok {
		t.Fatal("старое поколение ответило на команду")
	}
	if st, applied, _, _ := g.h.get(); len(applied) != 0 || st.LastSeq != 0 {
		t.Fatalf("старое поколение применило команду: %v seq=%d", applied, st.LastSeq)
	}
	gen2 := g.start()
	if gen2 == 0 {
		t.Fatal("нет поколения")
	}
	if _, ok := g.r.sendFrom("ph1", KindCmd, cmd(1), 2*time.Second); !ok {
		t.Fatal("новое поколение не отвечает")
	}
	if _, applied, _, _ := g.h.get(); len(applied) != 1 {
		t.Fatalf("новое поколение: %v", applied)
	}
}

// SaveState старого поколения отброшен: «Совпадает» успел дойти до службы после Stop.
func TestStaleSaveAfterStop(t *testing.T) {
	g := newRig(t, nil)
	g.start()
	p := newPhone(t, g.r, "ph1")
	g.toCompare(p)
	g.h.mu.Lock()
	n := g.h.loadEnter.Load()
	g.l.ConfirmPairing(true)
	waitFor(t, "отправка ждёт блокировку в LoadState", func() bool { return g.h.loadEnter.Load() > n })
	g.l.Stop()
	g.h.mu.Unlock()
	if !g.l.Wait(time.Second) {
		t.Fatal("не завершились")
	}
	st, _, events, stale := g.h.get()
	if st.Phone != nil || len(events) != 0 {
		t.Fatalf("старое поколение записало привязку: %+v %v", st.Phone, events)
	}
	if stale != 1 {
		t.Fatalf("отброшенных записей %d", stale)
	}
}

func TestStopDuringPoll(t *testing.T) {
	g := newRig(t, nil)
	g.start()
	g.r.mu.Lock()
	g.r.hangPoll = true
	n := g.r.polls
	g.r.mu.Unlock()
	waitFor(t, "висящий опрос", func() bool { g.r.mu.Lock(); defer g.r.mu.Unlock(); return g.r.polls > n })
	start := time.Now()
	g.l.Stop()
	if !g.l.Wait(time.Second) || time.Since(start) > time.Second {
		t.Fatalf("Stop во время опроса: %v", time.Since(start))
	}
	if st := g.l.Status(); st.Running || st.Online {
		t.Fatalf("после Stop: %+v", st)
	}
	g.r.mu.Lock()
	polls := g.r.polls
	g.r.mu.Unlock()
	time.Sleep(30 * time.Millisecond)
	g.r.mu.Lock()
	defer g.r.mu.Unlock()
	if g.r.polls != polls {
		t.Fatal("после Stop идут запросы")
	}
}

// ---------- обрывы ----------

func TestLinkBackoff(t *testing.T) {
	g := newRig(t, nil)
	g.r.pollHook = func(n int) (int, []byte, bool) {
		if n <= 10 || n == 12 {
			return 503, []byte(`{"error":"busy"}`), true
		}
		return 0, nil, false
	}
	g.l.Start()
	waitFor(t, "12-й опрос", func() bool { return len(g.sl.list()) >= 11 })
	got := g.sl.list()
	bases := []time.Duration{1, 2, 4, 8, 16, 30, 30, 30, 30, 30}
	for i, b := range bases {
		b *= time.Second
		lo, hi := b*8/10, b*12/10
		if hi > 30*time.Second {
			hi = 30 * time.Second
		}
		if got[i] < lo || got[i] > hi {
			t.Fatalf("пауза %d: %v, нужно %v…%v (все: %v)", i+1, got[i], lo, hi, got)
		}
	}
	if got[10] > 1200*time.Millisecond {
		t.Fatalf("после успешного опроса пауза не сброшена: %v", got[10])
	}
	waitFor(t, "на связи", func() bool { return g.l.Status().Online })
}

func TestBackoffNeverAbove30s(t *testing.T) {
	l := NewLink(Config{Host: newFakeHost()})
	for n := 0; n < 50; n++ {
		for i := 0; i < 20; i++ {
			if d := l.backoff(n); d > 30*time.Second || d < 800*time.Millisecond {
				t.Fatalf("пауза %d: %v", n, d)
			}
		}
	}
}

func TestLinkBadAnswersKeepLoop(t *testing.T) {
	g := newRig(t, nil)
	var seen []string
	var mu sync.Mutex
	g.sl.hook = func(time.Duration) {
		mu.Lock()
		seen = append(seen, g.l.Status().LastErr)
		mu.Unlock()
	}
	g.r.pollHook = func(n int) (int, []byte, bool) {
		switch n {
		case 1:
			return 200, append([]byte(`{"messages":[],"x":"`), bytes.Repeat([]byte("я"), 1<<19)...), true
		case 2:
			return 200, []byte(`{"messages":[{"id":`), true
		case 3:
			return 200, []byte(`{"messages":"x"}`), true
		}
		return 0, nil, false
	}
	g.start()
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(seen[:3], ",") != "bad_answer,bad_answer,bad_answer" {
		t.Fatalf("коды ошибок: %v", seen)
	}
	// Цикл жив: привязка работает.
	g.startPairing()
}

func TestLinkUnauthorizedReregisters(t *testing.T) {
	phone := mustKey(t)
	g := newRig(t, func(g *rig) { g.h.st, _ = pairedState(t, g.r, phone, 7) })
	g.start()
	g.r.revokeAll()
	waitFor(t, "регистрация заново", func() bool { n, _, _, _ := g.r.snapshot(); return n == 1 })
	waitFor(t, "на связи", func() bool { st, _, _, _ := g.h.get(); return st.PCID != "pc-x" && g.l.Status().Online })
	st, _, events, _ := g.h.get()
	if st.Phone != nil || st.LastSeq != 0 || st.PCID == "" || st.PCToken == "tok-x" || st.PCKey == "" {
		t.Fatalf("состояние после 401: %+v", st)
	}
	if len(events) != 1 || events[0] != "lost:Pixel" {
		t.Fatalf("события: %v", events)
	}
}

// 401 не от сервера связи (прокси, чужой сервис) — обычная ошибка с паузой: компьютер не
// регистрируется заново и телефон не отвязывается (R4, PL-46).
func TestLinkForeignUnauthorizedKeepsPhone(t *testing.T) {
	phone := mustKey(t)
	g := newRig(t, func(g *rig) { g.h.st, _ = pairedState(t, g.r, phone, 7) })
	g.r.pollHook = func(n int) (int, []byte, bool) {
		switch {
		case n <= 2:
			return 401, []byte(`<html>Proxy login</html>`), true
		case n <= 4:
			return 401, []byte(`{"error":"login_required"}`), true
		}
		return 0, nil, false
	}
	g.start()
	if len(g.sl.list()) < 4 {
		t.Fatalf("пауз после 401 %d, ожидали 4", len(g.sl.list()))
	}
	n, _, _, _ := g.r.snapshot()
	st, _, events, _ := g.h.get()
	if n != 0 || st.PCID != "pc-x" || st.Phone == nil || st.LastSeq != 7 || len(events) != 0 {
		t.Fatalf("после чужого 401: регистраций %d, %+v, события %v", n, st, events)
	}
}

func TestLinkRegistersAndReports(t *testing.T) {
	g := newRig(t, nil)
	g.start()
	st, _, _, _ := g.h.get()
	if st.PCID == "" || st.PCToken == "" {
		t.Fatalf("не зарегистрирован: %+v", st)
	}
	key, err := ParsePriv(st.PCKey)
	if err != nil {
		t.Fatal(err)
	}
	// Без телефона отчёт не шлётся.
	g.l.Changed()
	time.Sleep(30 * time.Millisecond)
	if _, _, _, reps := g.r.snapshot(); len(reps) != 0 {
		t.Fatal("отчёт без привязанного телефона")
	}
	// Перезапуск со старым состоянием — без новой регистрации.
	g.l.Stop()
	g.l.Wait(time.Second)
	phone := mustKey(t)
	g.h.mu.Lock()
	g.h.st.Phone = &Phone{ID: "ph1", Pub: MarshalPub(&phone.PublicKey)}
	g.h.mu.Unlock()
	g.start()
	waitFor(t, "отчёт при включении", func() bool { _, _, _, r := g.r.snapshot(); return len(r) == 1 })
	g.l.Changed()
	waitFor(t, "отчёт после Changed", func() bool { _, _, _, r := g.r.snapshot(); return len(r) == 2 })
	n, _, _, reps := g.r.snapshot()
	if n != 1 {
		t.Fatalf("регистраций %d", n)
	}
	data, err := Verify(&key.PublicKey, reps[1])
	if err != nil {
		t.Fatal(err)
	}
	var rep Report
	json.Unmarshal(data, &rep)
	if rep.V != 1 || rep.T != TypeReport || rep.PC != st.PCID || rep.Phone != "ph1" || rep.TS != g.clock.Ms() || len(rep.Children) != 1 || rep.Children[0].LeftSec != 600 {
		t.Fatalf("отчёт: %+v", rep)
	}
}

func TestLinkPanicRestarts(t *testing.T) {
	phone := mustKey(t)
	g := newRig(t, func(g *rig) { g.h.st, _ = pairedState(t, g.r, phone, 0) })
	g.h.panicOnce.Store(true)
	g.start()
	waitFor(t, "отчёт после перезапуска", func() bool { _, _, _, r := g.r.snapshot(); return len(r) >= 1 })
	g.h.mu.Lock()
	logs := strings.Join(g.h.logs, "\n")
	g.h.mu.Unlock()
	if !strings.Contains(logs, "сбой в Children") {
		t.Fatalf("паника не в журнале: %s", logs)
	}
}

func TestLinkUnpair(t *testing.T) {
	phone := mustKey(t)
	g := newRig(t, func(g *rig) { g.h.st, _ = pairedState(t, g.r, phone, 3) })
	g.start()
	// «Отвязать» прежнего телефона, пока в очереди перед ним «Совпадает» нового: новый не страдает (R5).
	g.l.Unpair("ph0")
	time.Sleep(30 * time.Millisecond)
	if st, _, ev, _ := g.h.get(); st.Phone == nil || st.Phone.ID != "ph1" || len(ev) != 0 {
		t.Fatalf("отвязан чужой телефон: %+v %v", st.Phone, ev)
	}
	if _, _, u, _ := g.r.snapshot(); len(u) != 0 {
		t.Fatalf("на сервере погашен %v", u)
	}
	g.l.Unpair("ph1")
	waitFor(t, "отвязка", func() bool { _, _, u, _ := g.r.snapshot(); return len(u) == 1 && u[0] == "ph1" })
	st, _, events, _ := g.h.get()
	if st.Phone != nil || len(events) != 1 || events[0] != "unpaired:Pixel" {
		t.Fatalf("%+v %v", st.Phone, events)
	}
}

func TestLinkNotRunning(t *testing.T) {
	l := NewLink(Config{Host: newFakeHost()})
	l.StartPairing()
	if pi := l.PairInfo(); pi.Stage != StageFailed || pi.Error != PairErrStopped {
		t.Fatalf("%+v", pi)
	}
	l.ConfirmPairing(true)
	l.Unpair("ph1")
	l.Changed()
	l.CancelPairing()
	l.Stop()
	if !l.Wait(10 * time.Millisecond) {
		t.Fatal("Wait без запуска")
	}
	h := newFakeHost()
	h.link = l
	if gen := l.Start(); gen != 0 || l.Status().LastErr != StatusBadAddress {
		t.Fatalf("запуск без адреса: %d %+v", gen, l.Status())
	}
}

func TestGenUniqueAcrossLinks(t *testing.T) {
	a := newRig(t, nil)
	b := newRig(t, nil)
	ga, gb := a.start(), b.start()
	if ga == 0 || gb == 0 || ga == gb || a.l.Start() != ga {
		t.Fatalf("поколения %d %d", ga, gb)
	}
}

// «Совпадает» до сверки числа ничего не записывает.
func TestConfirmBeforeCompareIgnored(t *testing.T) {
	g := newRig(t, nil)
	g.start()
	p := newPhone(t, g.r, "ph1")
	g.startPairing()
	g.l.ConfirmPairing(true)
	p.pair1(true)
	g.l.ConfirmPairing(true)
	time.Sleep(20 * time.Millisecond)
	if st, _, ev, _ := g.h.get(); st.Phone != nil || len(ev) != 0 || g.l.PairInfo().Stage != StageWaitNonce {
		t.Fatalf("подтверждение до сверки: %+v %v %+v", st.Phone, ev, g.l.PairInfo())
	}
}

// Срок сверки проверяется и в самом «Совпадает» (проверка сроков могла ещё не пройти).
func TestConfirmAfterDeadline(t *testing.T) {
	g := newRig(t, func(g *rig) { g.tick = time.Hour })
	g.start()
	p := newPhone(t, g.r, "ph1")
	g.toCompare(p)
	g.clock.Add(10*time.Minute + time.Second)
	g.l.ConfirmPairing(true)
	if pi := g.waitStage(StageFailed); pi.Error != PairErrExpired {
		t.Fatalf("%+v", pi)
	}
	if st, _, _, _ := g.h.get(); st.Phone != nil {
		t.Fatal("привязан после срока")
	}
}

// Служба отбросила запись (ErrStale) — поколение прекращает работу и не ходит в сеть.
func TestStaleSaveStopsGeneration(t *testing.T) {
	g := newRig(t, nil)
	g.start()
	p := newPhone(t, g.r, "ph1")
	g.toCompare(p)
	g.h.forceStale.Store(true)
	g.l.ConfirmPairing(true)
	waitFor(t, "отброшенная запись", func() bool { _, _, _, n := g.h.get(); return n == 1 })
	g.l.mu.Lock()
	r := g.l.run
	g.l.mu.Unlock()
	select {
	case <-r.done:
	case <-time.After(time.Second):
		t.Fatal("горутины поколения работают после ErrStale")
	}
	if _, _, ev, _ := g.h.get(); len(ev) != 0 {
		t.Fatalf("события: %v", ev)
	}
}

// Паника в отправке во время привязки: после перезапуска окно видит отмену, а не «вечную» сверку.
func TestPanicDuringPairingShowsAborted(t *testing.T) {
	g := newRig(t, nil)
	g.start()
	p := newPhone(t, g.r, "ph1")
	g.toCompare(p)
	g.h.mu.Lock()
	g.h.st.Phone = &Phone{ID: "x", Pub: "x"} // отчёт пойдёт и вызовет Children
	g.h.mu.Unlock()
	g.h.panicOnce.Store(true)
	g.l.Changed()
	if pi := g.waitStage(StageFailed); pi.Error != PairErrAborted {
		t.Fatalf("%+v", pi)
	}
}

// ---------- журнал работы при обрыве (R1, PL-53) ----------

func (h *fakeHost) logsWith(sub string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, s := range h.logs {
		if strings.Contains(s, sub) {
			n++
		}
	}
	return n
}

// Полтора часа обрыва: одна строка о потере (и не больше одной часовой), возврат — «восстановлена».
func TestLinkOutageLogsByChange(t *testing.T) {
	var failing atomic.Bool
	failing.Store(true)
	g := newRig(t, nil)
	start := g.clock.Ms()
	g.sl.hook = func(d time.Duration) {
		g.clock.Add(d)
		if g.clock.Ms()-start >= (90 * time.Minute).Milliseconds() {
			failing.Store(false)
		}
	}
	g.r.pollHook = func(int) (int, []byte, bool) {
		if failing.Load() {
			return 503, []byte(`{"error":"busy"}`), true
		}
		return 0, nil, false
	}
	g.l.Start()
	waitFor(t, "конец обрыва", func() bool { return !failing.Load() && g.l.Status().Online })
	if n := len(g.sl.list()); n < 150 {
		t.Fatalf("опросов в обрыве %d, ожидали ~180", n)
	}
	lost, again, back := g.h.logsWith(": нет связи с сервером"), g.h.logsWith("всё ещё нет связи"), g.h.logsWith("связь с сервером восстановлена")
	if lost != 1 || again > 1 || back != 1 {
		g.h.mu.Lock()
		t.Fatalf("потеря %d, повтор %d, возврат %d; журнал:\n%s", lost, again, back, strings.Join(g.h.logs, "\n"))
	}
	g.h.mu.Lock()
	total := len(g.h.logs)
	g.h.mu.Unlock()
	if total > 3 {
		t.Fatalf("строк в журнале работы %d", total)
	}
}

// Новый код ошибки — новая строка; та же — молчит.
func TestLinkOutageNewCodeLogged(t *testing.T) {
	g := newRig(t, nil)
	g.r.pollHook = func(n int) (int, []byte, bool) {
		switch {
		case n <= 3:
			return 503, []byte(`{"error":"busy"}`), true
		case n <= 6:
			return 200, []byte(`{"messages":"x"}`), true
		}
		return 0, nil, false
	}
	g.start()
	if lost, back := g.h.logsWith(": нет связи с сервером"), g.h.logsWith("восстановлена"); lost != 2 || back != 1 {
		g.h.mu.Lock()
		t.Fatalf("потеря %d, возврат %d:\n%s", lost, back, strings.Join(g.h.logs, "\n"))
	}
}

// Код не получен — своя причина (окно: «Не удалось получить код»); обрыв после показа кода —
// «нет связи» (R9).
func TestPairErrorByStage(t *testing.T) {
	g := newRig(t, nil)
	g.start()
	g.r.mu.Lock()
	g.r.codeFail = true
	g.r.mu.Unlock()
	g.l.StartPairing()
	if pi := g.waitStage(StageFailed); pi.Error != PairErrNoCode {
		t.Fatalf("код не получен: %+v", pi)
	}
}

// «Снять запрет на сегодня» (протокол 5б): та же проверка и та же нумерация seq, что у команды
// и сообщения; ответ cmdr с отчётом, где запрет снят; неизвестный op и delta у «снять запрет» —
// range до Host (номер не тратится); старая команда без op — доп. время, как раньше.
func TestLinkNoForbidden(t *testing.T) {
	phone, stranger := mustKey(t), mustKey(t)
	var pcKey *ecdsa.PrivateKey
	g := newRig(t, func(g *rig) { g.h.st, pcKey = pairedState(t, g.r, phone, 4) })
	g.start()
	now := g.clock.Ms()
	nf := Command{V: 1, T: TypeCmd, PC: "pc-x", Phone: "ph1", Seq: 5, TS: now, Child: 3, Op: OpNoForbidden}
	with := func(c Command, f func(*Command)) Command { f(&c); return c }
	note := Note{V: 1, T: TypeNote, PC: "pc-x", Phone: "ph1", Seq: 7, TS: now, Child: 3, ID: "n-1", Text: "Привет"}
	cases := []struct {
		name    string
		kind    string
		key     *ecdsa.PrivateKey
		data    any
		code    string
		lastSeq int64
		msg     string
	}{
		{"снять запрет", KindCmd, phone, nf, "", 5, "Запрет на сегодня снят"},
		{"повтор seq", KindCmd, phone, nf, ErrCodeReplay, 5, ""},
		{"чужая подпись", KindCmd, stranger, with(nf, func(c *Command) { c.Seq = 6 }), ErrCodeBadSig, 5, ""},
		{"с delta", KindCmd, phone, with(nf, func(c *Command) { c.Seq = 6; c.Delta = 15 }), ErrCodeRange, 5, ""},
		{"неизвестный op", KindCmd, phone, with(nf, func(c *Command) { c.Seq = 6; c.Op = "pause" }), ErrCodeRange, 5, ""},
		{"старый телефон без op", KindCmd, phone, with(nf, func(c *Command) { c.Seq = 6; c.Op = ""; c.Delta = 15 }), "", 6, "Добавлено 15 минут"},
		{"сообщение", KindNote, phone, note, "", 7, ""},
		{"снять запрет с seq сообщения", KindCmd, phone, with(nf, func(c *Command) { c.Seq = 7 }), ErrCodeReplay, 7, ""},
		{"нет ребёнка", KindCmd, phone, with(nf, func(c *Command) { c.Seq = 8; c.Child = 99 }), ErrCodeNoChild, 8, ""},
	}
	for _, c := range cases {
		raw, _ := json.Marshal(c.data)
		s, _ := Sign(c.key, raw)
		rep, ok := g.r.sendFrom("ph1", c.kind, s, 2*time.Second)
		if !ok {
			t.Fatalf("%s: нет ответа", c.name)
		}
		var sr Signed
		json.Unmarshal(rep.Body, &sr)
		data, err := Verify(&pcKey.PublicKey, sr)
		if err != nil {
			t.Fatalf("%s: ответ без подписи компьютера", c.name)
		}
		var res CmdResult
		json.Unmarshal(data, &res)
		if res.Cmd != HashData(raw) || res.OK != (c.code == "") || res.Error != c.code {
			t.Fatalf("%s: ответ %+v, нужно %q", c.name, res, c.code)
		}
		if !res.OK && (res.LastSeq == nil || *res.LastSeq != c.lastSeq) {
			t.Fatalf("%s: lastSeq %v, нужно %d", c.name, res.LastSeq, c.lastSeq)
		}
		if res.OK && c.kind == KindCmd && (res.Message != c.msg || res.Report == nil) {
			t.Fatalf("%s: удачный ответ %+v", c.name, res)
		}
		if c.name == "снять запрет" && res.Report.Children[0].Forbid != ForbidCleared {
			t.Fatalf("отчёт после снятия запрета: %+v", res.Report.Children)
		}
	}
	if _, applied, _, _ := g.h.get(); strings.Join(applied, " ") != "5:noForbidden 6:+15 7:note:n-1:Привет:0::1" {
		t.Fatalf("применены %v", applied)
	}
	// До Host дошли: снять запрет, старая команда, сообщение, нет ребёнка (повторы, подпись и range
	// отсекает проверка).
	if n := g.h.applyEnter.Load(); n != 4 {
		t.Fatalf("Host вызван %d раз", n)
	}
}

// cmdReply — подписать data ключом key, отправить как cmd и вернуть проверенный подписью
// компьютера ответ и тело ответа (сырые байты data).
func (g *rig) cmdReply(key *ecdsa.PrivateKey, pcKey *ecdsa.PrivateKey, raw []byte) (CmdResult, []byte) {
	g.t.Helper()
	s, _ := Sign(key, raw)
	rep, ok := g.r.sendFrom("ph1", KindCmd, s, 2*time.Second)
	if !ok || rep.Kind != KindCmdR {
		g.t.Fatalf("нет ответа cmdr на %s", raw)
	}
	var sr Signed
	json.Unmarshal(rep.Body, &sr)
	data, err := Verify(&pcKey.PublicKey, sr)
	if err != nil {
		g.t.Fatal("ответ без подписи компьютера")
	}
	var res CmdResult
	if err := json.Unmarshal(data, &res); err != nil || res.Cmd != HashData(raw) {
		g.t.Fatalf("ответ не на эту команду: %s", data)
	}
	return res, data
}

// cmdData — data команды ph1 к pc-x: заголовок и поля fields как есть.
func cmdData(seq, ts, child int64, fields string) []byte {
	return []byte(fmt.Sprintf(`{"v":1,"t":"cmd","pc":"pc-x","phone":"ph1","seq":%d,"ts":%d,"child":%d,%s}`, seq, ts, child, fields))
}

// Ловит: новый op уходит в ApplyCommand (доп. время) или в чужой метод Host; метод зовётся дважды;
// неверный вид поля доходит до Host (номер тратится); разобранные поля не доходят до Host.
func TestOnCmdRoutesOps(t *testing.T) {
	phone := mustKey(t)
	var pcKey *ecdsa.PrivateKey
	g := newRig(t, func(g *rig) {
		g.h.st, pcKey = pairedState(t, g.r, phone, 0)
		g.h.pending = []PendingReport{{ID: PendingKey("p"), Name: "SuperGame", Kids: []PendingKid{}}}
	})
	g.start()
	now := g.clock.Ms()
	key := PendingKey("p")
	steps := []struct {
		child  int64
		fields string
		code   string
	}{
		{3, `"op":"bankAdd","delta":30`, ""},
		{3, `"op":"bankClear"`, ""},
		{0, `"op":"promoList"`, ""},
		{0, `"op":"promoCreate","code":" summer ","min":30`, ""},
		{0, `"op":"promoGen","min":15,"count":5,"len":6,"charset":"mixed"`, ""},
		{0, `"op":"promoDelete","code":"SUMMER"`, ""},
		{0, `"op":"decide","key":"` + key + `","cat":"games"`, ""},
		{0, `"op":"promoCreate","code":"SUMMER","min":"30"`, ErrCodeRange},
		{3, `"op":"bankAdd","delta":601`, ErrCodeRange},
		{0, `"op":"decide","key":"abc","cat":"games"`, ErrCodeRange},
		{3, `"delta":15`, ""},
	}
	seq := int64(0)
	for _, st := range steps {
		seq++
		res, _ := g.cmdReply(phone, pcKey, cmdData(seq, now, st.child, st.fields))
		if res.Error != st.code || res.OK != (st.code == "") {
			t.Fatalf("%s: %+v, нужно %q", st.fields, res, st.code)
		}
		if st.code != "" {
			seq-- // номер не потрачен: следующая команда идёт с тем же
		}
	}
	want := []string{
		"1:bankAdd:30", "2:bankClear:0", "3:promoList::0:0:0:", "4:promoCreate:SUMMER:30:0:0:",
		"5:promoGen::15:5:6:mixed", "6:promoDelete:SUMMER:0:0:0:", "7:decide:" + key + ":games", "8:+15",
	}
	if _, applied, _, _ := g.h.get(); strings.Join(applied, " ") != strings.Join(want, " ") {
		t.Fatalf("применены:\n%v\nнужно\n%v", applied, want)
	}
	if n := g.h.applyEnter.Load(); n != 8 {
		t.Fatalf("Host вызван %d раз, нужно 8", n)
	}
}

// Ловит: ответ на promo* несёт отчёт о детях (лишний размер, раздел 5г) или не несёт списка;
// promo_exists и not_found без списка; promo_gen со списком; коды promoGen потеряны; отказ без lastSeq.
func TestReplyPromosInsteadOfReport(t *testing.T) {
	phone := mustKey(t)
	var pcKey *ecdsa.PrivateKey
	g := newRig(t, func(g *rig) { g.h.st, pcKey = pairedState(t, g.r, phone, 0) })
	g.start()
	now := g.clock.Ms()
	cases := []struct {
		fields    string
		code      string
		withList  bool
		withCodes bool
	}{
		{`"op":"promoList"`, "", true, false},
		{`"op":"promoGen","min":15,"count":5,"len":6,"charset":"mixed"`, "", true, true},
		{`"op":"promoCreate","code":"TAKEN","min":30`, ErrCodePromoExists, true, false},
		{`"op":"promoDelete","code":"GONE"`, ErrCodeNotFound, true, false},
		{`"op":"promoGen","min":15,"count":50,"len":4,"charset":"digits"`, ErrCodePromoGen, false, false},
	}
	for i, c := range cases {
		seq := int64(i + 1)
		res, data := g.cmdReply(phone, pcKey, cmdData(seq, now, 0, c.fields))
		if res.Error != c.code || res.Report != nil || bytes.Contains(data, []byte(`"report"`)) {
			t.Fatalf("%s: %s", c.fields, data)
		}
		if (res.Promos != nil) != c.withList || (len(res.Codes) == 2) != c.withCodes {
			t.Fatalf("%s: список %v, коды %v: %s", c.fields, res.Promos != nil, res.Codes, data)
		}
		if c.withList && (res.Promos.Active[0].Code != "SUMMER" || !bytes.Contains(data, []byte(`"used":[]`))) {
			t.Fatalf("%s: список %s", c.fields, data)
		}
		if c.code != "" && (res.LastSeq == nil || *res.LastSeq != seq) {
			t.Fatalf("%s: lastSeq %v", c.fields, res.LastSeq)
		}
		if c.code == "" && res.Message == "" {
			t.Fatalf("%s: без сообщения", c.fields)
		}
	}
}

// Ловит: отчёт pc/report и отчёт в ответе на bankAdd без pending, pendingCount и bankMin (телефон
// 0.8.4 решил бы, что компьютер старый, и спрятал копилку); pending null.
func TestReportHasPendingAndBank(t *testing.T) {
	phone := mustKey(t)
	var pcKey *ecdsa.PrivateKey
	g := newRig(t, func(g *rig) {
		g.h.st, pcKey = pairedState(t, g.r, phone, 0)
		g.h.children[0].BankMin = 45
		g.h.pending = []PendingReport{{ID: PendingKey("p"), Name: "SuperGame", Path: `C:\p.exe`, Kids: []PendingKid{{ID: 3, Tries: 2}}, Tries: 2, LastMs: 5}}
	})
	g.start()
	res, data := g.cmdReply(phone, pcKey, cmdData(1, g.clock.Ms(), 3, `"op":"bankAdd","delta":30`))
	if !res.OK || res.Message != "Положено 30 минут. В копилке 75 мин" || res.Report == nil {
		t.Fatalf("ответ: %s", data)
	}
	r := res.Report
	if r.Children[0].BankMin != 75 || len(r.Pending) != 1 || r.PendingCount != 1 || r.Pending[0].Name != "SuperGame" || r.Children[0].Today != nil {
		t.Fatalf("отчёт в ответе: %s", data)
	}
	var raw []byte
	waitFor(t, "отчёт pc/report после команды", func() bool {
		_, _, _, reps := g.r.snapshot()
		if len(reps) == 0 {
			return false
		}
		raw, _ = Verify(&pcKey.PublicKey, reps[len(reps)-1])
		return bytes.Contains(raw, []byte(`"bankMin":75`))
	})
	if !bytes.Contains(raw, []byte(`"bankMin":75`)) || !bytes.Contains(raw, []byte(`"pendingCount":1`)) || !bytes.Contains(raw, []byte(`"kids":[{"id":3,"tries":2}]`)) {
		t.Fatalf("pc/report: %s", raw)
	}
	// Ждущих нет — pending [], не null.
	g.h.mu.Lock()
	g.h.pending = nil
	g.h.mu.Unlock()
	_, data = g.cmdReply(phone, pcKey, cmdData(2, g.clock.Ms(), 3, `"op":"bankClear"`))
	if !bytes.Contains(data, []byte(`"pending":[],"pendingCount":0`)) {
		t.Fatalf("пустой pending: %s", data)
	}
}

// Ловит (протокол 5е): rulesGet/rulesSet уходят в ApplyCommand или другой метод Host; ответ rulesGet
// несёт отчёт (лишний размер) или не несёт rules; rulesSet ok без отчёта; changed без свежих rules;
// invalid без message, field, forbidIdx или с потраченным номером; forbid уходит телефону null;
// отказ по виду (range) доходит до Host.
func TestLinkRules(t *testing.T) {
	phone := mustKey(t)
	var pcKey *ecdsa.PrivateKey
	g := newRig(t, func(g *rig) { g.h.st, pcKey = pairedState(t, g.r, phone, 0) })
	g.start()
	now := g.clock.Ms()
	week := ruleWeek(ruleDay)
	fri := `[{"weekday":5,"startMin":1260,"endMin":420}]`
	steps := []struct {
		name      string
		seq       int64
		child     int64
		fields    string
		code      string
		msg       string
		rules     bool
		report    bool
		field     string
		forbidIdx int // −1 — поля нет
		lastSeq   int64
	}{
		{"rulesGet", 1, 3, `"op":"rulesGet"`, "", "", true, false, "", -1, 0},
		{"rulesSet лимиты", 2, 3, `"op":"rulesSet","limitsVer":"L1","limits":` + week, "", "Сохранено. Новые правила уже действуют", true, true, "", -1, 0},
		{"rulesSet обе части", 3, 3, `"op":"rulesSet","limitsVer":"L1","limits":` + week + `,"forbidVer":"F1","forbid":` + fri, "", "Сохранено. Новые правила уже действуют", true, true, "", -1, 0},
		{"старая версия", 4, 3, `"op":"rulesSet","forbidVer":"F0","forbid":` + fri, ErrCodeChanged, "", true, false, "", -1, 4},
		{"25 ч", 5, 3, `"op":"rulesSet","limitsVer":"L1","limits":[` + ruleDay(1) + `,{"weekday":2,"totalMin":1500}]`, ErrCodeInvalid, "Не больше 24 ч", false, false, "limits.1", -1, 4},
		{"начало равно концу", 5, 3, `"op":"rulesSet","forbidVer":"F1","forbid":[{"weekday":5,"startMin":1260,"endMin":420},{"weekday":6,"startMin":600,"endMin":600}]`, ErrCodeInvalid, "Начало и конец совпадают", false, false, "end", 1, 4},
		{"range: 7 промежутков", 5, 3, `"op":"rulesSet","forbidVer":"F1","forbid":[` + strings.Join(ruleIntervals(3, 7), ",") + `]`, ErrCodeRange, "", false, false, "", -1, 4},
		{"нет ребёнка", 5, 9, `"op":"rulesGet"`, ErrCodeNoChild, "", false, false, "", -1, 5},
		{"после отказов номер 6", 6, 3, `"op":"rulesGet"`, "", "", true, false, "", -1, 0},
	}
	for _, st := range steps {
		res, data := g.cmdReply(phone, pcKey, cmdData(st.seq, now, st.child, st.fields))
		if res.Error != st.code || res.OK != (st.code == "") || res.Message != st.msg {
			t.Fatalf("%s: %s", st.name, data)
		}
		if (res.Rules != nil) != st.rules || (res.Report != nil) != st.report || res.Field != st.field || (res.ForbidIdx != nil) != (st.forbidIdx >= 0) {
			t.Fatalf("%s: rules/report/field/forbidIdx: %s", st.name, data)
		}
		if st.forbidIdx >= 0 && *res.ForbidIdx != st.forbidIdx {
			t.Fatalf("%s: forbidIdx %d", st.name, *res.ForbidIdx)
		}
		if st.rules && (!bytes.Contains(data, []byte(`"forbid":[]`)) || res.Rules.LimitsVer != "L1" || len(res.Rules.Limits) != 1) {
			t.Fatalf("%s: rules %s", st.name, data)
		}
		if !res.OK && (res.LastSeq == nil || *res.LastSeq != st.lastSeq) {
			t.Fatalf("%s: lastSeq %v, нужно %d", st.name, res.LastSeq, st.lastSeq)
		}
		if st.report && (res.Report.Children[0].Today != nil || res.Report.Phone != "ph1") {
			t.Fatalf("%s: отчёт %s", st.name, data)
		}
	}
	want := "1:rulesGet:false::false: 2:rulesSet:true:L1:false: 3:rulesSet:true:L1:true:F1 4:rulesSet:false::true:F0 6:rulesGet:false::false:"
	if _, applied, _, _ := g.h.get(); strings.Join(applied, " ") != want {
		t.Fatalf("применены:\n%v\nнужно\n%v", applied, want)
	}
	// До Host дошли все, кроме range (invalid проверяет Host до номера, как служба).
	if n := g.h.applyEnter.Load(); n != 8 {
		t.Fatalf("Host вызван %d раз, нужно 8", n)
	}
}

// Ловит (протокол 5б, D-123): endBreak уходит в ApplyCommand (доп. время 0 — range с тратой seq) или
// в ApplyNoForbidden; ответ без отчёта (телефон не узнает, что перерыв кончился) или с перерывом;
// delta у endBreak доходит до Host.
func TestLinkEndBreak(t *testing.T) {
	phone := mustKey(t)
	var pcKey *ecdsa.PrivateKey
	g := newRig(t, func(g *rig) {
		g.h.st, pcKey = pairedState(t, g.r, phone, 0)
		g.h.children[0].Rest, g.h.children[0].RestUntilMs = RestActive, 1763491200000
	})
	g.start()
	now := g.clock.Ms()
	steps := []struct {
		seq    int64
		child  int64
		fields string
		code   string
		msg    string
	}{
		{1, 3, `"op":"endBreak"`, "", "Перерыв закончен"},
		{2, 3, `"op":"endBreak"`, "", "Перерыва сейчас нет"},
		{3, 3, `"op":"endBreak","delta":15`, ErrCodeRange, ""},
		{3, 9, `"op":"endBreak"`, ErrCodeNoChild, ""},
		{3, 3, `"op":"endBreak"`, ErrCodeReplay, ""},
	}
	for i, st := range steps {
		res, data := g.cmdReply(phone, pcKey, cmdData(st.seq, now, st.child, st.fields))
		if res.Error != st.code || res.OK != (st.code == "") || res.Message != st.msg {
			t.Fatalf("шаг %d: %s", i, data)
		}
		if res.OK && (res.Report == nil || res.Report.Children[0].Rest != RestNone || res.Report.Children[0].RestUntilMs != 0) {
			t.Fatalf("шаг %d: отчёт после конца перерыва: %s", i, data)
		}
	}
	if _, applied, _, _ := g.h.get(); strings.Join(applied, " ") != "1:endBreak 2:endBreak" {
		t.Fatalf("применены %v", applied)
	}
	// range (delta) и replay после no_child (seq 3 уже записан) отсекает CheckCommand до Host.
	if n := g.h.applyEnter.Load(); n != 3 {
		t.Fatalf("Host вызван %d раз, нужно 3", n)
	}
}

// Ловит (протокол 5а: отчёт уходит сразу при смене состояния): сообщение пришло после срока, служба
// записала expired — ответ noter без отчёта, а pc/report не отправлен; телефон увидит отметку
// «не доставлено» только с отчётом раз в ReportEvery (в проде 60 с).
func TestLinkNoteExpiredSendsReport(t *testing.T) {
	phone := mustKey(t)
	var pcKey *ecdsa.PrivateKey
	g := newRig(t, func(g *rig) { g.h.st, pcKey = pairedState(t, g.r, phone, 0) })
	g.start()
	_, _, _, before := g.r.snapshot()
	g.h.mu.Lock()
	g.h.noteCode = ErrCodeExpired
	g.h.notes = []NoteReport{{ID: "n-late", Child: 3, State: NoteExpired, AtMs: g.clock.Ms()}}
	g.h.mu.Unlock()
	now := g.clock.Ms()
	// Подпись телефона свежая (ts < exp), а срок по часам службы уже прошёл: решает служба (R-3).
	n := Note{V: 1, T: TypeNote, PC: "pc-x", Phone: "ph1", Seq: 1, TS: now, Child: 3, ID: "n-late", Text: "Иди ужинать",
		ExpRaw: json.RawMessage(fmt.Sprint(now + 1000))}
	raw, _ := json.Marshal(n)
	s, _ := Sign(phone, raw)
	if _, ok := g.r.sendFrom("ph1", KindNote, s, noReply*2); !ok {
		t.Fatal("нет ответа на сообщение после срока")
	}
	waitFor(t, "pc/report с отметкой expired", func() bool {
		_, _, _, reps := g.r.snapshot()
		if len(reps) <= len(before) {
			return false
		}
		data, _ := Verify(&pcKey.PublicKey, reps[len(reps)-1])
		return bytes.Contains(data, []byte(`"id":"n-late"`))
	})
}

// ---------- протокол 1.7: действия ждут компьютер (раздел 5ж) ----------

const (
	heldA = "AAECAwQFBgcICQoLDA0ODw"
	heldB = "EBESExQVFhcYGRobHB0eHw"
	heldC = "ICEiIyQlJicoKSorLC0uLw"
	heldD = "MDEyMzQ1Njc4OTo7PD0-Pw"
	heldE = "QEFCQ0RFRkdISUpLTE1OTw"
)

// heldCmd — data ждущего действия ph1 к pc-x: exp и id сразу после ts (порядок 5ж), затем child и
// поля fields как есть.
func heldCmd(seq, ts int64, exp, id string, child int64, fields string) []byte {
	return []byte(fmt.Sprintf(`{"v":1,"t":"cmd","pc":"pc-x","phone":"ph1","seq":%d,"ts":%d,"exp":%s,"id":%s,"child":%d,%s}`, seq, ts, exp, id, child, fields))
}

// sendCmd — команда и ответ телефону (если пришёл за noReply*2).
func (g *rig) sendCmd(phone, pcKey *ecdsa.PrivateKey, raw []byte) (CmdResult, bool) {
	g.t.Helper()
	s, _ := Sign(phone, raw)
	rep, ok := g.r.sendFrom("ph1", KindCmd, s, noReply*2)
	if !ok {
		return CmdResult{}, false
	}
	var sr Signed
	json.Unmarshal(rep.Body, &sr)
	data, err := Verify(&pcKey.PublicKey, sr)
	if err != nil {
		g.t.Fatal("ответ без подписи компьютера")
	}
	var res CmdResult
	if json.Unmarshal(data, &res) != nil || res.Cmd != HashData(raw) {
		g.t.Fatalf("ответ не на эту команду: %s", data)
	}
	return res, true
}

// Ловит: у ждущего действия сверяется seq (ждавшее «+15» — replay после более поздних команд); в
// службу не уходят id, exp и op (повтор не отсечь, в acts нет op); отказ проверки (range, stale по
// ts) после верной подписи не пишется по id (телефон не узнает итог из acts); повтор id отвечает не
// прежним итогом; временный отказ службы (журнал не прочитан) отвечается — сервер удалил бы
// действие, и оно пропало бы; не записанный RecordAct отвечается; окончательный итог ждущего не
// шлёт отчёт сразу (П10, PL-99).
func TestLinkHeldCmd(t *testing.T) {
	phone := mustKey(t)
	var pcKey *ecdsa.PrivateKey
	g := newRig(t, func(g *rig) { g.h.st, pcKey = pairedState(t, g.r, phone, 10) })
	g.start()
	now := g.clock.Ms()
	exp := fmt.Sprint(now + 3*3600000)
	q := func(id string) string { return `"` + id + `"` }
	waitFor(t, "первый отчёт", func() bool { return g.r.reportCount() > 0 })
	steps := []struct {
		name     string
		raw      []byte
		reply    bool
		code     string
		msg      string
		applied  string // h.applied после шага
		recorded string // h.recorded после шага
		report   bool   // после шага уходит pc/report
		setup    func()
	}{
		{"+15 ждало 2 ч, seq меньше последнего", heldCmd(5, now-2*3600000, exp, q(heldA), 3, `"delta":15`), true, "", "Добавлено 15 минут",
			heldA + ":+15", "", true, nil},
		{"повтор id — прежний итог, без второго эффекта", heldCmd(5, now-2*3600000, exp, q(heldA), 3, `"delta":15`), true, "", "Добавлено 15 минут",
			heldA + ":+15", "", true, nil},
		{"exp строкой — range по id", heldCmd(6, now, `"`+exp+`"`, q(heldB), 3, `"delta":15`), true, ErrCodeRange, "",
			heldA + ":+15", heldB + ":range", true, nil},
		{"повтор range — прежний итог", heldCmd(6, now, `"`+exp+`"`, q(heldB), 3, `"delta":15`), true, ErrCodeRange, "",
			heldA + ":+15", heldB + ":range " + heldB + ":range", true, nil},
		{"ts через 6 мин — stale по id, ответ", heldCmd(7, now+6*60000, exp, q(heldC), 3, `"delta":15`), true, ErrCodeStale, "",
			heldA + ":+15", heldB + ":range " + heldB + ":range " + heldC + ":stale", true, nil},
		{"повтор stale по ts, часы догнали — прежний stale с ответом", heldCmd(7, now, exp, q(heldC), 3, `"delta":15`), true, ErrCodeStale, "",
			heldA + ":+15", heldB + ":range " + heldB + ":range " + heldC + ":stale", true, nil},
		{"id числом — range без записи", heldCmd(8, now, exp, `5`, 3, `"delta":15`), true, ErrCodeRange, "",
			heldA + ":+15", heldB + ":range " + heldB + ":range " + heldC + ":stale", false, nil},
		{"RecordAct не записал — без ответа", heldCmd(9, now, `"x"`, q(heldD), 3, `"delta":15`), false, "", "",
			heldA + ":+15", heldB + ":range " + heldB + ":range " + heldC + ":stale " + heldD + ":range", false,
			func() { g.h.actsBroken = true }},
		{"служба: stale — без ответа", heldCmd(9, now, exp, q(heldE), 3, `"delta":15`), false, "", "",
			heldA + ":+15", heldB + ":range " + heldB + ":range " + heldC + ":stale " + heldD + ":range", false,
			func() { g.h.actsBroken, g.h.heldStale = false, true }},
		{"после временного отказа — выполнено", heldCmd(9, now, exp, q(heldE), 3, `"op":"noForbidden"`), true, "", "Запрет на сегодня снят",
			heldA + ":+15 " + heldE + ":noForbidden", heldB + ":range " + heldB + ":range " + heldC + ":stale " + heldD + ":range", true,
			func() { g.h.heldStale = false }},
	}
	for _, st := range steps {
		if st.setup != nil {
			g.h.mu.Lock()
			st.setup()
			g.h.mu.Unlock()
		}
		before := g.r.reportCount()
		res, ok := g.sendCmd(phone, pcKey, st.raw)
		if ok != st.reply {
			t.Fatalf("%s: ответ %v, нужно %v (%+v)", st.name, ok, st.reply, res)
		}
		if ok && (res.OK != (st.code == "") || res.Error != st.code || res.Message != st.msg) {
			t.Fatalf("%s: %+v, нужно %q %q", st.name, res, st.code, st.msg)
		}
		if st.report {
			waitFor(t, st.name+": отчёт после итога", func() bool { return g.r.reportCount() > before })
		}
		g.h.mu.Lock()
		applied, recorded := strings.Join(g.h.applied, " "), strings.Join(g.h.recorded, " ")
		g.h.mu.Unlock()
		if applied != st.applied || recorded != st.recorded {
			t.Fatalf("%s: применено %q, записано %q", st.name, applied, recorded)
		}
	}
	st, _, _, _ := g.h.get()
	if st.LastSeq != 10 {
		t.Fatalf("ждущие действия тронули LastSeq: %d", st.LastSeq)
	}
	g.h.mu.Lock()
	gate := g.h.gates[0]
	g.h.mu.Unlock()
	if gate != (ActGate{Seq: 5, Exp: now + 3*3600000, ID: heldA, Op: OpExtra, Child: 3}) {
		t.Fatalf("ворота: %+v", gate)
	}
	if g.h.logsWith("ждёт повтора") == 0 {
		t.Fatal("временный отказ не записан в журнал работы")
	}
}

// Ловит: ждущие действия одного опроса выполняются не по порядку отправки (R-10: «+15», «−15» и
// копилка складываются по порядку); на каждое — свой отчёт pc/report вместо одного после пачки;
// ворота без exp (ApplyCommand и другие получают seq) — старый телефон ломается.
func TestLinkHeldBatchOneReport(t *testing.T) {
	phone := mustKey(t)
	var pcKey *ecdsa.PrivateKey
	g := newRig(t, func(g *rig) { g.h.st, pcKey = pairedState(t, g.r, phone, 40) })
	g.start()
	waitFor(t, "первый отчёт", func() bool { return g.r.reportCount() > 0 })
	time.Sleep(30 * time.Millisecond)
	before := g.r.reportCount()
	now := g.clock.Ms()
	exp := fmt.Sprint(now + 3600000)
	raws := [][]byte{
		heldCmd(31, now-3600000, exp, `"`+heldA+`"`, 3, `"delta":15`),
		heldCmd(32, now-3600000, exp, `"`+heldB+`"`, 3, `"delta":30,"op":"bankAdd"`),
		heldCmd(33, now-3600000, exp, `"`+heldC+`"`, 3, `"op":"noForbidden"`),
	}
	bodies := make([]any, len(raws))
	for i, raw := range raws {
		s, _ := Sign(phone, raw)
		bodies[i] = s
	}
	reps, oks := g.r.sendBatch("ph1", KindCmd, bodies, 2*time.Second)
	for i, ok := range oks {
		if !ok || reps[i].Kind != KindCmdR {
			t.Fatalf("действие %d: нет ответа", i)
		}
	}
	waitFor(t, "отчёт после пачки", func() bool { return g.r.reportCount() > before })
	time.Sleep(60 * time.Millisecond)
	if n := g.r.reportCount() - before; n != 1 {
		t.Fatalf("отчётов после пачки %d, нужен один", n)
	}
	want := heldA + ":+15 " + heldB + ":bankAdd:30 " + heldC + ":noForbidden"
	if _, applied, _, _ := g.h.get(); strings.Join(applied, " ") != want {
		t.Fatalf("порядок: %v", applied)
	}
	// Команда без exp — ворота с seq, без id (правила 1.6).
	if res, _ := g.cmdReply(phone, pcKey, cmdData(41, now, 3, `"delta":15`)); !res.OK {
		t.Fatalf("+15 без exp: %+v", res)
	}
	g.h.mu.Lock()
	last := g.h.gates[len(g.h.gates)-1]
	g.h.mu.Unlock()
	if last != (ActGate{Seq: 41, Op: OpExtra, Child: 3}) {
		t.Fatalf("ворота без exp: %+v", last)
	}
}

// Ловит (раздел 6): отчёт компьютера 0.8.7 без held:1 (телефон не станет слать ждущие действия);
// итоги Host.Acts не доходят до pc/report; итоги не едут в отчёте внутри ответа cmdr.
func TestReportHeldAndActs(t *testing.T) {
	phone := mustKey(t)
	var pcKey *ecdsa.PrivateKey
	g := newRig(t, func(g *rig) {
		g.h.st, pcKey = pairedState(t, g.r, phone, 0)
		g.h.actRows = []ActReport{{ID: heldA, Child: 3, Op: OpExtra, State: ActDone, Message: "Добавлено 15 минут", AtMs: 7}}
	})
	g.start()
	var raw []byte
	waitFor(t, "pc/report", func() bool {
		_, _, _, reps := g.r.snapshot()
		if len(reps) == 0 {
			return false
		}
		raw, _ = Verify(&pcKey.PublicKey, reps[len(reps)-1])
		return true
	})
	want := `"held":1,"acts":[{"id":"` + heldA + `","child":3,"op":"extra","state":"done","message":"Добавлено 15 минут","atMs":7}]`
	if !bytes.Contains(raw, []byte(want)) {
		t.Fatalf("pc/report без held и acts: %s", raw)
	}
	res, data := g.cmdReply(phone, pcKey, cmdData(1, g.clock.Ms(), 3, `"delta":15`))
	if res.Report == nil || res.Report.Held != 1 || len(res.Report.Acts) != 1 {
		t.Fatalf("отчёт в ответе: %s", data)
	}
}
