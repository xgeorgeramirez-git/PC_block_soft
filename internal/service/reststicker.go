package service

import (
	"strconv"
	"strings"

	"pcblock/internal/ipc"
)

// Стикер экрана перерыва (D-134, ТЗ 8.2.3 п.12, R-4 плана 0.8.8): каждый новый перерыв — следующий
// стикер набора ipc.RestStickers по кругу; перезапуск службы посреди перерыва стикер не меняет.
// Номер и конец перерыва, к которому он выбран, хранятся в настройке; страж только рисует.

// settingRestSticker — ключ настройки (+ id ребёнка); значение «<idx> <untilMs>»: номер в
// ipc.RestStickers и конец перерыва (UTC мс), для которого он выбран.
const settingRestSticker = "rest.sticker."

// restStickerState — кэш настройки у ребёнка. Под s.mu.
type restStickerState struct {
	loaded bool   // настройка прочитана из базы (или её там нет)
	stored string // последнее значение «<idx> <untilMs>»
}

// nextRestSticker — номер стикера перерыва с концом untilMs по сохранённому stored: тот же конец —
// тот же номер; другой конец — следующий по кругу; пусто или испорчено — с начала (0). value — новое
// значение настройки, changed — его надо сохранить.
func nextRestSticker(stored string, untilMs int64) (idx int, value string, changed bool) {
	prev, prevUntil, ok := parseRestSticker(stored)
	switch {
	case ok && prevUntil == untilMs:
		return prev, stored, false
	case ok:
		idx = (prev + 1) % len(ipc.RestStickers)
	}
	return idx, strconv.Itoa(idx) + " " + strconv.FormatInt(untilMs, 10), true
}

// parseRestSticker разбирает «<idx> <untilMs>»; номер вне набора — испорчено.
func parseRestSticker(v string) (idx int, untilMs int64, ok bool) {
	f := strings.Fields(v)
	if len(f) != 2 {
		return 0, 0, false
	}
	idx, err := strconv.Atoi(f[0])
	if err != nil || idx < 0 || idx >= len(ipc.RestStickers) {
		return 0, 0, false
	}
	untilMs, err = strconv.ParseInt(f[1], 10, 64)
	if err != nil {
		return 0, 0, false
	}
	return idx, untilMs, true
}

// restSticker — стикер перерыва ребёнка с концом untilMs. Настройка читается один раз за жизнь
// службы; база не ответила — номер по кэшу без записи (не прочитано — не «нет», PL-93) и чтение при
// следующем вызове. Запись — только при смене; сбой записи — журнал работы раз в час, номер всё равно
// отдаётся и держится кэшем до конца перерыва. Под s.mu.
func (s *Service) restSticker(cs *childState, untilMs int64) string {
	rs := &cs.restSticker
	key := settingRestSticker + strconv.FormatInt(cs.child.ID, 10)
	if !rs.loaded {
		v, _, err := s.cfg.Store.GetSetting(key)
		if err != nil {
			s.logRate("rest-sticker-load", "не удалось прочитать стикер перерыва у %s: %v", cs.child.Name, err)
			idx, _, _ := nextRestSticker(rs.stored, untilMs)
			return ipc.RestStickers[idx]
		}
		rs.loaded, rs.stored = true, v
	}
	idx, value, changed := nextRestSticker(rs.stored, untilMs)
	if changed {
		rs.stored = value
		if err := s.cfg.Store.SetSetting(key, value); err != nil {
			s.logRate("rest-sticker-save", "не удалось записать стикер перерыва у %s: %v", cs.child.Name, err)
		}
	}
	return ipc.RestStickers[idx]
}
