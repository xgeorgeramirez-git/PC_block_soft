package service

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"pcblock/internal/ipc"
)

// Очередь стикеров перерыва (D-134, R-4 плана 0.8.8): служба выбирает номер по кругу и хранит его в
// настройке rest.sticker.<id> = «<idx> <untilMs>», чтобы перезапуск посреди перерыва не менял стикер.

// Ловит: тот же конец перерыва даёт следующий стикер (перезапуск сдвигает очередь); новый конец не
// сдвигает; круг не замыкается на 0; испорченное значение ломает выбор или не перезаписывается.
func TestNextRestSticker(t *testing.T) {
	for _, tc := range []struct {
		name, stored string
		until        int64
		idx          int
		value        string
		changed      bool
	}{
		{"пусто", "", 1000, 0, "0 1000", true},
		{"тот же конец", "3 1000", 1000, 3, "3 1000", false},
		{"другой конец", "3 1000", 2000, 4, "4 2000", true},
		{"последний по кругу", "6 1000", 2000, 0, "0 2000", true},
		{"мусор", "abc", 1000, 0, "0 1000", true},
		{"номер вне набора", "9 1000", 1000, 0, "0 1000", true},
		{"отрицательный номер", "-1 1000", 2000, 0, "0 2000", true},
		{"нет конца", "2", 1000, 0, "0 1000", true},
		{"лишнее поле", "2 1000 5", 1000, 0, "0 1000", true},
	} {
		idx, value, changed := nextRestSticker(tc.stored, tc.until)
		if idx != tc.idx || value != tc.value || changed != tc.changed {
			t.Errorf("%s: (%d, %q, %v), want (%d, %q, %v)", tc.name, idx, value, changed, tc.idx, tc.value, tc.changed)
		}
	}
}

// restUntil — конец n-го перерыва (n от 1): разные концы, как у настоящих перерывов дня.
func restUntil(n int) int64 {
	return time.Date(2026, 10, 19, 15, 6, 2, 0, tzMSK).Add(time.Duration(n) * time.Hour).UnixMilli()
}

// Ловит: очередь не по кругу; перезапуск службы посреди перерыва сдвигает стикер (номер не читается
// из настроек) или начинает очередь заново; у второго ребёнка общая очередь с первым; повтор того же
// перерыва пишет настройку снова.
func TestRestStickerQueueSurvivesRestart(t *testing.T) {
	h := newHarness(t, withChild(childSID, "Миша", 180), withChild(child2SID, "Коля", 60), configured())
	h.start()
	id, id2 := h.childID(childSID), h.childID(child2SID)
	key := settingRestSticker + strconv.FormatInt(id, 10)

	if got := h.svc.restSticker(h.svc.children[id], restUntil(1)); got != "112" {
		t.Fatalf("первый перерыв: %q, want 112", got)
	}
	if got := h.svc.restSticker(h.svc.children[id], restUntil(1)); got != "112" {
		t.Fatalf("тот же перерыв: %q, want 112", got)
	}
	if got := h.svc.restSticker(h.svc.children[id], restUntil(2)); got != "041" {
		t.Fatalf("второй перерыв: %q, want 041", got)
	}
	if v, _, _ := h.store.GetSetting(key); v != "1 "+strconv.FormatInt(restUntil(2), 10) {
		t.Fatalf("в настройке %q", v)
	}
	if got := h.svc.restSticker(h.svc.children[id2], restUntil(1)); got != "112" {
		t.Fatalf("второй ребёнок, первый перерыв: %q, want 112 (своя очередь)", got)
	}

	// Перезапуск посреди второго перерыва: новая служба на том же хранилище.
	h2 := newHarness(t, withStore(h.store))
	h2.start()
	writes := 0
	h2.store.setSettingErr = func(k string) error {
		if k == key {
			writes++
		}
		return nil
	}
	if got := h2.svc.restSticker(h2.svc.children[id], restUntil(2)); got != "041" {
		t.Fatalf("после перезапуска посреди второго перерыва: %q, want 041", got)
	}
	if writes != 0 {
		t.Fatalf("тот же перерыв записан снова (%d раз)", writes)
	}
	want := []string{"054", "046", "078", "019", "080", "112"} // третий … восьмой
	for i, w := range want {
		if got := h2.svc.restSticker(h2.svc.children[id], restUntil(3+i)); got != w {
			t.Fatalf("перерыв %d: %q, want %q", 3+i, got, w)
		}
	}
	if got := h2.svc.restSticker(h2.svc.children[id2], restUntil(2)); got != "041" {
		t.Fatalf("второй ребёнок, второй перерыв: %q, want 041", got)
	}
}

