package service

import (
	"fmt"
	"sort"

	"pcblock/internal/core"
	"pcblock/internal/ipc"
	"pcblock/internal/remote"
)

// Команды телефона протокола 1.5 (разделы 5в, 5г, 5д): копилка, промокоды и решения о программах.
// Каждая — под одной s.mu: поколение → ворота (takeRemote: seq или id ждущего действия записан до
// эффекта) → та же функция службы, что кнопка окна родителя (PL-83), с источником «телефон» → итог
// по id (endAct). Сбой записи после номера — stale (R-6): номер потрачен, повтор пойдёт со
// следующим; у ждущего — unknown (повтор не выполнит его второй раз).

// lockRemote — общий вход методов remoteHost с командами: крючок тестов до блокировки, затем s.mu.
func (h remoteHost) lockRemote() func() {
	s := h.s
	if s.rem.beforeApplyLock != nil {
		s.rem.beforeApplyLock()
	}
	s.mu.Lock()
	return s.mu.Unlock
}

// ApplyBank — «Положить в копилку» и «Обнулить копилку» с телефона (FR-44, протокол 5в): grantBonus и
// clearBonus окна с источником «телефон» (причина «С телефона», журнал «… с телефона»).
func (h remoteHost) ApplyBank(gen int64, g remote.ActGate, childID int64, op string, delta int) (string, string, int64) {
	s := h.s
	defer h.lockRemote()()
	gt := s.takeRemote(gen, g)
	if gt.stop {
		return gt.msg, gt.code, gt.seq
	}
	msg, code := s.applyBank(childID, op, delta)
	msg, code = s.endAct(gt, msg, code)
	return msg, code, gt.seq
}

func (s *Service) applyBank(childID int64, op string, delta int) (string, string) {
	cs := s.children[childID]
	if cs == nil {
		return "", remote.ErrCodeNoChild
	}
	s.real = s.cfg.RealNow()
	switch op {
	case remote.OpBankAdd:
		if !bonusMinutesValid(delta) {
			return "", remote.ErrCodeRange
		}
		bal, fail := s.grantBonus(cs, delta, "", extraFromPhone)
		if fail != "" {
			return "", remote.ErrCodeStale
		}
		return fmt.Sprintf("Положено %s. В копилке %s", minutesText(delta), core.FormatLimit(bal)), ""
	case remote.OpBankClear:
		was, _, fail := s.clearBonus(cs, extraFromPhone)
		if fail != "" {
			return "", remote.ErrCodeStale
		}
		if was == 0 {
			return "Копилка уже пуста", ""
		}
		return "Копилка обнулена", ""
	}
	return "", remote.ErrCodeRange
}

// ApplyPromo — промокоды с телефона (FR-45, протокол 5г): createPromo, generatePromos, deletePromo и
// promoLists окна с источником «телефон». Список — в ответе при ok и при promo_exists, not_found
// (и при повторе ждущего — текущий; новые коды promoGen — те же, что в первом ответе).
func (h remoteHost) ApplyPromo(gen int64, g remote.ActGate, c remote.Command) remote.PromoOutcome {
	s := h.s
	defer h.lockRemote()()
	gt := s.takeRemote(gen, g)
	if gt.stop {
		out := remote.PromoOutcome{Msg: gt.msg, Code: gt.code, LastSeq: gt.seq}
		if gt.prior != nil {
			out.Codes = gt.prior.Codes
			s.attachPromoList(&out, c.Op)
		}
		return out
	}
	out := s.applyPromo(c)
	out.LastSeq = gt.seq
	if gt.rec != nil {
		gt.rec.Codes = out.Codes
	}
	out.Msg, out.Code = s.endAct(gt, out.Msg, out.Code)
	if out.Code != "" && out.Code != remote.ErrCodePromoExists && out.Code != remote.ErrCodeNotFound {
		out.Codes = nil
		return out
	}
	return s.attachPromoList(&out, c.Op)
}

// attachPromoList — список промокодов в ответ (ok, promo_exists, not_found). Не прочитался: у
// promoList — stale; у действия — ответ без списка (действие выполнено; телефон оставит прежний
// список до следующего ответа).
func (s *Service) attachPromoList(out *remote.PromoOutcome, op string) remote.PromoOutcome {
	if out.Code != "" && out.Code != remote.ErrCodePromoExists && out.Code != remote.ErrCodeNotFound {
		return *out
	}
	active, used, err := s.promoLists()
	if err != nil {
		s.logRate("remote-promos", "связь с телефоном: список промокодов не прочитан: %v", err)
		if op == remote.OpPromoList {
			return remote.PromoOutcome{Code: remote.ErrCodeStale, LastSeq: out.LastSeq}
		}
		return *out
	}
	out.List = promoListOf(active, used)
	return *out
}

