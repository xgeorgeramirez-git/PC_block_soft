package service

import (
	"encoding/json"
	"sort"
	"time"

	"pcblock/internal/remote"
)

// Действия телефона ждут компьютер (FR-49, D-126, протокол связи 1.7, раздел 5ж). Ворота takeRemote —
// общий вход всех Apply* (remote.Host): действие без exp сверяет и записывает seq, как раньше;
// действие с exp (ждало компьютер) seq не трогает, а записывается по id в журнал действий
// settingActs (одна запись JSON, PL-55, как remote.notes) — до эффекта «взято», после — итог, под
// той же s.mu. Повтор id отвечает прежним итогом и второй раз не выполняется (Review Focus 1).

const (
	settingActs = "remote.acts" // одна запись JSON: []actRec
	// actKeep — сколько итог хранится и после exp (не меньше суток, раздел 5ж) и сколько он виден в
	// отчёте.
	actKeep = 24 * time.Hour
	// actStoreMax — предел записей: вытесняются только записи с прошедшим сроком хранения, сверх
	// предела новое действие — stale без записи (сервер выдаст снова, П3в).
	actStoreMax = 1000
	// actBusy — «взято» без итога моложе этого — действие, возможно, ещё идёт (решение о программе
	// читает файл вне s.mu): в отчёт не идёт; старше — компьютер выключился посреди него (unknown).
	actBusy  = 2 * time.Minute
	actTaken = "taken" // состояние записи до итога; в отчёте — remote.ActUnknown
)

// actRec — итог ждущего действия по id. Codes, Field, ForbidIdx — для повтора ответа тем же, что
// первый (новые коды promoGen, поле ошибки rulesSet).
type actRec struct {
	ID        string   `json:"id"`
	Child     int64    `json:"child"`
	Op        string   `json:"op"`
	State     string   `json:"state"` // actTaken | remote.ActDone | remote.ActFailed
	Message   string   `json:"message,omitempty"`
	Error     string   `json:"error,omitempty"`
	AtMs      int64    `json:"atMs"`  // «взято», затем итог (настоящие часы службы)
	ExpMs     int64    `json:"expMs"` // exp действия
	Codes     []string `json:"codes,omitempty"`
	Field     string   `json:"field,omitempty"`
	ForbidIdx *int     `json:"forbidIdx,omitempty"`
}

// keepUntil — до какого момента запись нужна: до exp (её id отсекает повтор от сервера) и не
// меньше суток с итога (отчёт).
func (r *actRec) keepUntil() int64 { return max(r.ExpMs, r.AtMs+actKeep.Milliseconds()) }

// outcome — код ответа на повтор: "" — выполнено, код отказа, unknown — итог не сохранён.
func (r *actRec) outcome() string {
	switch r.State {
	case remote.ActDone:
		return ""
	case remote.ActFailed:
		return r.Error
	}
	return remote.ErrCodeUnknown
}

// actsState — журнал действий в памяти (под s.mu).
type actsState struct {
	loaded bool
	list   []*actRec // по порядку приёма
}

// loadActs читает журнал, если ещё не прочитан. База не ответила — false: ждущее действие не
// выполняется (stale, PL-93), попытка — при следующей выдаче. Испорченная запись — пустой журнал со
// строкой в журнал работы (как очередь сообщений).
func (s *Service) loadActs() bool {
	if s.rem.acts.loaded {
		return true
	}
	v, ok, err := s.cfg.Store.GetSetting(settingActs)
	if err != nil {
		s.logRate("acts-load", "связь с телефоном: журнал действий не прочитан: %v", err)
		return false
	}
	var list []*actRec
	if ok && v != "" {
		if err := json.Unmarshal([]byte(v), &list); err != nil {
			s.cfg.Logf("связь с телефоном: журнал действий не разобран, начат заново: %v", err)
			list = nil
		}
	}
	s.rem.acts.list, s.rem.acts.loaded = list, true
	return true
}

// writeActs пишет журнал list целиком и, если удалось, делает его текущим.
func (s *Service) writeActs(list []*actRec) error {
	raw, err := json.Marshal(list)
	if err == nil {
		err = s.cfg.Store.SetSetting(settingActs, string(raw))
	}
	if err != nil {
		return err
	}
	s.rem.acts.list = list
	return nil
}