// Ловит: сбой записи настройки оставляет экран без стикера или молчит в журнале; в пределах жизни
// службы номер перерыва всё равно держится (кэш), сбой пишется не чаще раза в час.
func TestRestStickerSaveFails(t *testing.T) {
	h := newHarness(t, withChild(childSID, "Миша", 180), configured())
	h.start()
	id := h.childID(childSID)
	h.store.setSettingErr = func(string) error { return errors.New("диск недоступен") }
	cs := h.svc.children[id]
	if got := h.svc.restSticker(cs, restUntil(1)); got != "112" {
		t.Fatalf("первый перерыв при сбое записи: %q, want 112", got)
	}
	if got := h.svc.restSticker(cs, restUntil(1)); got != "112" {
		t.Fatalf("тот же перерыв: %q, want 112", got)
	}
	if got := h.svc.restSticker(cs, restUntil(2)); got != "041" {
		t.Fatalf("второй перерыв при сбое записи: %q, want 041", got)
	}
	if n := strings.Count(h.logText(), "стикер перерыва"); n != 1 {
		t.Fatalf("строк о сбое в журнале работы: %d, want 1 (раз в час)\n%s", n, h.logText())
	}
}

// Ловит: сбой чтения настройки начинает очередь заново и затирает сохранённое (не прочитано — не
// «нет», PL-93).
func TestRestStickerLoadFails(t *testing.T) {
	h := newHarness(t, withChild(childSID, "Миша", 180), configured())
	h.start()
	id := h.childID(childSID)
	key := settingRestSticker + strconv.FormatInt(id, 10)
	h.store.SetSetting(key, "4 "+strconv.FormatInt(restUntil(5), 10))
	h.store.failGetSetting = true
	cs := h.svc.children[id]
	if got := h.svc.restSticker(cs, restUntil(6)); got == "" {
		t.Fatal("при сбое чтения стикера нет")
	}
	h.store.failGetSetting = false
	if v, _, _ := h.store.GetSetting(key); v != "4 "+strconv.FormatInt(restUntil(5), 10) {
		t.Fatalf("сохранённое затёрто при сбое чтения: %q", v)
	}
	if got := h.svc.restSticker(cs, restUntil(6)); got != "019" {
		t.Fatalf("после возврата базы: %q, want 019 (после 078)", got)
	}
}

// Ловит: статус перерыва без стикера (statusOf не зовёт restSticker) или стикер у статуса без
// перерыва.
func TestRestStickerInStatus(t *testing.T) {
	h, id := restHarness(t)
	if st := h.status(); st.Lock == ipc.LockRest || st.RestSticker != "" {
		t.Fatalf("до перерыва: %+v", st)
	}
	reps := h.run(63, activeSample) // как TestRestPlateScreenAndSave: тик 15:01:02 начинает перерыв
	st := reps[len(reps)-1].Status
	if st.Lock != ipc.LockRest || st.RestSticker != "112" {
		t.Fatalf("экран перерыва: lock %q, стикер %q, want rest, 112", st.Lock, st.RestSticker)
	}
	key := settingRestSticker + strconv.FormatInt(id, 10)
	if v, _, _ := h.store.GetSetting(key); v != "0 "+strconv.FormatInt(st.RestUntilMs, 10) {
		t.Fatalf("в настройке %q", v)
	}
}