// applyPromo — действие промокодов после ворот (под s.mu): сообщение, код отказа и новые коды.
func (s *Service) applyPromo(c remote.Command) remote.PromoOutcome {
	s.real = s.cfg.RealNow()
	out := remote.PromoOutcome{}
	switch c.Op {
	case remote.OpPromoList:
	case remote.OpPromoCreate:
		p, field, fail, exists := s.createPromo(c.Code, c.Min, extraFromPhone)
		switch {
		case exists:
			out.Code = remote.ErrCodePromoExists
		case fail != "" && field != "":
			out.Code = remote.ErrCodeRange // CheckCommand проверил те же правила; сюда не доходит
		case fail != "":
			out.Code = remote.ErrCodeStale
		default:
			out.Msg = fmt.Sprintf("Промокод %s на %s готов", p.CodeDisplay, minutesText(p.Minutes))
		}
	case remote.OpPromoGen:
		created, field, fail, noCodes := s.generatePromos(c.Count, c.Len, c.Charset, c.Min, extraFromPhone)
		switch {
		case noCodes:
			return remote.PromoOutcome{Code: remote.ErrCodePromoGen}
		case fail == ipc.TextBadRequest || fail != "" && field != "":
			return remote.PromoOutcome{Code: remote.ErrCodeRange}
		case fail != "":
			return remote.PromoOutcome{Code: remote.ErrCodeStale}
		}
		out.Codes = make([]string, 0, len(created))
		for _, p := range created {
			out.Codes = append(out.Codes, p.CodeDisplay)
		}
		out.Msg = fmt.Sprintf("Готово: %s на %d мин", codesText(len(created)), c.Min)
	case remote.OpPromoDelete:
		p, notFound, fail := s.deletePromo(c.Code, extraFromPhone)
		switch {
		case notFound:
			out.Code = remote.ErrCodeNotFound
		case fail != "":
			return remote.PromoOutcome{Code: remote.ErrCodeStale}
		default:
			out.Msg = fmt.Sprintf("Промокод %s удалён", promoViewOf(p, "").CodeDisplay)
		}
	default:
		return remote.PromoOutcome{Code: remote.ErrCodeRange}
	}
	return out
}

// promoListOf — список промокодов для телефона (протокол 5г): коды заглавными, active по убыванию
// createdMs, used — usedMs (порядок хранилища; сортировка — на случай другого порядка), имя
// ребёнка на момент ответа («» — ребёнок удалён). Пустые списки — [].
func promoListOf(active, used []ipc.PromoView) *remote.PromoList {
	pl := &remote.PromoList{Active: []remote.PromoActive{}, Used: []remote.PromoUsed{}}
	for _, p := range active {
		pl.Active = append(pl.Active, remote.PromoActive{Code: p.CodeDisplay, Min: p.Minutes, CreatedMs: p.CreatedAtMs})
	}
	for _, p := range used {
		pl.Used = append(pl.Used, remote.PromoUsed{Code: p.CodeDisplay, Min: p.Minutes, UsedMs: p.UsedAtMs, Child: p.UsedByChild, ChildName: p.UsedByName})
	}
	sort.SliceStable(pl.Active, func(i, j int) bool { return pl.Active[i].CreatedMs > pl.Active[j].CreatedMs })
	sort.SliceStable(pl.Used, func(i, j int) bool { return pl.Used[i].UsedMs > pl.Used[j].UsedMs })
	return pl
}

// ApplyDecide — решение о незнакомой программе с телефона (FR-47, протокол 5д): ждущая с тем же
// ключом PendingKey(путь) решается decideProgram окна с источником «телефон» (запись, журнал,
// плашки детям, отчёт). Нет такой ждущей — not_found («Решение уже принято»).
func (h remoteHost) ApplyDecide(gen int64, g remote.ActGate, key, cat string) (string, string, int64) {
	s := h.s
	defer h.lockRemote()()
	gt := s.takeRemote(gen, g)
	if gt.stop {
		return gt.msg, gt.code, gt.seq
	}
	if !parentCategories[cat] {
		msg, code := s.endAct(gt, "", remote.ErrCodeRange)
		return msg, code, gt.seq
	}
	list, err := s.cfg.Store.ListPending()
	if err != nil {
		s.logRate("pending", "не удалось прочитать «Ждут решения»: %v", err)
		return "", s.releaseAct(gt), gt.seq // до эффекта: ждущее выполнится при повторе
	}
	path := ""
	for _, p := range list {
		if remote.PendingKey(p.Path) == key {
			path = p.Path
			break
		}
	}
	msg, code := "", remote.ErrCodeNotFound
	if path != "" {
		s.real = s.cfg.RealNow()
		name, _, _, fail := s.decideProgram(path, cat, extraFromPhone, 0, s.real)
		switch {
		case fail == textNoProgram:
		case fail == textRetry: // служба останавливается до записи: ждущее выполнится при повторе
			return "", s.releaseAct(gt), gt.seq
		case fail != "":
			code = remote.ErrCodeStale
		default:
			msg, code = name+": "+categoryWord[cat], ""
		}
	}
	msg, code = s.endAct(gt, msg, code)
	return msg, code, gt.seq
}