func (s *Service) findAct(id string) *actRec {
	for _, r := range s.rem.acts.list {
		if r.ID == id {
			return r
		}
	}
	return nil
}

// addAct записывает новую запись rec (журнал прочитан): записи с прошедшим сроком хранения
// вытесняются; сверх actStoreMax или сбой записи — false, ничего не записано.
func (s *Service) addAct(rec *actRec, now time.Time) bool {
	ms := now.UnixMilli()
	list := make([]*actRec, 0, len(s.rem.acts.list)+1)
	for _, r := range s.rem.acts.list {
		if r.keepUntil() > ms {
			list = append(list, r)
		}
	}
	if len(list) >= actStoreMax {
		s.logRate("acts-full", "связь с телефоном: журнал действий полон, действие ждёт повтора")
		return false
	}
	if err := s.writeActs(append(list, rec)); err != nil {
		s.logRate("acts-save", "связь с телефоном: действие не записано, не выполнено: %v", err)
		return false
	}
	return true
}

// saveActs пишет журнал после смены итога. Сбой — строка в журнал работы: в памяти итог верный,
// после перезапуска запись останется «взято» (повтор — unknown, второй раз не выполнится).
func (s *Service) saveActs() {
	if err := s.writeActs(s.rem.acts.list); err != nil {
		s.logRate("acts-save", "связь с телефоном: итог действия не записан: %v", err)
	}
}

// remoteGate — итог ворот действия телефона (под s.mu). stop — дальше не идти: отказ ворот (code)
// или повтор id (prior; msg и code — прежний итог). Иначе действие можно применять; held — запись
// rec «взято» уже в журнале, итог — endAct. seq — lastSeq ответа.
type remoteGate struct {
	seq   int64
	stop  bool
	msg   string
	code  string
	prior *actRec
	rec   *actRec
}

func (gt *remoteGate) held() bool { return gt.rec != nil }

// takeRemote — ворота команд телефона (разделы 5…5ж) под s.mu: поколение → привязка; без exp —
// seq больше последнего и записан до эффекта (сбой записи — stale); с exp — журнал действий
// прочитан (иначе stale) → повтор id (прежний итог) → срок (часы компьютера позже exp — записан
// отказ expired) → запись «взято» до эффекта (полный журнал, сбой записи — stale без записи).
func (s *Service) takeRemote(gen int64, g remote.ActGate) *remoteGate {
	st := s.rem.st
	gt := &remoteGate{seq: st.LastSeq}
	fail := func(code string) *remoteGate {
		gt.stop, gt.code = true, code
		return gt
	}
	if !s.remoteGen(gen) {
		return fail(remote.ErrCodeStale)
	}
	if st.Phone == nil || st.Phone.ID == s.rem.unpairing {
		return fail(remote.ErrCodeNotPaired)
	}
	if !g.Held() {
		if g.Seq <= st.LastSeq {
			return fail(remote.ErrCodeReplay)
		}
		next := st
		next.LastSeq = g.Seq
		if err := s.writeRemote(next); err != nil {
			// Номер не записан — команду не применяем: после перезапуска она прошла бы второй раз.
			s.logRate("remote-seq", "связь с телефоном: номер команды не записан, команда не применена: %v", err)
			return fail(remote.ErrCodeStale)
		}
		gt.seq = g.Seq
		return gt
	}
	if !s.loadActs() {
		return fail(remote.ErrCodeStale)
	}
	if r := s.findAct(g.ID); r != nil {
		gt.prior, gt.msg = r, r.Message
		code := r.outcome()
		if code == remote.ErrCodeStale {
			code = remote.ErrCodeStaleFinal // прежний stale по ts — окончательный: связь ответит
		}
		return fail(code)
	}
	real := s.cfg.RealNow()
	rec := &actRec{ID: g.ID, Child: g.Child, Op: g.Op, State: actTaken, AtMs: real.UnixMilli(), ExpMs: g.Exp}
	if real.UnixMilli() > g.Exp {
		rec.State, rec.Error = remote.ActFailed, remote.ErrCodeExpired
		if !s.addAct(rec, real) {
			return fail(remote.ErrCodeStale)
		}
		return fail(remote.ErrCodeExpired)
	}
	if !s.addAct(rec, real) {
		return fail(remote.ErrCodeStale)
	}
	gt.rec = rec
	return gt
}

