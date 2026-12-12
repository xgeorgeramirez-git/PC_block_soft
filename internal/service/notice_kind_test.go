package service

import (
	"testing"

	"pcblock/internal/ipc"
)

// Ловит (PL-81, 8.2.2 п. 5): служба шлёт стражу короткое сообщение без явного вида — страж угадывает
// стикер по словам текста, и новая формулировка у отправителя молча даёт чужой стикер. Каждый
// отправитель noticeGuards ставит свой вид; текст — как прежде.
func TestNoticeGuardsSendKind(t *testing.T) {
	h := newHarness(t, withChild(childSID, "Миша", 120), configured())
	h.start()
	h.childLogsIn()
	tok := h.login(adminPeer())
	id := h.childID(childSID)
	h.ok(adminPeer(), tok, ipc.CmdCreatePromo, ipc.CreatePromoRequest{Code: "two", Minutes: 20}, nil)
	_ = h.poll(activeSample) // сбросить накопленное

	for _, c := range []struct {
		name       string
		act        func()
		kind, text string
	}{
		{"доп. время из окна", func() {
			h.ok(adminPeer(), tok, ipc.CmdAddExtra, ipc.AddExtraRequest{ChildID: id, Minutes: 15}, nil)
		}, ipc.NoticeAdded, "Добавлено 15 минут"},
		{"убрать часть доп. времени", func() {
			h.ok(adminPeer(), tok, ipc.CmdReduceExtra, ipc.ReduceExtraRequest{ChildID: id, Minutes: 5}, nil)
		}, ipc.NoticeRemoved, "Убрано 5 минут"},
		{"убрать всё доп. время", func() {
			h.ok(adminPeer(), tok, ipc.CmdClearExtra, ipc.ClearExtraRequest{ChildID: id}, nil)
		}, ipc.NoticeRemoved, "Доп. время убрано"},
		{"пауза", func() {
			h.ok(adminPeer(), tok, ipc.CmdPause, ipc.PauseRequest{ChildID: id, Preset: ipc.PauseMin15}, nil)
		}, ipc.NoticePause, "Пауза 15 мин"},
		{"конец паузы", func() {
			h.ok(adminPeer(), tok, ipc.CmdEndPause, ipc.EndPauseRequest{ChildID: id}, nil)
		}, ipc.NoticePauseEnded, "Пауза закончилась"},
		{"снять запрет на сегодня", func() {
			h.ok(adminPeer(), tok, ipc.CmdSetNoForbidden, ipc.SetNoForbiddenRequest{ChildID: id, On: true}, nil)
		}, ipc.NoticeNoForbidden, "Сегодня запретные часы не действуют"},
		{"промокод из окна ребёнка", func() {
			h.ok(childPeer(), "", ipc.CmdRedeemPromo, ipc.RedeemPromoRequest{Code: "two"}, nil)
		}, ipc.NoticeAdded, "Добавлено 20 минут"},
	} {
		c.act()
		rep := h.poll(activeSample)
		if len(rep.Commands) != 1 {
			t.Errorf("%s: команды стражу %+v, ждали одно сообщение", c.name, rep.Commands)
			continue
		}
		if got := rep.Commands[0]; got.Kind != ipc.GuardCmdNotice || got.Notice != c.kind || got.Text != c.text {
			t.Errorf("%s: %+v, ждали вид %q и текст %q", c.name, got, c.kind, c.text)
		}
	}
}
