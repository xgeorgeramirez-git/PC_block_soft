package service

import (
	"time"

	"pcblock/internal/ipc"
	"pcblock/internal/remote"
)

// События питания и последний отчёт телефону (протокол 1.6, раздел 7, D-119, FR-40).
//
// Ruling R-5: golang.org/x/sys/windows/svc отвечает диспетчеру служб на событие питания сразу, не
// дожидаясь Execute, — Windows может уснуть раньше, чем уйдёт отчёт «спит». Это лучшее усилие:
// телефон тогда покажет «Не на связи с HH:MM», как раньше. Свой HandlerEx — бэклог.

// finalReportWait — сколько служба ждёт последний отчёт при остановке и уходе в сон (раздел 7).
const finalReportWait = 5 * time.Second

// PowerEvent — событие питания Windows (PBT_*), которое хозяин службы передаёт в OnPower.
type PowerEvent int

const (
	PowerSuspend PowerEvent = iota + 1 // PBT_APMSUSPEND: уход в сон или гибернацию
	PowerResume                        // PBT_APMRESUMESUSPEND, PBT_APMRESUMEAUTOMATIC: выход из сна
)

func (e PowerEvent) String() string {
	switch e {
	case PowerSuspend:
		return "уход в сон"
	case PowerResume:
		return "выход из сна"
	}
	return "событие питания"
}

// OnPower принимает событие питания. Уход в сон: под s.mu учёт дня и граница часов записаны, затем
// без блокировки последний отчёт (Host.Children берёт s.mu) не дольше finalReportWait; связь не
// выключается. Без вошедших пользователей — «выключен», а не «спит» (R-10: быстрый запуск Windows 11
// делает «Завершение работы» гибернацией сеанса 0). Выход из сна — пауза опроса сброшена, обычный
// отчёт сразу (повтор безвреден).
func (s *Service) OnPower(ev PowerEvent, real time.Time) {
	s.mu.Lock()
	s.real = real
	if s.stopping || !s.started {
		s.mu.Unlock()
		return
	}
	l := s.rem.link
	power := remote.PowerSleep
	if ev == PowerSuspend {
		s.saveClock(real)
		for _, id := range s.childOrder() {
			s.saveDay(s.children[id])
		}
		if !s.anyoneSignedIn() {
			power = remote.PowerOff
		}
	}
	s.mu.Unlock()
	switch ev {
	case PowerSuspend:
		if l == nil {
			s.cfg.Logf("Уход в сон: связь с телефоном выключена, последнего отчёта нет")
			return
		}
		s.finalReport(l, power, real, "уход в сон")
	case PowerResume:
		s.cfg.Logf("Выход из сна")
		if l != nil {
			l.Resume()
		}
	}
}

// finalReport шлёт последний отчёт (вне s.mu) и пишет итог в журнал работы службы.
func (s *Service) finalReport(l *remote.Link, power string, at time.Time, why string) {
	if l.FinalReport(power, at, finalReportWait) {
		s.cfg.Logf("%s: последний отчёт телефону ушёл (%s)", why, power)
		return
	}
	s.cfg.Logf("%s: последний отчёт телефону не ушёл", why)
}

// anyoneSignedIn — в Windows есть сеанс с вошедшим пользователем (под s.mu): экран входа без
// пользователя не считается.
func (s *Service) anyoneSignedIn() bool {
	for _, ss := range s.sessions {
		if ss.sid != "" || ss.user != "" {
			return true
		}
	}
	return false
}

// hTestPower подаёт службе событие питания тем же путём, что диспетчер служб (только тестовый
// режим, приёмка S67). OnPower берёт s.mu сам и шлёт отчёт вне её: обработчик её отпускает.
func (s *Service) hTestPower(c *callCtx) ipc.Reply {
	var req ipc.TestPowerRequest
	if c.msg.Into(&req) != nil {
		return bad()
	}
	var ev PowerEvent
	switch req.Event {
	case ipc.TestPowerSuspend:
		ev = PowerSuspend
	case ipc.TestPowerResume:
		ev = PowerResume
	default:
		return bad()
	}
	s.cfg.Logf("Тестовое событие питания: %s", req.Event)
	s.unlocked(func() { s.OnPower(ev, c.real) })
	return ipc.OK(ipc.Empty{})
}
