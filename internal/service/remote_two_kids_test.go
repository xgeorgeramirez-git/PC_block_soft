package service

import (
	"encoding/json"
	"testing"
	"time"

	"pcblock/internal/core"
	"pcblock/internal/ipc"
	"pcblock/internal/remote"
)

// Два ребёнка с одного телефона (FB-56): раньше управление проверялось на одном. Миша и Коля вошли каждый в
// свой сеанс (быстрая смена пользователя), команды идут по очереди каждому.

// Ловит: команда второму ребёнку меняет первого (или обоих), плашка уходит в чужой сеанс, отчёт путает
// строки детей.
func TestTwoKidsEveryCommandHitsItsChild(t *testing.T) {
	e := newActsEnv(t, withChild(child2SID, "Коля", 60))
	h, host := e.h, e.host()
	h.childLogsIn()
	h.child2LogsIn()
	misha, kolya := h.childID(childSID), h.childID(child2SID)
	snap := func() map[int64]string {
		out := map[int64]string{}
		for _, c := range host.Children(false) {
			raw, _ := json.Marshal(c)
			out[c.ID] = string(raw)
		}
		return out
	}
	seq := int64(100)
	rules := func(id int64) *remote.Rules {
		seq++
		return host.ApplyRules(e.gen, remote.ActGate{Seq: seq}, remote.Command{Op: remote.OpRulesGet, Child: id}).Rules
	}
	for _, id := range []int64{misha, kolya} {
		if err := h.store.SetBreakRules(id, core.BreakRules{Enabled: true, AfterMin: 15, WarnMin: 1, RestMin: 5, SelfRestMin: 5}); err != nil {
			t.Fatal(err)
		}
		h.svc.applyRules(h.svc.children[id], h.svc.readRules(id))
	}
	n := 0
	for _, who := range []struct {
		id, other int64
		name      string
	}{{kolya, misha, "Коля"}, {misha, kolya, "Миша"}} {
		for _, op := range []struct {
			name string
			run  func(g remote.ActGate) string
		}{
			{"+15", func(g remote.ActGate) string { _, c, _ := host.ApplyCommand(e.gen, g, who.id, 15); return c }},
			{"-5", func(g remote.ActGate) string { _, c, _ := host.ApplyCommand(e.gen, g, who.id, -5); return c }},
			{"копилка", func(g remote.ActGate) string {
				_, c, _ := host.ApplyBank(e.gen, g, who.id, remote.OpBankAdd, 30)
				return c
			}},
			{"перерывы выключить", func(g remote.ActGate) string { _, c, _ := host.ApplyBreakSet(e.gen, g, who.id, false); return c }},
			{"перерывы включить", func(g remote.ActGate) string { _, c, _ := host.ApplyBreakSet(e.gen, g, who.id, true); return c }},
		} {
			before := snap()
			n++
			g := e.held(who.name+op.name, remote.OpExtra, who.id)
			if code := op.run(g); code != "" {
				t.Fatalf("%s, %s: отказ %q", who.name, op.name, code)
			}
			after := snap()
			if after[who.other] != before[who.other] {
				t.Fatalf("%s, %s изменила другого ребёнка:\n%s\n%s", who.name, op.name, before[who.other], after[who.other])
			}
			if after[who.id] == before[who.id] {
				t.Fatalf("%s, %s ничего не изменила: %s", who.name, op.name, after[who.id])
			}
		}
		// Лимиты: у каждого свои версии и свои значения.
		was := rules(who.other)
		r := rules(who.id)
		ls := append([]remote.RuleLimit(nil), r.Limits...)
		ls[0].TotalMin = 95
		if out := host.ApplyRules(e.gen, e.held(who.name+"rules", remote.OpRulesSet, who.id), remote.Command{Op: remote.OpRulesSet, Child: who.id, HasLimits: true, Limits: ls, LimitsVer: r.LimitsVer}); out.Code != "" {
			t.Fatalf("%s: лимиты: %+v", who.name, out)
		}
		if now := rules(who.other); now.LimitsVer != was.LimitsVer {
			t.Fatalf("лимиты %s изменили версию другого ребёнка", who.name)
		}
	}
	// Итоги ждущих действий: у каждого — свой ребёнок (телефон показывает их на карточке этого ребёнка).
	per := map[int64]int{}
	for _, a := range host.Acts() {
		per[a.Child]++
	}
	if per[misha] != 6 || per[kolya] != 6 {
		t.Fatalf("итоги по детям %v (действий %d)", per, n)
	}
	// Плашка «Добавлено» — каждому в свой сеанс.
	for _, s := range []struct {
		session uint32
		name    string
	}{{childSession, "Миша"}, {child2Session, "Коля"}} {
		added := 0
		for _, c := range h.svc.guardCmd[s.session] {
			if c.Kind == ipc.GuardCmdNotice && c.Notice == ipc.NoticeAdded {
				added++
			}
		}
		if added != 1 {
			t.Fatalf("%s: плашек «Добавлено» %d, ждали одну", s.name, added)
		}
	}
}