// endAct — итог действия после ворот (под той же s.mu): без exp — msg и code как есть. С exp — итог
// записан по id: "" — выполнено, код отказа — не выполнено; stale (сбой хранилища после «взято»:
// действие могло пройти наполовину) — запись остаётся «взято», ответ unknown (повтор не выполнит
// его второй раз). Возвращает msg и code ответа.
func (s *Service) endAct(gt *remoteGate, msg, code string) (string, string) {
	rec := gt.rec
	if rec == nil {
		return msg, code
	}
	if code == remote.ErrCodeStale {
		s.cfg.Logf("связь с телефоном: действие %s прервано сбоем хранилища, итог неизвестен", rec.ID)
		return "", remote.ErrCodeUnknown
	}
	rec.State, rec.Message, rec.Error = remote.ActDone, msg, ""
	if code != "" {
		rec.State, rec.Error = remote.ActFailed, code
	}
	rec.AtMs = s.cfg.RealNow().UnixMilli()
	s.saveActs()
	return msg, code
}

// releaseAct — сбой чтения до эффекта (ничего не изменено): запись «взято» снимается, ответ stale —
// сервер выдаст действие снова, и оно выполнится. Снять не удалось — итог неизвестен (unknown).
func (s *Service) releaseAct(gt *remoteGate) string {
	rec := gt.rec
	if rec == nil {
		return remote.ErrCodeStale
	}
	list := make([]*actRec, 0, len(s.rem.acts.list))
	for _, r := range s.rem.acts.list {
		if r != rec {
			list = append(list, r)
		}
	}
	if err := s.writeActs(list); err != nil {
		s.logRate("acts-save", "связь с телефоном: запись действия не снята: %v", err)
		return remote.ErrCodeUnknown
	}
	return remote.ErrCodeStale
}

// RecordAct — итог ждущего действия, отклонённого связью до службы после верной подписи (range,
// stale по ts; раздел 5ж, П3а). Повтор id — прежний итог; отказ записан по id и окончателен (stale
// по ts тоже: иначе сервер выдавал бы действие до exp). Чужое поколение, журнал не прочитан или
// полон, сбой записи — final false: ничего не записано, сервер выдаст снова.
func (h remoteHost) RecordAct(gen int64, g remote.ActGate, code string) (string, string, bool) {
	s := h.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.remoteGen(gen) || !g.Held() || !s.loadActs() {
		return "", code, false
	}
	if r := s.findAct(g.ID); r != nil {
		return r.Message, r.outcome(), true
	}
	real := s.cfg.RealNow()
	rec := &actRec{ID: g.ID, Child: g.Child, Op: g.Op, State: remote.ActFailed, Error: code, AtMs: real.UnixMilli(), ExpMs: g.Exp}
	if !s.addAct(rec, real) {
		return "", code, false
	}
	return "", code, true
}

// Acts — итоги ждущих действий для отчёта (раздел 6): не старше суток, новые первыми, не больше
// remote.MaxActs; «взято» без итога старше actBusy — unknown. Журнал не прочитан — [] (строка в
// журнал работы уже есть).
func (h remoteHost) Acts() []remote.ActReport {
	s := h.s
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []remote.ActReport{}
	if !s.loadActs() {
		return out
	}
	now := s.cfg.RealNow().UnixMilli()
	from := now - actKeep.Milliseconds()
	for i := len(s.rem.acts.list) - 1; i >= 0; i-- { // с конца: при равном времени позже принятые первыми
		r := s.rem.acts.list[i]
		if r.AtMs < from {
			continue
		}
		a := remote.ActReport{ID: r.ID, Child: r.Child, Op: r.Op, State: r.State, Message: r.Message, Error: r.Error, AtMs: r.AtMs}
		if r.State == actTaken {
			if now-r.AtMs < actBusy.Milliseconds() {
				continue
			}
			a.State, a.Message, a.Error = remote.ActUnknown, "", ""
		}
		out = append(out, a)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].AtMs > out[j].AtMs })
	return out[:min(len(out), remote.MaxActs)]
}
