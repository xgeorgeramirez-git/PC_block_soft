package service

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"reflect"
	"time"

	"pcblock/internal/core"
	"pcblock/internal/ipc"
	"pcblock/internal/remote"
)

// Лимиты и запретные часы: одна запись для окна родителя и телефона (FR-16, FR-17, FR-19, FR-48,
// протокол 5е, PL-83). Проверка, сравнение с текущим, запись и журнал по источнику — здесь;
// applyRules, remoteChanged и ответ — у вызывающего (П1-7): окно делает их один раз в конце вместе с
// режимом и отдыхом, телефон — сам один раз.

// saveWeekLimits — записать недельные лимиты (FR-16, FR-19): проверка weekFromLimits, сравнение с
// текущими правилами ребёнка, запись, журнал по источнику («изменены лимиты времени» у окна — при
// каждом сохранении, как раньше; «лимиты изменены с телефона» — только если изменились).
// changed=false — те же лимиты. field/text — ошибка у поля, fail — сбой записи (текст окна).
func (s *Service) saveWeekLimits(cs *childState, ls []ipc.WeekdayLimit, src extraSource, real time.Time) (changed bool, field, text, fail string) {
	week, field, text := weekFromLimits(ls)
	if field != "" {
		return false, field, text, ""
	}
	changed = cs.rules.Broken || !reflect.DeepEqual(limitsView(core.Rules{Week: week}), limitsView(cs.rules))
	if err := s.cfg.Store.SetDayLimits(cs.child.ID, week); err != nil {
		s.logRate("limits", "лимиты не записаны: %v", err)
		return false, "", "", textSaveFailed
	}
	cs.rulesAt = real
	switch {
	case src == extraFromPhone && changed:
		s.journal.Write(cs.child.ID, evSettingsChanged, map[string]any{"text": "лимиты изменены с телефона", "source": extraSourcePhone})
	case src != extraFromPhone:
		s.journal.Write(cs.child.ID, evSettingsChanged, map[string]any{"text": "изменены лимиты времени"})
	}
	return changed, "", "", ""
}

// saveForbid — записать запретные часы (FR-17, R7): проверки hSaveSchedule (checkIntervals),
// нормализация (объединение пересекающихся, до 6 на день), запись, журнал по источнику — как
// saveWeekLimits. norm — итог, который видит родитель.
func (s *Service) saveForbid(cs *childState, ivs []ipc.Interval, src extraSource, real time.Time) (norm []ipc.Interval, changed bool, field, text, fail string) {
	if _, field, text := checkIntervals(ivs); field != "" {
		return nil, false, field, text, ""
	}
	merged := core.NormalizeIntervals(fromIPCIntervals(ivs))
	norm = toIPCIntervals(merged)
	changed = cs.rules.Broken || !reflect.DeepEqual(norm, toIPCIntervals(core.NormalizeIntervals(cs.rules.Schedule)))
	if err := s.cfg.Store.SetSchedule(cs.child.ID, merged); err != nil {
		s.logRate(fmt.Sprint("savesched", cs.child.ID), "расписание не записано: %v", err)
		return nil, false, "", "", textSaveFailed
	}
	cs.rulesAt = real
	switch {
	case src == extraFromPhone && changed:
		s.journal.Write(cs.child.ID, evSettingsChanged, map[string]any{"text": "запретные часы изменены с телефона", "source": extraSourcePhone})
	case src != extraFromPhone:
		s.journal.Write(cs.child.ID, evSettingsChanged, map[string]any{"text": "изменены запретные часы"})
	}
	return norm, changed, "", "", ""
}

