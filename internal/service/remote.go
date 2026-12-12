package service

import (
	"encoding/json"
	"sort"
	"strings"
	"sync"
	"time"

	"pcblock/internal/core"
	"pcblock/internal/ipc"
	"pcblock/internal/programs"
	"pcblock/internal/remote"
)

// Связь с телефоном (M7, FR-40, docs/07_Протокол_связи.md). Сеть — только в internal/remote;
// здесь состояние в settings, порт remote.Host и команды блока «Телефон» окна родителя.
//
// Блокировки (план M7, «Без взаимоблокировок»): обработчики держат s.mu и зовут только
// неблокирующие методы Link (Start, Stop, StartPairing…); методы remoteHost сами берут s.mu;
// ждать горутины связи (Link.Wait) — только вне s.mu (reapLink, Shutdown).

const (
	settingRemote    = "remote.state" // одна запись JSON: remote.State + enabled, url (PL-55)
	extraSourcePhone = "phone"        // подробность source события EvExtraTime с телефона
	remoteReportEach = 60 * time.Second
	remoteStopWait   = 5 * time.Second // остановка службы ждёт горутины связи не дольше
	remoteReapWait   = time.Minute     // остановленная связь: горутины должны закончиться за это время
)

// Действия события evRemote (подробность action).
const (
	remoteActOn       = "on"
	remoteActOff      = "off"
	remoteActPaired   = remote.EventPaired
	remoteActUnpaired = remote.EventUnpaired
	remoteActLost     = remote.EventLost
)

// Тексты блока «Телефон» (родителю на «вы»).
const (
	textRemoteURL     = "Адрес должен начинаться с https://" // его же ждёт мок окна (REMOTE_URL_ERROR)
	textRemoteOff     = "Чтобы подключить телефон, включите связь с телефоном"
	textRemoteNoState = "Не удалось прочитать настройки связи. Попробуйте ещё раз"
)

// remoteStored — запись settingRemote: состояние связи целиком.
type remoteStored struct {
	remote.State
	Enabled bool   `json:"enabled"`
	URL     string `json:"url"`
}

// remoteState — связь с телефоном в памяти службы (под s.mu).
type remoteState struct {
	loaded bool         // запись прочитана (или её нет): st — истина
	st     remoteStored // копия записи в базе; пишется только целиком (writeRemote)
	link   *remote.Link // nil — связь выключена: горутин нет, соединений нет (S56)
	// unpairing — телефон, который родитель отвязал при включённой связи: горутина связи ещё не
	// записала это (Link.Unpair), окно его уже не показывает, команды с него не применяются.
	unpairing string
	lost      bool   // сервер не узнал компьютер, телефон отвязан: причина в окне до новой привязки
	code      string // последний показанный код привязки: окно держит его, пока телефон не прислал pair2
	codeExp   int64
	wg        sync.WaitGroup // reapLink: ожидание горутин остановленных связей

	// Крючки тестов: задаются до запуска связи и дальше не меняются.
	beforeApplyLock func() // ApplyCommand до s.mu
	beforeStop      func() // stopLink под s.mu перед Link.Stop
	onChanged       func() // remoteChanged под s.mu (счёт вызовов в тестах)
}

// remoteHost — порт remote.Host службы. Каждый метод сам берёт s.mu.
type remoteHost struct{ s *Service }

var _ remote.Host = remoteHost{}

// loadRemote читает запись связи, если ещё не прочитана. false — база не ответила (R18): связь не
// запускается, окно получает отказ, следующая попытка — при следующей команде.
func (s *Service) loadRemote() bool {
	if s.rem.loaded {
		return true
	}
	v, ok, err := s.cfg.Store.GetSetting(settingRemote)
	if err != nil {
		s.logRate("remote-load", "связь с телефоном: настройки не прочитаны: %v", err)
		return false
	}
	var st remoteStored
	if ok && v != "" {
		if err := json.Unmarshal([]byte(v), &st); err != nil {
			// Запись испорчена: связь выключена, ключ и привязка забыты (телефон подключают заново).
			s.cfg.Logf("связь с телефоном: запись настроек не разобрана, связь выключена: %v", err)
			st = remoteStored{}
		}
	}
	s.rem.st, s.rem.loaded = st, true
	return true
}