// Ловит: перерыв одного ребёнка снимается командой другому; «Убрать перерыв» до начала не снимает плашку.
func TestTwoKidsBreaks(t *testing.T) {
	e := newActsEnv(t, withChild(child2SID, "Коля", 60))
	h, host := e.h, e.host()
	h.childLogsIn()
	h.child2LogsIn()
	misha, kolya := h.childID(childSID), h.childID(child2SID)
	at := h.clock.Now().Add(3 * time.Minute).UnixMilli()
	for _, id := range []int64{misha, kolya} {
		h.store.SetBreakRules(id, core.BreakRules{Enabled: true, AfterMin: 15, WarnMin: 5, RestMin: 5, SelfRestMin: 5})
		cs := h.svc.children[id]
		h.svc.applyRules(cs, h.svc.readRules(id))
		ms := at
		cs.eng.RestoreBreak(core.BreakState{CountedS: 900, BreakAtMs: &ms})
	}
	row := func(id int64) remote.ChildReport {
		for _, c := range host.Children(false) {
			if c.ID == id {
				return c
			}
		}
		t.Fatalf("нет ребёнка %d в отчёте", id)
		return remote.ChildReport{}
	}
	if c := row(kolya); c.RestAtMs != at || c.Breaks != remote.BreaksOn || c.Rest != remote.RestNone {
		t.Fatalf("объявленный перерыв в отчёте: %+v", c)
	}
	if msg, code, _ := host.ApplyEndBreak(e.gen, e.held("b1", remote.OpEndBreak, kolya), kolya); code != "" || msg != "Перерыв убран" {
		t.Fatalf("убрать до начала: %q %q", msg, code)
	}
	if row(kolya).RestAtMs != 0 || row(misha).RestAtMs != at {
		t.Fatalf("после: Коля %d, Миша %d", row(kolya).RestAtMs, row(misha).RestAtMs)
	}
	if got := h.journalTexts(core.EvRestEnded); len(got) != 1 || got[0] != "Коля: перерыв на отдых убран с телефона до начала" {
		t.Fatalf("журнал %v", got)
	}
	if msg, code, _ := host.ApplyBreakSet(e.gen, e.held("b2", remote.OpBreakSet, misha), misha, false); code != "" || msg != "Перерывы на отдых выключены" {
		t.Fatalf("выключить: %q %q", msg, code)
	}
	if m, k := row(misha), row(kolya); m.Breaks != remote.BreaksOff || m.RestAtMs != 0 || k.Breaks != remote.BreaksOn {
		t.Fatalf("после выключения: Миша %+v, Коля %+v", m, k)
	}
	if b, _ := h.store.GetBreakRules(misha); b.Enabled || b.AfterMin != 15 || b.RestMin != 5 {
		t.Fatalf("остальные настройки отдыха тронуты: %+v", b)
	}
}