// Pending — «Ждут решения» для отчёта телефону (протокол, раздел 6): по убыванию последней попытки,
// не больше remote.MaxPending строк, и сколько ждёт всего. Не прочиталось — пусто, строка в журнал.
func (h remoteHost) Pending() ([]remote.PendingReport, int) {
	s := h.s
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.cfg.Store.ListPending()
	if err != nil {
		s.logRate("pending", "не удалось прочитать «Ждут решения»: %v", err)
		return []remote.PendingReport{}, 0
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].LastAttemptAt > list[j].LastAttemptAt })
	out := make([]remote.PendingReport, 0, min(len(list), remote.MaxPending))
	for _, p := range list[:min(len(list), remote.MaxPending)] {
		kids := []remote.PendingKid{}
		for _, ch := range p.Children {
			kids = append(kids, remote.PendingKid{ID: ch.ChildID, Tries: ch.Attempts})
		}
		out = append(out, remote.PendingReport{
			ID: remote.PendingKey(p.Path), Name: remote.ItemName(programName(p.Name, p.Path)), Pub: p.Publisher,
			Path: remote.ClipPath(p.Path), Kids: kids, Tries: p.Attempts, LastMs: p.LastAttemptAt,
		})
	}
	return out, len(list)
}

// ApplyEndBreak — «Закончить перерыв» с телефона (протокол 5б, D-123) под одной s.mu: ворота
// (takeRemote) → ребёнок → та же функция, что экран перерыва (endBreak, источник «телефон») → итог
// по id. Перерыва нет — ok «Перерыва сейчас нет», журнал не пишется.
func (h remoteHost) ApplyEndBreak(gen int64, g remote.ActGate, childID int64) (string, string, int64) {
	s := h.s
	defer h.lockRemote()()
	gt := s.takeRemote(gen, g)
	if gt.stop {
		return gt.msg, gt.code, gt.seq
	}
	msg, code := s.applyEndBreak(childID)
	msg, code = s.endAct(gt, msg, code)
	return msg, code, gt.seq
}

func (s *Service) applyEndBreak(childID int64) (string, string) {
	cs := s.children[childID]
	if cs == nil {
		return "", remote.ErrCodeNoChild
	}
	s.real = s.cfg.RealNow()
	if msg := s.cancelBreak(cs); msg != "" {
		return msg, "" // идущий закончен или объявленный убран до начала (FB-55)
	}
	return textNoBreak, ""
}

// ApplyBreakSet — «Перерывы на отдых» с телефона (FB-55, протокол 5б): включить или выключить, остальные
// настройки вкладки «Отдых» не меняются. Выключение снимает и идущий перерыв (ядро, SetRules).
func (h remoteHost) ApplyBreakSet(gen int64, g remote.ActGate, childID int64, on bool) (string, string, int64) {
	s := h.s
	defer h.lockRemote()()
	gt := s.takeRemote(gen, g)
	if gt.stop {
		return gt.msg, gt.code, gt.seq
	}
	msg, code := s.applyBreakSet(childID, on)
	msg, code = s.endAct(gt, msg, code)
	return msg, code, gt.seq
}

func (s *Service) applyBreakSet(childID int64, on bool) (string, string) {
	cs := s.children[childID]
	if cs == nil {
		return "", remote.ErrCodeNoChild
	}
	s.real = s.cfg.RealNow()
	msg, word := textBreaksOff, "выключены"
	if on {
		msg, word = textBreaksOn, "включены"
	}
	// База, а не память: правило могли не прочитать (безопасный режим), писать поверх умолчания нельзя.
	b, err := s.cfg.Store.GetBreakRules(childID)
	if err != nil {
		s.logRate("break", "настройки отдыха не прочитаны: %v", err)
		return "", remote.ErrCodeStale
	}
	if b.Enabled == on {
		return msg, ""
	}
	b.Enabled = on
	if err := s.cfg.Store.SetBreakRules(childID, b); err != nil {
		s.logRate("break", "настройки отдыха не записаны: %v", err)
		return "", remote.ErrCodeStale
	}
	cs.rulesAt = s.real
	s.applyRules(cs, s.readRules(childID))
	s.saveDay(cs)
	s.journal.Write(childID, evSettingsChanged, map[string]any{"text": "перерывы на отдых " + word + " с телефона"})
	s.remoteChanged()
	return msg, ""
}