// writeRemote пишет запись связи целиком и, если удалось, делает её текущей.
func (s *Service) writeRemote(st remoteStored) error {
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	if err := s.cfg.Store.SetSetting(settingRemote, string(raw)); err != nil {
		return err
	}
	s.rem.st = st
	return nil
}

func (s *Service) remoteURL() string {
	if u := strings.TrimSpace(s.rem.st.URL); u != "" {
		return u
	}
	return ipc.RemoteDefaultURL
}

// startRemote — при запуске службы: связь включена в настройках — запустить.
func (s *Service) startRemote() {
	if !s.loadRemote() || !s.rem.st.Enabled {
		return
	}
	s.startLink()
}

// startLink запускает новую связь по адресу из настроек (под s.mu, в сеть не ходит). Часы связи —
// настоящие (RealNow): часы ядра в тестовом режиме ускорены и стоят в октябре 2026.
func (s *Service) startLink() {
	u, err := remote.ValidateURL(s.remoteURL(), s.cfg.Test.Enabled)
	if err != nil {
		s.logRate("remote-url", "связь с телефоном: адрес сервера не подходит, связь не запущена")
		return
	}
	l := remote.NewLink(remote.Config{URL: u, Host: remoteHost{s}, Now: s.cfg.RealNow, ReportEvery: remoteReportEach})
	s.rem.link = l
	s.rem.code, s.rem.codeExp = "", 0
	l.Start()
}

// stopLink останавливает связь (под s.mu): Stop не ждёт горутины, их ждёт reapLink вне s.mu.
// Отвязка, которую связь не успела записать, записывается здесь.
func (s *Service) stopLink() {
	l := s.rem.link
	if l == nil {
		return
	}
	if s.rem.beforeStop != nil {
		s.rem.beforeStop()
	}
	l.Stop()
	s.rem.link = nil
	s.rem.code, s.rem.codeExp = "", 0
	s.rem.wg.Add(1)
	go s.reapLink(l)
	if id := s.rem.unpairing; id != "" {
		s.rem.unpairing = ""
		if p := s.rem.st.Phone; p != nil && p.ID == id {
			s.unpairLocal()
		}
	}
}

// reapLink ждёт горутины остановленной связи вне s.mu.
func (s *Service) reapLink(l *remote.Link) {
	defer s.rem.wg.Done()
	if !l.Wait(remoteReapWait) {
		s.cfg.Logf("связь с телефоном: горутины остановленной связи не закончились за %s", remoteReapWait)
	}
}

// waitRemote ждёт горутины всех остановленных связей не дольше d (вне s.mu).
func (s *Service) waitRemote(d time.Duration) bool {
	done := make(chan struct{})
	go func() { s.rem.wg.Wait(); close(done) }()
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-done:
		return true
	case <-t.C:
		return false
	}
}

// unpairLocal стирает телефон в записи и пишет журнал (связь выключена или остановлена).
func (s *Service) unpairLocal() {
	st := s.rem.st
	if st.Phone == nil {
		return
	}
	name := st.Phone.Name
	st.Phone, st.LastSeq = nil, 0
	if err := s.writeRemote(st); err != nil {
		s.logRate("remote-unpair", "связь с телефоном: отвязка не записана: %v", err)
		return
	}
	s.rem.lost = false
	s.journal.Write(0, evRemote, map[string]any{"action": remoteActUnpaired, "phone": name})
}

// remoteChanged — отчёт телефону вне очереди после изменения в окне (только если связь включена).
func (s *Service) remoteChanged() {
	if s.rem.onChanged != nil {
		s.rem.onChanged()
	}
	if s.rem.link != nil {
		s.rem.link.Changed()
	}
}

