package ipc

import (
	"testing"

	"pcblock/internal/core"
)

// Ловит: в запретные часы мини-панель и «Итоги» окна ребёнка называют причину иначе, чем
// заголовок экрана блокировки, или строка использования теряется по дороге (D-124, 8.2.3 п. 2).
func TestChildStatusForbiddenNamesReason(t *testing.T) {
	d := core.Decision{
		Status: core.StatusForbidden, Lock: core.LockForbidden, Reason: core.ReasonForbidden,
		Until: "Можно снова: завтра в 07:00", Used: core.UsedForbiddenText(57*60, 600, false),
	}
	s := ChildStatusFrom("Миша", d)
	if s.Lock != LockForbidden || s.Reason != "Запретные часы" {
		t.Fatalf("экран %q, причина %q; want forbidden, «Запретные часы»", s.Lock, s.Reason)
	}
	if s.Summary != "Запретные часы" || s.Tooltip != "Запретные часы" {
		t.Errorf("строка мини-панели %q, подсказка %q; want «Запретные часы»", s.Summary, s.Tooltip)
	}
	if s.Used != "Использовано сегодня: 57 мин из 10 ч" {
		t.Errorf("Used = %q, want «Использовано сегодня: 57 мин из 10 ч»", s.Used)
	}
}
