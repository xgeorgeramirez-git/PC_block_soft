package ipc

// Фидбек-раунд 0.8.5: последний отчёт перед сном (FR-40, D-119), приёмка S67.

// CmdTestPower — тестовое событие питания (только тестовый режим, S67): служба принимает его тем же
// путём, что событие диспетчера служб PBT_APMSUSPEND / PBT_APMRESUMEAUTOMATIC. Нагрузка —
// TestPowerRequest, ответ — Empty.
const CmdTestPower = "TestPower"

// TestPowerRequest — событие питания для CmdTestPower.
type TestPowerRequest struct {
	Event string `json:"event"` // TestPower*
}

// События TestPower.
const (
	TestPowerSuspend = "suspend" // уход в сон или гибернацию: последний отчёт «спит»
	TestPowerResume  = "resume"  // выход из сна: опрос и отчёт сразу
)