// checkIntervals — проверка промежутков запретных часов окна (ТЗ 8.3.3): конец равен началу —
// пустой промежуток (поле end), минуты вне 0…1439 (поле start). idx — номер неверного (с 0).
func checkIntervals(ivs []ipc.Interval) (idx int, field, text string) {
	for i, iv := range ivs {
		if iv.StartMin == iv.EndMin {
			return i, ipc.FieldEnd, textIntervalSame
		}
		if iv.StartMin < 0 || iv.StartMin > 1439 || iv.EndMin < 0 || iv.EndMin > 1439 {
			return i, ipc.FieldStart, textIntervalRange
		}
	}
	return -1, "", ""
}

// rulesVersions — отпечатки правил для телефона (R-9, протокол 5е): первые 16 байт SHA-256 JSON семи
// дней лимитов (limitsView) и нормализованных запретных часов, base64url. Источник — правила из базы.
func rulesVersions(r core.Rules) (limitsVer, forbidVer string) {
	return versionOf(limitsView(r)), versionOf(toIPCIntervals(core.NormalizeIntervals(r.Schedule)))
}

func versionOf(v any) string {
	raw, _ := json.Marshal(v)
	sum := sha256.Sum256(raw)
	return base64.RawURLEncoding.EncodeToString(sum[:16])
}

// phoneRules — правила ребёнка для ответа телефону (5е): 7 дней и нормализованные промежутки, пустые
// списки — [] (не null).
func phoneRules(childID int64, r core.Rules) *remote.Rules {
	lv, fv := rulesVersions(r)
	out := &remote.Rules{Child: childID, LimitsVer: lv, ForbidVer: fv, Limits: []remote.RuleLimit{}, Forbid: []remote.RuleInterval{}}
	for _, l := range limitsView(r) {
		out.Limits = append(out.Limits, remote.RuleLimit(l))
	}
	for _, iv := range toIPCIntervals(core.NormalizeIntervals(r.Schedule)) {
		out.Forbid = append(out.Forbid, remote.RuleInterval(iv))
	}
	return out
}

func ipcLimits(ls []remote.RuleLimit) []ipc.WeekdayLimit {
	out := make([]ipc.WeekdayLimit, 0, len(ls))
	for _, l := range ls {
		out = append(out, ipc.WeekdayLimit(l))
	}
	return out
}

func ipcIntervals(ivs []remote.RuleInterval) []ipc.Interval {
	out := make([]ipc.Interval, 0, len(ivs))
	for _, iv := range ivs {
		out = append(out, ipc.Interval(iv))
	}
	return out
}

// ApplyRules — лимиты и запретные часы с телефона (FR-48, протокол 5е) под одной s.mu. rulesSet без
// exp: проверка правил окна до номера (invalid с полем и текстом окна, seq не тратится) → ворота
// (takeRemote); ждущий (с exp) — ворота до проверки правил (отказ invalid тоже записан по id, П3а).
// Дальше: ребёнок (no_child) → правила из базы (не прочитались — stale, PL-93; у ждущего запись
// снята, повтор выполнит) → сверка версий (changed со свежими правилами) → запись общими функциями
// окна (saveWeekLimits, saveForbid) с источником «телефон» → applyRules и remoteChanged один раз →
// итог по id (endAct). rulesGet: ворота → ребёнок → правила. Повтор ждущего — прежний итог со
// свежими правилами.
func (h remoteHost) ApplyRules(gen int64, g remote.ActGate, c remote.Command) remote.RulesOutcome {
	s := h.s
	defer h.lockRemote()()
	if !g.Held() {
		if out, bad := checkPhoneRules(c); bad {
			out.LastSeq = s.rem.st.LastSeq
			return out
		}
	}
	gt := s.takeRemote(gen, g)
	if gt.stop {
		out := remote.RulesOutcome{Msg: gt.msg, Code: gt.code, LastSeq: gt.seq}
		if p := gt.prior; p != nil {
			out.Field, out.ForbidIdx, out.WithReport = p.Field, p.ForbidIdx, p.State == remote.ActDone
			if out.Code == "" || out.Code == remote.ErrCodeChanged {
				if cs := s.children[c.Child]; cs != nil {
					if cur := s.readRules(cs.child.ID); !cur.Broken {
						out.Rules = phoneRules(cs.child.ID, cur)
					}
				}
			}
		}
		return out
	}
	out, release := s.applyPhoneRules(gt, c)
	if release {
		out.Code = s.releaseAct(gt)
	} else {
		if gt.rec != nil {
			gt.rec.Field, gt.rec.ForbidIdx = out.Field, out.ForbidIdx
		}
		out.Msg, out.Code = s.endAct(gt, out.Msg, out.Code)
		if out.Code == remote.ErrCodeUnknown {
			out.Rules, out.WithReport = nil, false
		}
	}
	out.LastSeq = gt.seq
	return out
}

