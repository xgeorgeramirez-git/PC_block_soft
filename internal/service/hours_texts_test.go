package service

import (
	"testing"

	"pcblock/internal/ipc"
)

// Часы и минуты в сообщениях службы о копилке (D-118, FB-42, П1-15): баланс ≥ 60 мин — «2 ч 30 мин»,
// а не «150 мин», у окна родителя, ребёнка и телефона одним правилом (core.FormatLimit).

// Ловит: «Убавлено …», «В копилке …, столько взять нельзя» и запись журнала об обнулении пишут баланс
// минутами.
func TestBonusTextsInHours(t *testing.T) {
	h, tok, cs := sharedHarness(t)
	id := cs.child.ID
	if _, err := h.store.AppendBonus(id, 150, "за лето"); err != nil {
		t.Fatal(err)
	}
	bad := h.fail(childPeer(), "", ipc.CmdSpendBonus, ipc.SpendBonusRequest{ChildID: id, Minutes: 200})
	if bad.Error != "В копилке 2 ч 30 мин, столько взять нельзя" {
		t.Fatalf("взять больше, чем есть: %q", bad.Error)
	}
	var rep ipc.BonusChangeReply
	h.ok(adminPeer(), tok, ipc.CmdReduceBonus, ipc.ReduceBonusRequest{ChildID: id, Minutes: 30}, &rep)
	if rep.Message != "Убавлено 30 минут. Баланс 2 ч" {
		t.Fatalf("убавить: %q", rep.Message)
	}
	h.ok(adminPeer(), tok, ipc.CmdClearBonus, ipc.ClearBonusRequest{ChildID: id}, nil)
	if got := h.journalTexts(evBonusClear); len(got) != 1 || got[0] != "Миша: Копилка обнулена родителем (было 2 ч)" {
		t.Fatalf("журнал обнуления: %q", got)
	}
}
