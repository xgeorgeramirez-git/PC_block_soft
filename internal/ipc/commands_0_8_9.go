package ipc

// Раунд 0.8.9 (FB-54, D-135, FR-51): ребёнок сам переносит перерыв на отдых.

// CmdPostponeBreak — «Перенести на N мин» на плашке «ПОРА ОТДОХНУТЬ» и на экране перерыва: ребёнок своего
// сеанса, без пароля, один раз за цикл, на минуты из настроек родителя. Нагрузки нет, ответ —
// PostponeBreakReply.
const CmdPostponeBreak = "PostponeBreak"

// PostponeBreakReply — перерыв перенесён: текст плашки и новое начало.
type PostponeBreakReply struct {
	Message string `json:"message"` // «Перерыв перенесён на 10 минут»
	AtMs    int64  `json:"atMs"`    // новое начало перерыва, UTC мс
}
