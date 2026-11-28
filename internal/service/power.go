package service

import "pcblock/internal/ipc"

// hTestPower подаёт службе событие питания тем же путём, что диспетчер служб (только тестовый
// режим, приёмка S67).
func (s *Service) hTestPower(c *callCtx) ipc.Reply {
	var req ipc.TestPowerRequest
	if c.msg.Into(&req) != nil {
		return bad()
	}
	switch req.Event {
	case ipc.TestPowerSuspend, ipc.TestPowerResume:
	default:
		return bad()
	}
	s.cfg.Logf("Тестовое событие питания: %s", req.Event)
	return ipc.OK(ipc.Empty{})
}