// remoteEventText — строка журнала события evRemote (eventText делает первую букву заглавной).
func remoteEventText(action, phone string) string {
	switch action {
	case remoteActOn:
		return "связь с телефоном включена"
	case remoteActOff:
		return "связь с телефоном выключена"
	case remoteActPaired:
		if phone == "" {
			return "телефон подключён"
		}
		return "телефон подключён: " + phone
	case remoteActUnpaired:
		return "телефон отвязан"
	case remoteActLost:
		return "телефон отвязан: сервер связи не узнал компьютер"
	}
	return "связь с телефоном"
}

// --- remote.Host ----------------------------------------------------------------------------

func (h remoteHost) LoadState() remote.State {
	s := h.s
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.rem.st.State
}

// SaveState пишет состояние связи целиком; поколение не текущее — ErrStale, ничего не записано.
func (h remoteHost) SaveState(gen int64, st remote.State) error {
	s := h.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.remoteGen(gen) {
		return remote.ErrStale
	}
	rec := s.rem.st
	rec.State = st
	return s.writeRemote(rec)
}

// remoteGen — gen это идущее поколение связи (под s.mu).
func (s *Service) remoteGen(gen int64) bool {
	return !s.stopping && s.rem.link != nil && gen != 0 && gen == s.rem.link.Gen()
}

