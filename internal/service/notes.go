package service

import (
	"encoding/json"
	"strings"
	"time"

	"pcblock/internal/ipc"
	"pcblock/internal/remote"
)

// Сообщение ребёнку с телефона (FR-41, D-97, протокол связи, раздел 5а). Связь (internal/remote)
// проверяет подпись и отдаёт сообщение в ApplyNote; дальше служба держит очередь по ребёнку: показ —
// стражу сеанса ребёнка на экране командой явного вида ipc.GuardCmdNote, «показано» и «Понял» —
// событиями стража. Очередь — в памяти и одной записью settingNotes (PL-55): переживает перезапуск.

const (
	settingNotes = "remote.notes" // одна запись JSON: []noteRec
	// noteWait — сколько сообщение ждёт ребёнка на экране; потом гаснет (expired).
	noteWait = 10 * time.Minute
	// noteKeep — сколько сообщения в последнем состоянии остаются в отчёте телефону.
	noteKeep = 24 * time.Hour
	// noteReportMax — сколько последних сообщений уходит в отчёт.
	noteReportMax = 10
	// noteStoreMax — сколько сообщений хранится всего (очередь и последние). Записи сообщений с exp
	// до их срока не урезаются (их id отсекают повтор от сервера связи, П1-5) — до noteHardMax.
	noteStoreMax = 30
	// noteHardMax — предел записей и с живым exp: дальше уходят самые старые (запись не растёт без
	// предела, если телефон шлёт без остановки).
	noteHardMax = 100
	// noteResend — ждущее сообщение отдаётся стражу снова, если он не сказал «показано» (страж мог
	// перезапуститься; одинаковое он не показывает дважды по id).
	noteResend = 5 * time.Second
)

// noteRec — сообщение в очереди службы. Текст хранится, пока сообщение ждёт показа и пока оно на
// экране (shown): перезапущенный страж получит его снова; «Понял», конец показа и срок ожидания текст
// стирают.
type noteRec struct {
	ID       string `json:"id"`
	Child    int64  `json:"child"`
	Text     string `json:"text,omitempty"`
	ShowSec  int    `json:"showSec"`
	Sticker  string `json:"sticker,omitempty"` // номер стикера из 3 цифр, "" — без стикера (как прислал телефон)
	Sound    *int   `json:"sound,omitempty"`   // 0 — без звука, 1…99; nil — запись 0.8.2, звук 1
	State    string `json:"state"`             // remote.Note*
	QueuedMs int64  `json:"queuedMs"`          // приём (настоящие часы службы)
	AtMs     int64  `json:"atMs"`              // последняя смена состояния
	// ExpMs — срок сообщения 1.6 (D-120, UTC мс): ждёт ребёнка до него; 0 — сообщение 1.5 (noteWait).
	ExpMs int64 `json:"expMs,omitempty"`
	// Late — сообщение пришло после exp и не принято (R-3): повтор того же id отвечает expired.
	Late bool `json:"late,omitempty"`

	sentTo uint32    // сеанс, стражу которого сообщение отдано последним (в памяти)
	sentAt time.Time // когда
}

// waitUntil — до какого момента queued-сообщение ждёт ребёнка: exp у сообщения 1.6, иначе noteWait
// с приёма (1.5).
func (r *noteRec) waitUntil() time.Time {
	if r.ExpMs > 0 {
		return time.UnixMilli(r.ExpMs)
	}
	return time.UnixMilli(r.QueuedMs).Add(noteWait)
}

// keepUntil — до какого момента запись остаётся в списке и в отчёте (раздел 5а): сутки с последней
// смены состояния и не раньше exp (id нужен для защиты от повтора).
func (r *noteRec) keepUntil() int64 {
	return max(r.ExpMs, max(r.QueuedMs, r.AtMs)+noteKeep.Milliseconds())
}

// sound — номер звука для стража: запись 0.8.2 без поля — 1 (протокол 5а: нет поля — звук 1).
func (r *noteRec) sound() int {
	if r.Sound == nil {
		return 1
	}
	return *r.Sound
}