// checkPhoneRules — проверка rulesSet правилами окна: неверное — invalid с полем и текстом окна.
func checkPhoneRules(c remote.Command) (remote.RulesOutcome, bool) {
	if c.Op != remote.OpRulesSet {
		return remote.RulesOutcome{}, false
	}
	if c.HasLimits {
		if _, field, text := weekFromLimits(ipcLimits(c.Limits)); field != "" {
			return remote.RulesOutcome{Code: remote.ErrCodeInvalid, Msg: text, Field: field}, true
		}
	}
	if c.HasForbid {
		if idx, field, text := checkIntervals(ipcIntervals(c.Forbid)); field != "" {
			return remote.RulesOutcome{Code: remote.ErrCodeInvalid, Msg: text, Field: field, ForbidIdx: &idx}, true
		}
	}
	return remote.RulesOutcome{}, false
}

// applyPhoneRules — rulesGet и rulesSet после ворот (под s.mu). release — сбой чтения до эффекта
// (ничего не записано).
func (s *Service) applyPhoneRules(gt *remoteGate, c remote.Command) (out remote.RulesOutcome, release bool) {
	if gt.held() {
		if out, bad := checkPhoneRules(c); bad {
			return out, false
		}
	}
	cs := s.children[c.Child]
	if cs == nil {
		return remote.RulesOutcome{Code: remote.ErrCodeNoChild}, false
	}
	real := s.cfg.RealNow()
	s.real = real
	cur := s.readRules(cs.child.ID)
	if cur.Broken {
		return remote.RulesOutcome{Code: remote.ErrCodeStale}, true
	}
	if c.Op != remote.OpRulesSet {
		return remote.RulesOutcome{Rules: phoneRules(cs.child.ID, cur)}, false
	}
	lv, fv := rulesVersions(cur)
	if (c.HasLimits && c.LimitsVer != lv) || (c.HasForbid && c.ForbidVer != fv) {
		return remote.RulesOutcome{Code: remote.ErrCodeChanged, Rules: phoneRules(cs.child.ID, cur)}, false
	}
	applied, fail := false, ""
	if c.HasLimits {
		var changed bool
		changed, _, _, fail = s.saveWeekLimits(cs, ipcLimits(c.Limits), extraFromPhone, real)
		applied = applied || changed
	}
	if c.HasForbid && fail == "" {
		var changed bool
		_, changed, _, _, fail = s.saveForbid(cs, ipcIntervals(c.Forbid), extraFromPhone, real)
		applied = applied || changed
	}
	if applied {
		// FR-19: правила действуют сразу; из базы целиком (RM3-9), как у окна.
		s.applyRules(cs, s.readRules(cs.child.ID))
		s.remoteChanged()
	}
	if fail != "" {
		return remote.RulesOutcome{Code: remote.ErrCodeStale}, false // R-6: номер потрачен
	}
	fresh := s.readRules(cs.child.ID)
	if fresh.Broken {
		return remote.RulesOutcome{Code: remote.ErrCodeStale}, false // записано, но не прочиталось (PL-93)
	}
	return remote.RulesOutcome{Msg: textSaved, Rules: phoneRules(cs.child.ID, fresh), WithReport: true}, false
}
