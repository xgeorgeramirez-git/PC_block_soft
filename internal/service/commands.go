package service

import (
	"fmt"
	"time"

	"pcblock/internal/ipc"
)

// clientKind — вид клиента канала по Peer (NFR-9, Review Focus 7). Права команды зависят от
// вида клиента, родительской сессии и тестового режима; канал сам права не проверяет.
type clientKind int

const (
	kindChild  clientKind = iota // процесс обычного пользователя, отмеченного детским
	kindUser                     // процесс другого обычного пользователя
	kindAdmin                    // администратор без повышения
	kindElev                     // администратор с повышением (UAC)
	kindGuard                    // страж: система в сеансе ребёнка
	kindSystem                   // система в другом сеансе или не в сеансе ребёнка
)

func (k clientKind) String() string {
	return [...]string{"ребёнок", "другой пользователь", "администратор", "повышенный администратор", "страж", "система"}[k]
}

// callCtx — один вызов команды.
type callCtx struct {
	s       *Service
	peer    ipc.Peer
	msg     ipc.Msg
	real    time.Time
	kind    clientKind
	parent  *parentSession // действующая родительская сессия вызывающего, если есть
	viaBind bool           // вызов разрешён привязкой стража (после верного пароля)
	session *sessState     // сеанс стража
	self    *childState    // ребёнок-инициатор своего сеанса (childSelf): трата копилки без пароля
}

// check возвращает "" если вызов разрешён, иначе готовый текст отказа.
type check func(c *callCtx) string

// classify определяет вид клиента.
func (s *Service) classify(p ipc.Peer) clientKind {
	switch {
	case p.System:
		if ss := s.sessions[p.SessionID]; ss != nil && ss.childID != 0 {
			return kindGuard
		}
		return kindSystem
	case p.Admin && p.Elevated:
		return kindElev
	case p.Admin:
		return kindAdmin
	case s.childBySID(p.SID) != nil:
		return kindChild
	}
	return kindUser
}

// --- проверки ---------------------------------------------------------------------------

func anyone() check { return func(*callCtx) string { return "" } }

// kinds разрешает вызов указанным видам клиента.
func kinds(ks ...clientKind) check {
	return func(c *callCtx) string {
		for _, k := range ks {
			if c.kind == k {
				return ""
			}
		}
		return textDenyKind
	}
}

// users: любой процесс пользователя (не система).
func users() check { return kinds(kindChild, kindUser, kindAdmin, kindElev) }

// elevated: только администратор с повышением (R20).
func elevated() check {
	return func(c *callCtx) string {
		if c.kind == kindElev {
			return ""
		}
		return textNeedAdmin
	}
}

// admins: администратор, с повышением или без (тестовые команды: режим сам включает администратор).
func admins() check { return kinds(kindAdmin, kindElev) }

func notConfigured() check {
	return func(c *callCtx) string {
		if c.s.configured() {
			return textAlreadySetup
		}
		return ""
	}
}

// parentToken: нужна действующая родительская сессия вызывающего процесса. touch = true:
// действие продлевает сессию.
func parentToken(touch bool) check {
	return func(c *callCtx) string {
		if c.kind == kindGuard || c.kind == kindSystem {
			return textNeedParent
		}
		if c.msg.Token == "" {
			return textNeedParent
		}
		c.parent = c.s.parentFor(c.peer, c.msg.Token, c.real, touch)
		if c.parent == nil {
			return textSessionEnded
		}
		return ""
	}
}

// bound: страж, только что проведший верную проверку пароля (одно действие, 30 с).
func bound() check {
	return func(c *callCtx) string {
		if c.kind != kindGuard {
			return textDenyKind
		}
		if !c.s.guardBound(c.peer.SessionID, c.real) {
			return textNeedParent
		}
		c.viaBind = true
		c.session = c.s.sessions[c.peer.SessionID]
		return ""
	}
}