// ApplyCommand — команда телефона под одной s.mu: поколение → seq → запись seq → доп. время тем же
// путём, что кнопки окна (changeExtra, источник «телефон»). Команда применяется не больше одного
// раза: seq записан раньше доп. времени, после перезапуска повтор отсекается.
func (h remoteHost) ApplyCommand(gen int64, g remote.ActGate, childID int64, delta int) (string, string, int64) {
	s, seq := h.s, g.Seq // ворота ждущих действий (протокол 1.7) — T3
	if s.rem.beforeApplyLock != nil {
		s.rem.beforeApplyLock()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if code, last := s.takeRemoteSeq(gen, seq); code != "" {
		return "", code, last
	}
	cs := s.children[childID]
	if cs == nil {
		return "", remote.ErrCodeNoChild, seq
	}
	if delta == 0 || delta > core.MaxExtraMin || delta < -core.MaxExtraMin {
		return "", remote.ErrCodeRange, seq
	}
	s.real = s.cfg.RealNow()
	rep, ok := s.changeExtra(cs, delta, extraFromPhone, s.real)
	if !ok {
		return "", remote.ErrCodeRange, seq
	}
	return rep.Message, "", seq
}

// takeRemoteSeq — общая часть команд телефона (разделы 5, 5б) под s.mu: поколение → привязка →
// seq больше последнего → запись LastSeq = seq до эффекта. code "" — номер записан, команду можно
// применять; иначе отказ и последний принятый номер.
func (s *Service) takeRemoteSeq(gen, seq int64) (string, int64) {
	st := s.rem.st
	if !s.remoteGen(gen) {
		return remote.ErrCodeStale, st.LastSeq
	}
	if st.Phone == nil || st.Phone.ID == s.rem.unpairing {
		return remote.ErrCodeNotPaired, st.LastSeq
	}
	if seq <= st.LastSeq {
		return remote.ErrCodeReplay, st.LastSeq
	}
	next := st
	next.LastSeq = seq
	if err := s.writeRemote(next); err != nil {
		// Номер не записан — команду не применяем: после перезапуска она прошла бы второй раз.
		s.logRate("remote-seq", "связь с телефоном: номер команды не записан, команда не применена: %v", err)
		return remote.ErrCodeStale, st.LastSeq
	}
	return "", seq
}

// RecordAct — итог ждущего действия, отклонённого связью до службы (протокол 1.7, раздел 5ж).
// Заглушка T2: итог не записывается, ответ — код проверки; журнал действий — T3.
func (h remoteHost) RecordAct(gen int64, g remote.ActGate, code string) (string, string, bool) {
	return "", code, true
}

// Acts — итоги ждущих действий для отчёта (протокол 1.7, раздел 6). Заглушка T2: пусто ([] — не
// null); журнал действий — T3.
func (h remoteHost) Acts() []remote.ActReport { return []remote.ActReport{} }

// ApplyNoForbidden — «снять запрет на сегодня» с телефона (протокол 5б) под одной s.mu: номер
// записан до эффекта (takeRemoteSeq), снятие — тем же путём, что кнопка окна (setNoForbidden,
// источник «телефон»). Уже снят или сегодня запретных часов нет — ok с сообщением, без журнала.
func (h remoteHost) ApplyNoForbidden(gen int64, g remote.ActGate, childID int64) (string, string, int64) {
	s, seq := h.s, g.Seq
	if s.rem.beforeApplyLock != nil {
		s.rem.beforeApplyLock()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if code, last := s.takeRemoteSeq(gen, seq); code != "" {
		return "", code, last
	}
	cs := s.children[childID]
	if cs == nil {
		return "", remote.ErrCodeNoChild, seq
	}
	s.real = s.cfg.RealNow()
	switch f, _ := s.forbidToday(cs); f {
	case remote.ForbidCleared:
		return textRemoteForbidAlready, "", seq
	case remote.ForbidNone:
		return textRemoteForbidNone, "", seq
	}
	s.setNoForbidden(cs, true, extraFromPhone)
	return textRemoteForbidLifted, "", seq
}

// Ответы телефону на «снять запрет на сегодня» (протокол 5б).
const (
	textRemoteForbidLifted  = "Запрет на сегодня снят"
	textRemoteForbidAlready = "Запрет на сегодня уже снят"
	textRemoteForbidNone    = "Сегодня запретных часов нет"
)

// forbidToday — запретные часы ребёнка сегодня для отчёта телефону и команды «снять запрет»
// (протокол, разделы 5б, 6): одна истина с карточкой «Сегодня» и окном ребёнка — forbidSpan (B-79).
// Строки ipc.ForbidState* — те же, что remote.Forbid*; until — конец идущего интервала при
// ForbidActive.
func (s *Service) forbidToday(cs *childState) (string, time.Time) {
	fi := s.forbidSpan(cs)
	if fi.state == ipc.ForbidStateActive {
		return remote.ForbidActive, fi.to
	}
	return fi.state, time.Time{}
}

// Children — отчёт телефону: «осталось», копилка, игры и видео (GamesUsedS, VideoUsedS) и «за
// компьютером» той же карточкой, что окно родителя (cardOf, dayGamesVideo); withToday — со
// «Статистикой за сегодня» (todayReport, только отчёт pc/report).
func (h remoteHost) Children(withToday bool) []remote.ChildReport {
	s := h.s
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []remote.ChildReport{}
	for _, id := range s.childOrder() {
		cs := s.children[id]
		c := s.cardOf(cs)
		left := int64(c.Status.RemainingS)
		if c.Status.Unlimited {
			left = -1 // без лимита сегодня (протокол, раздел 6)
		}
		rep := remote.ChildReport{
			ID: c.ChildID, Name: c.Name, UsedSec: int64(c.Status.UsedS), LeftSec: left,
			ExtraMin: c.ExtraMin, Blocked: c.Status.Lock != "" && c.Status.Lock != ipc.LockNone,
			BankMin: c.BonusBalance, GamesSec: int64(c.GamesUsedS), GamesLimSec: limitSec(c.Status.GamesLimitS, c.Status.GamesUnlimited),
			VideoSec: int64(c.VideoUsedS), VideoLimSec: limitSec(c.Status.VideoLimitS, c.Status.VideoUnlimited),
			// Остаток игр и видео — те же поля карточки окна (D-121, REVIEW.md п. 1).
			GamesLeftSec: c.GamesLeftS, VideoLeftSec: c.VideoLeftS,
		}
		// Перерыв — по решению карточки (П1-12): «идёт», только когда экран ребёнка — перерыв
		// (LockRest, тот же источник, что экран стража); запрет поверх перерыва — «нет».
		rep.Rest = remote.RestNone
		if c.Status.Lock == ipc.LockRest && c.Status.RestUntilMs > 0 {
			rep.Rest, rep.RestUntilMs = remote.RestActive, c.Status.RestUntilMs
		}
		var until time.Time
		rep.Forbid, until = s.forbidToday(s.children[id])
		if rep.Forbid == remote.ForbidActive {
			rep.ForbidUntilMs = until.UnixMilli()
		}
		if withToday {
			rep.Today = s.todayReport(s.children[id], left)
		}
		out = append(out, rep)
	}
	return out
}

// limitSec — лимит игр или видео дня для отчёта: −1 — отдельного лимита нет (раздел 6).
func limitSec(limitS int, unlimited bool) int64 {
	if unlimited {
		return -1
	}
	return int64(limitS)
}

// todayReport — «Статистика за сегодня» для телефона (FR-43): «Итоги» за сегодня тем же кодом, что
// окно родителя (fillTotals), left — «осталось» строки ребёнка. Программы и сайты — строки вкладок
// окна без «Остального времени» (скрытых и запрещённых там уже нет), с категорией вкладки (на
// телефоне «Во что играл»). Урезание по размеру — remote (fitReport). Под s.mu.
func (s *Service) todayReport(cs *childState, left int64) *remote.TodayReport {
	var it ipc.MyTodayReply
	s.fillTotals(cs, ipc.PeriodToday, &it)
	t := &remote.TodayReport{
		UsedSec: int64(it.UsedS), LeftSec: left, GamesSec: int64(it.GamesS), StudySec: int64(it.StudyS), VideoSec: int64(it.VideoS),
		Programs: []remote.TimeItem{}, Sites: []remote.TimeItem{}, Violations: len(it.Violations),
	}
	t.FirstMs, t.NowAt, t.SinceMs = s.presenceToday(cs)
	for _, v := range it.Violations {
		if v.Kind == core.EvBypass {
			t.Bypass++
		}
	}
	t.Programs, t.Sites = todayItems(it.Programs)
	return t
}

// todayItems — строки вкладок «Итогов» в два списка отчёта: программы и сайты с категорией вкладки,
// по убыванию времени; «Остальное время» (без пути) не идёт.
func todayItems(rows []ipc.ProgramTime) (progs, sites []remote.TimeItem) {
	progs, sites = []remote.TimeItem{}, []remote.TimeItem{}
	for _, r := range rows {
		if r.Path == "" || r.Seconds <= 0 {
			continue
		}
		it := remote.TimeItem{Name: r.Name, Cat: todayCat(r.Category), Sec: int64(r.Seconds)}
		if r.Kind == usageKindSite {
			sites = append(sites, it)
		} else {
			progs = append(progs, it)
		}
	}
	for _, l := range [][]remote.TimeItem{progs, sites} {
		sort.SliceStable(l, func(i, j int) bool {
			if l[i].Sec != l[j].Sec {
				return l[i].Sec > l[j].Sec
			}
			return l[i].Name < l[j].Name
		})
	}
	return progs, sites
}

// todayCat — категория вкладки «Итогов» для телефона (remote.Item*).
func todayCat(cat string) string {
	switch cat {
	case programs.CatGames:
		return remote.ItemGame
	case programs.CatStudy:
		return remote.ItemStudy
	case usageCatVideo:
		return remote.ItemVideo
	}
	return remote.ItemOther
}

// Event — запись журнала родителя без ребёнка: телефон подключён, отвязан, потерян.
func (h remoteHost) Event(kind, detail string) {
	s := h.s
	s.mu.Lock()
	defer s.mu.Unlock()
	switch kind {
	case remote.EventPaired:
		s.rem.lost, s.rem.unpairing = false, ""
	case remote.EventUnpaired:
		s.rem.unpairing = ""
	case remote.EventLost:
		s.rem.lost, s.rem.unpairing = true, ""
	default:
		return
	}
	s.journal.Write(0, evRemote, map[string]any{"action": kind, "phone": detail})
}

// Logf — журнал работы службы без второго ограничителя: повторы связь ограничивает сама (строка о
// связи — при смене состояния, та же ошибка — не чаще раза в час, PL-53).
func (h remoteHost) Logf(format string, args ...any) {
	s := h.s
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg.Logf(format, args...)
}

// --- команды окна ---------------------------------------------------------------------------

func (s *Service) hGetRemote(c *callCtx) ipc.Reply {
	if !s.loadRemote() {
		return ipc.Fail(textRemoteNoState)
	}
	return ipc.OK(s.remoteView())
}

// hSetRemote — выключатель «Связь с телефоном» и «Адрес сервера»: пустой адрес — адрес по
// умолчанию; включение, выключение и смена адреса — старая связь остановлена, новая запущена.
func (s *Service) hSetRemote(c *callCtx) ipc.Reply {
	var req ipc.SetRemoteRequest
	if c.msg.Into(&req) != nil {
		return bad()
	}
	raw := strings.TrimSpace(req.URL)
	if raw == "" {
		raw = ipc.RemoteDefaultURL
	}
	u, err := remote.ValidateURL(raw, s.cfg.Test.Enabled)
	if err != nil {
		return ipc.FailField(textRemoteURL, ipc.FieldURL)
	}
	if !s.loadRemote() {
		return ipc.Fail(textRemoteNoState)
	}
	url := u.String()
	was, oldURL := s.rem.st.Enabled, s.remoteURL()
	st := s.rem.st
	st.Enabled, st.URL = req.Enabled, url
	if err := s.writeRemote(st); err != nil {
		s.logRate("remote-save", "связь с телефоном: настройки не записаны: %v", err)
		return ipc.Fail(textSaveFailed)
	}
	switch {
	case !req.Enabled:
		s.stopLink()
		s.rem.lost = false
	case s.rem.link == nil || url != oldURL:
		s.stopLink()
		s.startLink()
	}
	if was != req.Enabled {
		act := remoteActOff
		if req.Enabled {
			act = remoteActOn
		}
		s.journal.Write(0, evRemote, map[string]any{"action": act})
	}
	return ipc.OK(s.remoteView())
}

func (s *Service) hRemotePairStart(c *callCtx) ipc.Reply {
	if !s.loadRemote() {
		return ipc.Fail(textRemoteNoState)
	}
	if s.rem.link == nil {
		return ipc.Fail(textRemoteOff)
	}
	s.rem.code, s.rem.codeExp = "", 0
	s.rem.link.StartPairing()
	return ipc.OK(s.remoteView())
}

func (s *Service) hRemotePairCancel(c *callCtx) ipc.Reply {
	if !s.loadRemote() {
		return ipc.Fail(textRemoteNoState)
	}
	if s.rem.link != nil {
		s.rem.link.CancelPairing()
	}
	return ipc.OK(s.remoteView())
}

func (s *Service) hRemotePairConfirm(c *callCtx) ipc.Reply {
	var req ipc.RemotePairConfirmRequest
	if c.msg.Into(&req) != nil {
		return bad()
	}
	if !s.loadRemote() {
		return ipc.Fail(textRemoteNoState)
	}
	if s.rem.link != nil {
		s.rem.link.ConfirmPairing(req.Match)
	}
	return ipc.OK(s.remoteView())
}

// hRemoteUnpair — «Отвязать»: связь включена — Link.Unpair (запись, журнал и гашение токена
// телефона на сервере делает горутина связи; окно телефон уже не показывает); выключена — служба
// стирает телефон сама.
func (s *Service) hRemoteUnpair(c *callCtx) ipc.Reply {
	if !s.loadRemote() {
		return ipc.Fail(textRemoteNoState)
	}
	p := s.rem.st.Phone
	switch {
	case p == nil:
	case s.rem.link != nil:
		s.rem.unpairing = p.ID
		s.rem.link.Unpair(p.ID)
	default:
		s.unpairLocal()
	}
	return ipc.OK(s.remoteView())
}

// remoteView — состояние блока «Телефон» для окна (под s.mu).
func (s *Service) remoteView() ipc.RemoteView {
	st := s.rem.st
	v := ipc.RemoteView{Enabled: st.Enabled, URL: s.remoteURL(), State: ipc.RemoteStateOff, Pair: ipc.RemotePair{Stage: ipc.PairIdle}}
	if p := st.Phone; p != nil && p.ID != s.rem.unpairing {
		v.Phone = &ipc.RemotePhone{Name: p.Name, PairedAtMs: p.PairedAtMs}
	}
	if !st.Enabled {
		return v
	}
	l := s.rem.link
	if l == nil { // включена, но адрес не подошёл (запись старой версии или испорчена)
		v.State, v.Error = ipc.RemoteStateOffline, ipc.RemoteErrBadAddress
		return v
	}
	ls := l.Status()
	v.LastOKMs = ls.LastOKMs
	switch {
	case ls.Online:
		v.State = ipc.RemoteStateOnline
	case ls.LastErr == "":
		v.State = ipc.RemoteStateConnecting
	default:
		v.State = ipc.RemoteStateOffline
		v.Error = remoteErrOf(ls.LastErr)
	}
	if v.Error == "" && s.rem.lost {
		v.Error = ipc.RemoteErrLost
	}
	v.Pair = s.pairView(l.PairInfo())
	return v
}

// remoteErrOf — код ошибки связи для окна.
func remoteErrOf(code string) string {
	switch code {
	case remote.StatusBadAddress, remote.StatusBadAnswer:
		return ipc.RemoteErrBadAddress
	case remote.StatusUnauthorized:
		return ipc.RemoteErrLost
	}
	return ipc.RemoteErrNoServer
}

// pairView переводит этапы привязки internal/remote в этапы окна: код запрашивается — starting;
// код показан и телефон прислал pair1 — code (окно держит код, пока не пришёл pair2); сверка —
// compare; «Совпадает» записан — idle (телефон в Phone); отменено — failed с причиной окна.
func (s *Service) pairView(p remote.PairInfo) ipc.RemotePair {
	out := ipc.RemotePair{Stage: ipc.PairIdle}
	switch p.Stage {
	case remote.StageCode:
		if p.Code == "" {
			out.Stage = ipc.PairStarting
			break
		}
		s.rem.code, s.rem.codeExp = p.Code, p.ExpiresMs
		out.Stage, out.Code, out.ExpiresMs = ipc.PairCode, p.Code, p.ExpiresMs
	case remote.StageWaitNonce:
		if s.rem.code == "" {
			out.Stage = ipc.PairStarting
			break
		}
		out.Stage, out.Code, out.ExpiresMs = ipc.PairCode, s.rem.code, s.rem.codeExp
	case remote.StageCompare:
		out.Stage, out.SAS, out.PhoneName, out.ExpiresMs = ipc.PairCompare, p.SAS, p.PhoneName, p.ExpiresMs
	case remote.StageFailed:
		out.Stage, out.Error = ipc.PairFailed, pairErrOf(p.Error)
		if p.Error == remote.PairErrStopped {
			out = ipc.RemotePair{Stage: ipc.PairIdle}
		}
	}
	if out.Stage != ipc.PairCode {
		s.rem.code, s.rem.codeExp = "", 0
	}
	return out
}

func pairErrOf(code string) string {
	switch code {
	case remote.PairErrExpired:
		return ipc.PairErrExpired
	case remote.PairErrMismatch:
		return ipc.PairErrMismatch
	case remote.PairErrNoServer:
		return ipc.PairErrNoServer
	case remote.PairErrNoCode:
		return ipc.PairErrNoCode
	}
	return ipc.PairErrAborted
}