// notesState — очередь сообщений (под s.mu).
type notesState struct {
	loaded bool
	list   []*noteRec // по порядку приёма
}

// loadNotes читает очередь, если ещё не прочитана; база не ответила — false, попытка позже.
// Испорченная запись — очередь пустая (сообщения забыты, телефон увидит их без отметок).
func (s *Service) loadNotes() bool {
	if s.notes.loaded {
		return true
	}
	v, ok, err := s.cfg.Store.GetSetting(settingNotes)
	if err != nil {
		s.logRate("notes-load", "сообщения с телефона: очередь не прочитана: %v", err)
		return false
	}
	var list []*noteRec
	if ok && v != "" {
		if err := json.Unmarshal([]byte(v), &list); err != nil {
			s.cfg.Logf("сообщения с телефона: запись очереди не разобрана, очередь пустая: %v", err)
			list = nil
		}
	}
	s.notes.list, s.notes.loaded = list, true
	return true
}

// saveNotes пишет очередь целиком. Сбой — строка в журнал работы: очередь в памяти остаётся верной,
// после перезапуска службы теряется только последнее изменение.
func (s *Service) saveNotes() {
	raw, err := json.Marshal(s.notes.list)
	if err == nil {
		err = s.cfg.Store.SetSetting(settingNotes, string(raw))
	}
	if err != nil {
		s.logRate("notes-save", "сообщения с телефона: очередь не записана: %v", err)
	}
}