// childSelf: ребёнок своего сеанса (значок kindChild по SID или страж kindGuard по
// сеансу). Устанавливает c.self — его childState; обработчик обязан ограничить действие
// этим ребёнком (трата копилки без пароля, FR-11; минор m3 ревью: не тронуть чужую копилку).
func childSelf() check {
	return func(c *callCtx) string {
		switch c.kind {
		case kindChild:
			c.self = c.s.childBySID(c.peer.SID)
		case kindGuard:
			if ss := c.s.sessions[c.peer.SessionID]; ss != nil {
				c.self = c.s.children[ss.childID]
			}
		}
		if c.self == nil {
			return textDenyKind
		}
		return ""
	}
}

func testMode(inner check) check {
	return func(c *callCtx) string {
		if !c.s.cfg.Test.Enabled {
			return textTestOnly
		}
		return inner(c)
	}
}

func and(cs ...check) check {
	return func(c *callCtx) string {
		for _, f := range cs {
			if d := f(c); d != "" {
				return d
			}
		}
		return ""
	}
}

// or разрешает вызов, если разрешает любая проверка; иначе отказ последней из подходящих по виду.
func or(cs ...check) check {
	return func(c *callCtx) string {
		first := ""
		for _, f := range cs {
			d := f(c)
			if d == "" {
				return ""
			}
			if first == "" {
				first = d
			}
		}
		return first
	}
}

// rule — строка таблицы прав.
type rule struct {
	allow   check
	handler func(*Service, *callCtx) ipc.Reply
}

// commandRules — таблица прав на каждую команду из ipc.AllCommands. Команды без строки
// отклоняются как неразобранные, а тест следит, чтобы строка была у каждой команды канала.
var commandRules map[string]rule

func init() {
	commandRules = map[string]rule{
		ipc.CmdHello:          {anyone(), (*Service).hHello},
		ipc.CmdGetChildStatus: {users(), (*Service).hGetChildStatus},
		ipc.CmdOpenWindow:     {or(users(), bound(), kinds(kindGuard)), (*Service).hOpenWindow},
		ipc.CmdWindowClosing:  {users(), (*Service).hWindowClosing},

		ipc.CmdListAccounts:   {or(and(elevated(), unconfiguredCheck()), parentToken(false)), (*Service).hListAccounts},
		ipc.CmdSetup:          {and(elevated(), notConfigured()), (*Service).hSetup},
		ipc.CmdResetPassword:  {elevated(), (*Service).hResetPassword},
		ipc.CmdUninstallCheck: {elevated(), (*Service).hUninstallCheck},

		ipc.CmdLogin:         {or(users(), kinds(kindGuard)), (*Service).hLogin},
		ipc.CmdExtendSession: {users(), (*Service).hExtendSession},
		ipc.CmdLogout:        {users(), (*Service).hLogout},
		ipc.CmdSessionState:  {users(), (*Service).hSessionState},

		ipc.CmdGetToday:       {parentToken(false), (*Service).hGetToday},
		ipc.CmdGetChildRules:  {parentToken(false), (*Service).hGetChildRules},
		ipc.CmdSaveLimits:     {parentToken(true), (*Service).hSaveLimits},
		ipc.CmdAddExtra:       {or(parentToken(true), bound()), (*Service).hAddExtra},
		ipc.CmdReduceExtra:    {parentToken(true), (*Service).hReduceExtra},
		ipc.CmdClearExtra:     {parentToken(true), (*Service).hClearExtra},
		ipc.CmdUndoExtra:      {parentToken(true), (*Service).hUndoExtra},
		ipc.CmdClearBlock:     {or(parentToken(true), bound()), (*Service).hClearBlock},
		ipc.CmdListEvents:     {parentToken(false), (*Service).hListEvents},
		ipc.CmdChangePassword: {parentToken(true), (*Service).hChangePassword},
		ipc.CmdSetChildren:    {parentToken(true), (*Service).hSetChildren},
		ipc.CmdParentStats:    {parentToken(false), (*Service).hParentStats},
		ipc.CmdClearStats:     {parentToken(true), (*Service).hClearStats},
		ipc.CmdClearJournal:   {parentToken(true), (*Service).hClearJournal},

		ipc.CmdGetDiag:  {parentToken(false), (*Service).hGetDiag},
		ipc.CmdSetDiag:  {parentToken(true), (*Service).hSetDiag},
		ipc.CmdOpenLogs: {parentToken(false), (*Service).hOpenLogs},

		ipc.CmdSetNoForbidden:    {parentToken(true), (*Service).hSetNoForbidden},
		ipc.CmdClearBonus:        {parentToken(true), (*Service).hClearBonus},
		ipc.CmdReduceBonus:       {parentToken(true), (*Service).hReduceBonus},
		ipc.CmdCreatePromo:       {parentToken(true), (*Service).hCreatePromo},
		ipc.CmdListPromos:        {parentToken(false), (*Service).hListPromos},
		ipc.CmdRedeemPromo:       {childSelf(), (*Service).hRedeemPromo},
		ipc.CmdGeneratePromos:    {parentToken(true), (*Service).hGeneratePromos},
		ipc.CmdClearPromoHistory: {parentToken(true), (*Service).hClearPromoHistory},
		ipc.CmdGetBonusRate:      {parentToken(false), (*Service).hGetBonusRate},
		ipc.CmdSetBonusRate:      {parentToken(true), (*Service).hSetBonusRate},

		ipc.CmdGetSchedule:  {parentToken(false), (*Service).hGetSchedule},
		ipc.CmdSaveSchedule: {parentToken(true), (*Service).hSaveSchedule},
		ipc.CmdPause:        {parentToken(true), (*Service).hPause},
		ipc.CmdEndPause:     {parentToken(true), (*Service).hEndPause},
		ipc.CmdGrantBonus:   {parentToken(true), (*Service).hGrantBonus},
		ipc.CmdUndoBonus:    {parentToken(true), (*Service).hUndoBonus},
		ipc.CmdGetBonus:     {or(parentToken(false), childSelf()), (*Service).hGetBonus},
		ipc.CmdCopyRules:    {parentToken(true), (*Service).hCopyRules},
		// «Закончить перерыв» (R27): родитель из своего окна или паролем на экране перерыва.
		ipc.CmdEndBreak: {or(parentToken(true), bound()), (*Service).hEndBreak},
		// «Перенести на N мин» — ребёнок своего сеанса без пароля, раз за цикл (FB-54).
		ipc.CmdPostponeBreak: {childSelf(), (*Service).hPostponeBreak},

		ipc.CmdMyToday:      {users(), (*Service).hMyToday},
		ipc.CmdFirstRunSeen: {users(), (*Service).hFirstRunSeen},
		// «Попросить ещё» — ребёнок с паролем родителя внутри (как экран блокировки, FR-10).
		ipc.CmdAskMore: {or(users(), bound()), (*Service).hAskMore},
		// «Взять из копилки» — ребёнок своего сеанса без пароля (FR-11).
		ipc.CmdSpendBonus: {childSelf(), (*Service).hSpendBonus},

		ipc.CmdGuardPoll:       {kinds(kindGuard), (*Service).hGuardPoll},
		ipc.CmdGuardLogoff:     {kinds(kindGuard), (*Service).hGuardLogoff},
		ipc.CmdGuardShutdown:   {kinds(kindGuard), (*Service).hGuardShutdown},
		ipc.CmdGuardSwitchUser: {kinds(kindGuard), (*Service).hGuardSwitchUser},
		ipc.CmdGuardClosing:    {kinds(kindGuard), (*Service).hGuardClosing},

		ipc.CmdTrayClosing: {users(), (*Service).hTrayClosing},

		ipc.CmdTestGuard:   {testMode(admins()), (*Service).hTestGuard},
		ipc.CmdTestClock:   {testMode(admins()), (*Service).hTestClock},
		ipc.CmdTestSession: {testMode(admins()), (*Service).hTestSession},
		ipc.CmdTestSeedDay: {testMode(admins()), (*Service).hTestSeedDay},
		ipc.CmdTestPower:   {testMode(admins()), (*Service).hTestPower},
		ipc.CmdGuardState:  {testMode(kinds(kindGuard, kindAdmin, kindElev)), (*Service).hGuardState},

		// M3: программы (FR-20) — только родитель; снимок для мастера (FR-2) — только до настройки.
		ipc.CmdListPrograms:        {parentToken(false), (*Service).hListPrograms},
		ipc.CmdDecideProgram:       {parentToken(true), (*Service).hDecideProgram},
		ipc.CmdSetProgramsCategory: {parentToken(true), (*Service).hSetProgramsCategory},
		ipc.CmdUndoProgram:         {parentToken(true), (*Service).hUndoProgram},
		ipc.CmdSetProgramsHidden:   {parentToken(true), (*Service).hSetProgramsHidden},
		ipc.CmdRenameProgram:       {parentToken(true), (*Service).hRenameProgram},
		ipc.CmdGroupCreate:         {parentToken(true), (*Service).hGroupCreate},
		ipc.CmdGroupAdd:            {parentToken(true), (*Service).hGroupAdd},
		ipc.CmdGroupUngroup:        {parentToken(true), (*Service).hGroupUngroup},
		ipc.CmdGroupUndo:           {parentToken(true), (*Service).hUndoProgram}, // слот отмены один (PL-83)
		ipc.CmdScanPrograms:        {and(elevated(), unconfiguredCheck()), (*Service).hScanPrograms},

		// M4: сайты (FR-21) — только родитель; программы «до обновления» — только тестовый режим.
		ipc.CmdListSites:        {parentToken(false), (*Service).hListSites},
		ipc.CmdAddSite:          {parentToken(true), (*Service).hAddSite},
		ipc.CmdRemoveSite:       {parentToken(true), (*Service).hRemoveSite},
		ipc.CmdAddSites:         {parentToken(true), (*Service).hAddSites},
		ipc.CmdRestoreSites:     {parentToken(true), (*Service).hRestoreSites},
		ipc.CmdRemoveSites:      {parentToken(true), (*Service).hRemoveSites},
		ipc.CmdSetAdultFilter:   {parentToken(true), (*Service).hSetAdultFilter},
		ipc.CmdTestSeedPrograms: {testMode(admins()), (*Service).hTestSeedPrograms},

		// M5b: автозагрузка (FR-39) — только родитель.
		ipc.CmdListStartup: {parentToken(false), (*Service).hListStartup},
		ipc.CmdSetStartup:  {parentToken(true), (*Service).hSetStartup},

		// M7: связь с телефоном (FR-40) — только родитель.
		ipc.CmdGetRemote:         {parentToken(false), (*Service).hGetRemote},
		ipc.CmdSetRemote:         {parentToken(true), (*Service).hSetRemote},
		ipc.CmdRemotePairStart:   {parentToken(true), (*Service).hRemotePairStart},
		ipc.CmdRemotePairCancel:  {parentToken(true), (*Service).hRemotePairCancel},
		ipc.CmdRemotePairConfirm: {parentToken(true), (*Service).hRemotePairConfirm},
		ipc.CmdRemoteUnpair:      {parentToken(true), (*Service).hRemoteUnpair},
	}
}