// ApplyNote — сообщение телефона под одной s.mu (протокол, раздел 5а): поколение → привязка → seq →
// запись seq → ребёнок → очередь и журнал. Сообщение принимается не больше одного раза: seq записан
// раньше очереди, после перезапуска повтор отсекается; тот же id второй раз в очередь не встаёт.
// Сообщение с exp (1.6) — applyNoteExp: seq не сверяется и не записывается (R-2).
func (h remoteHost) ApplyNote(gen int64, n remote.Note) (string, int64) {
	s := h.s
	if s.rem.beforeApplyLock != nil {
		s.rem.beforeApplyLock()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.rem.st
	if !s.remoteGen(gen) {
		return remote.ErrCodeStale, st.LastSeq
	}
	if st.Phone == nil || st.Phone.ID == s.rem.unpairing {
		return remote.ErrCodeNotPaired, st.LastSeq
	}
	if n.Exp > 0 {
		return s.applyNoteExp(n), st.LastSeq
	}
	if n.Seq <= st.LastSeq {
		return remote.ErrCodeReplay, st.LastSeq
	}
	next := st
	next.LastSeq = n.Seq
	if err := s.writeRemote(next); err != nil {
		// Номер не записан — сообщение не берём: после перезапуска оно пришло бы второй раз.
		s.logRate("remote-seq", "связь с телефоном: номер сообщения не записан, сообщение не принято: %v", err)
		return remote.ErrCodeStale, st.LastSeq
	}
	cs := s.children[n.Child]
	if cs == nil {
		return remote.ErrCodeNoChild, n.Seq
	}
	if !s.loadNotes() {
		return remote.ErrCodeStale, n.Seq
	}
	for _, r := range s.notes.list {
		if r.ID == n.ID {
			return "", n.Seq // телефон повторил то же сообщение новым номером: одно сообщение
		}
	}
	s.queueNote(cs, n)
	return "", n.Seq
}

// applyNoteExp — сообщение 1.6 с exp (раздел 5а, П1-19), под s.mu после поколения и привязки:
// ребёнок → повтор по id (прежний итог: записанное expired — снова expired, без журнала и показа) →
// exp наступил по настоящим часам — запись expired без текста и журнала (R-3; тем же правилом, что
// гасит ждущее, expireNotes) → очередь и журнал.
func (s *Service) applyNoteExp(n remote.Note) string {
	cs := s.children[n.Child]
	if cs == nil {
		return remote.ErrCodeNoChild
	}
	if !s.loadNotes() {
		return remote.ErrCodeStale
	}
	for _, r := range s.notes.list {
		if r.ID == n.ID {
			if r.Late {
				return remote.ErrCodeExpired
			}
			return ""
		}
	}
	real := s.cfg.RealNow()
	s.real = real
	if !real.Before(time.UnixMilli(n.Exp)) {
		ms := real.UnixMilli()
		s.notes.list = append(s.notes.list, &noteRec{ID: n.ID, Child: n.Child, Late: true,
			State: remote.NoteExpired, QueuedMs: ms, AtMs: ms, ExpMs: n.Exp})
		s.pruneNotes(real)
		s.saveNotes()
		s.vlogf("сообщение с телефона %s пришло после срока, не показано", n.ID)
		return remote.ErrCodeExpired
	}
	s.queueNote(cs, n)
	return ""
}

// queueNote ставит принятое сообщение в очередь показа, пишет очередь и журнал (под s.mu).
func (s *Service) queueNote(cs *childState, n remote.Note) {
	real := s.cfg.RealNow()
	s.real = real
	ms := real.UnixMilli()
	sound := n.Sound // всегда записан: nil в записи значит «запись 0.8.2» (звук 1)
	s.notes.list = append(s.notes.list, &noteRec{ID: n.ID, Child: n.Child, Text: n.Text, ShowSec: n.ShowSec,
		Sticker: n.Sticker, Sound: &sound, State: remote.NoteQueued, QueuedMs: ms, AtMs: ms, ExpMs: n.Exp})
	s.pruneNotes(real)
	s.saveNotes()
	s.journal.Write(cs.child.ID, evRemoteNote, map[string]any{"text": n.Text})
}

// Notes — отчёт телефону: последние noteReportMax сообщений, которые ждут (до exp) или сменили
// состояние не раньше суток назад, по порядку приёма (раздел 5а).
func (h remoteHost) Notes() []remote.NoteReport {
	s := h.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.loadNotes() {
		return nil
	}
	return s.noteReports(s.cfg.RealNow())
}

func (s *Service) noteReports(real time.Time) []remote.NoteReport {
	out := []remote.NoteReport{}
	for _, r := range s.notes.list {
		if real.UnixMilli() <= r.keepUntil() || r.State == remote.NoteQueued {
			out = append(out, remote.NoteReport{ID: r.ID, Child: r.Child, State: r.State, AtMs: r.AtMs})
		}
	}
	if len(out) > noteReportMax {
		out = out[len(out)-noteReportMax:]
	}
	return out
}

// pruneNotes убирает законченные сообщения, чей срок хранения прошёл (keepUntil), и лишние сверх
// noteStoreMax — самые старые из законченных без живого exp (П1-5: id сообщения до его exp отсекает
// повтор от сервера связи). Сверх noteHardMax уходят самые старые без разбора.
func (s *Service) pruneNotes(real time.Time) {
	now := real.UnixMilli()
	kept := s.notes.list[:0]
	for _, r := range s.notes.list {
		if r.State != remote.NoteQueued && now > r.keepUntil() {
			continue
		}
		kept = append(kept, r)
	}
	for len(kept) > noteStoreMax {
		i := 0
		for i < len(kept) && (kept[i].State == remote.NoteQueued || kept[i].ExpMs > now) {
			i++
		}
		if i == len(kept) {
			break
		}
		kept = append(kept[:i], kept[i+1:]...)
	}
	if n := len(kept) - noteHardMax; n > 0 {
		kept = append(kept[:0], kept[n:]...)
	}
	s.notes.list = kept
}

// noteChanged — состояние сообщения сменилось: запись очереди и отчёт телефону сразу (раздел 5а).
func (s *Service) noteChanged() {
	s.saveNotes()
	s.remoteChanged()
}

// expireNotes гасит сообщения, чей срок ожидания прошёл (Housekeep): exp у сообщения 1.6, noteWait с
// приёма у сообщения 1.5.
func (s *Service) expireNotes(real time.Time) {
	if !s.loadNotes() {
		return
	}
	changed := false
	for _, r := range s.notes.list {
		if r.State == remote.NoteQueued && !real.Before(r.waitUntil()) {
			r.State, r.AtMs, r.Text = remote.NoteExpired, real.UnixMilli(), ""
			changed = true
			s.vlogf("сообщение с телефона %s: срок ожидания прошёл, не показано, погашено", r.ID)
		}
	}
	if changed {
		s.pruneNotes(real)
		s.noteChanged()
	}
}

// deliverNotes — команды стражу сеанса session о ждущих сообщениях его ребёнка (под s.mu, в ответе
// GuardPoll). Только когда ребёнок на экране: сеанс не отключён и не заблокирован. Экран блокировки
// PC Block — не препятствие: плашка встаёт поверх (FR-41). Родительская сессия в сеансе — сообщение
// ждёт у стража (он прячет плашки, Ruling 19).
func (s *Service) deliverNotes(cs *childState, ss *sessState, session uint32, real time.Time) []ipc.GuardCommand {
	if ss == nil || ss.offScreen() || !s.loadNotes() {
		return nil
	}
	var out []ipc.GuardCommand
	for _, r := range s.notes.list {
		if r.Child != cs.child.ID {
			continue
		}
		var left time.Duration
		switch {
		case r.State == remote.NoteQueued:
			// Страж забывает сообщение через WaitS (П1-11): у сообщения с exp — до exp.
			left = r.waitUntil().Sub(real)
			if left <= 0 {
				continue // погасит expireNotes
			}
		case r.State == remote.NoteShown && r.Text != "":
			// На экране, «Понял» ещё не было: страж мог перезапуститься и плашку потерять. Живой страж
			// то же id второй раз не показывает; новый покажет снова.
			left = noteWait
		default:
			continue
		}
		if r.sentTo == session && real.Sub(r.sentAt) < noteResend && !real.Before(r.sentAt) {
			continue
		}
		r.sentTo, r.sentAt = session, real
		out = append(out, ipc.GuardCommand{Kind: ipc.GuardCmdNote, Note: &ipc.GuardNote{
			ID: r.ID, Text: r.Text, ShowS: r.ShowSec, WaitS: int(left / time.Second),
			Sticker: r.Sticker, Sound: r.sound(),
		}})
	}
	return out
}

// noteEvent — событие стража о сообщении: показано (shown) или «Понял»/время вышло (read). Чужое
// сообщение (другой ребёнок) и неизвестный id пропускаются. Показ после срока ожидания засчитывается:
// плашка на экране, это правда для телефона. Текст стирается на read: до него показанное отдаётся
// стражу снова (deliverNotes).
func (s *Service) noteEvent(cs *childState, ev ipc.GuardEvent, real time.Time) {
	if ev.NoteID == "" || !s.loadNotes() {
		return
	}
	for _, r := range s.notes.list {
		if r.ID != ev.NoteID || r.Child != cs.child.ID {
			continue
		}
		switch {
		case ev.Kind == ipc.GuardEvNoteShown && (r.State == remote.NoteQueued || r.State == remote.NoteExpired):
			r.State = remote.NoteShown
		case ev.Kind == ipc.GuardEvNoteDone && r.State != remote.NoteRead:
			r.State = remote.NoteRead
		default:
			return
		}
		r.AtMs = real.UnixMilli()
		if r.State == remote.NoteRead {
			r.Text = ""
		}
		s.noteChanged()
		return
	}
}

// noteJournalText — строка журнала «сообщение с телефона: «Иди ужинать»» (eventText добавит имя).
// Переводы строк — пробелами: журнал однострочный.
func noteJournalText(text string) string {
	return "сообщение с телефона: «" + strings.Join(strings.Fields(text), " ") + "»"
}