// unconfiguredCheck разрешает вызов, пока программа не настроена (мастер до пароля).
func unconfiguredCheck() check {
	return func(c *callCtx) string {
		if c.s.configured() {
			return textNeedParent
		}
		return ""
	}
}

// Handle разбирает одну команду канала: определяет вид клиента, сверяется с таблицей прав и
// вызывает обработчик. real: настоящий момент. Внутренняя ошибка обработчика не роняет службу.
func (s *Service) Handle(peer ipc.Peer, msg ipc.Msg, real time.Time) (rep ipc.Reply) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.real = real
	if s.stopping {
		return ipc.Fail(textRetry)
	}
	r, ok := commandRules[msg.Cmd]
	if !ok {
		return ipc.Fail(ipc.TextBadRequest)
	}
	c := &callCtx{s: s, peer: peer, msg: msg, real: real, kind: s.classify(peer)}
	if denial := r.allow(c); denial != "" {
		s.logRate(fmt.Sprintf("deny %s %d %s", msg.Cmd, peer.PID, c.kind), "Отказ: команда %s от процесса %s (%s): %s", msg.Cmd, peer, c.kind, denial)
		return ipc.Fail(denial)
	}
	s.vlogf("команда %s от процесса %s (%s)", msg.Cmd, peer, c.kind)
	defer func() {
		if p := recover(); p != nil {
			s.cfg.Logf("Внутренняя ошибка в команде %s: %v", msg.Cmd, p)
			rep = ipc.Fail(ipc.TextInternal)
		}
	}()
	return r.handler(s, c)
}
