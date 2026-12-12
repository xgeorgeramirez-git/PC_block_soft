package service

import (
	"strconv"
	"testing"
	"time"
)

// «За компьютером с» — время первого входа за день (FB-48, D-125, R-7, П12).

// Ловит (FB-48): блокировка экрана и возврат ребёнка двигают «За компьютером с» на момент возврата
// (на карточке окна и на телефоне), хотя он сел за компьютер раньше.
func TestPresenceSinceIsFirstLogin(t *testing.T) {
	h, tok := remoteHarness(t)
	id := h.childID(childSID)
	h.childLogsIn()
	h.run(2, activeSample)
	first := h.clock.Now().Add(-time.Second).UnixMilli() // замер первой секунды на экране
	if rep := (remoteHost{h.svc}).Children(true)[0].Today; !rep.NowAt || rep.FirstMs != first || rep.SinceMs != first {
		t.Fatalf("сел: %+v, ждали с %d", rep, first)
	}
	h.svc.OnSession(SessionLock, childSession, h.real.Now())
	h.run(30, activeSample)
	if rep := (remoteHost{h.svc}).Children(true)[0].Today; rep.NowAt || rep.SinceMs == first {
		t.Fatalf("экран заблокирован: %+v, ждали «не за компьютером» с момента блокировки", rep)
	}
	h.svc.OnSession(SessionUnlock, childSession, h.real.Now())
	h.run(5, activeSample)
	rep := (remoteHost{h.svc}).Children(true)[0].Today
	if !rep.NowAt || rep.SinceMs != first || rep.FirstMs != first {
		t.Fatalf("вернулся: %+v, ждали «за компьютером» с %d (первый вход)", rep, first)
	}
	h.svc.mu.Lock()
	at, text := h.svc.presenceCard(h.svc.children[id])
	h.svc.mu.Unlock()
	want := "За компьютером с " + time.UnixMilli(first).In(tzMSK).Format("15:04")
	if !at || text != want {
		t.Fatalf("карточка: %v %q, ждали %q", at, text, want)
	}
	_ = tok
}

// Ловит (П12, PL-93): настройка первого входа не прочиталась — служба считает первым входом текущий
// момент и затирает им записанный утренний вход.
func TestPresenceFirstReadFailureKeepsFirst(t *testing.T) {
	h, _ := remoteHarness(t)
	id := h.childID(childSID)
	key := settingPresenceFirst + strconv.FormatInt(id, 10)
	morning := h.clock.Now().Add(-6 * time.Hour).UnixMilli() // сегодня 09:00
	h.store.SetSetting(key, strconv.FormatInt(morning, 10))
	h.svc.mu.Lock()
	h.svc.children[id].presence = presence{}
	h.svc.mu.Unlock()
	h.store.mu.Lock()
	h.store.failGetSetting = true
	h.store.mu.Unlock()
	h.childLogsIn()
	h.run(3, activeSample)
	h.store.mu.Lock()
	v := h.store.settings[key]
	h.store.mu.Unlock()
	if v != strconv.FormatInt(morning, 10) {
		t.Fatalf("первый вход затёрт при сбое чтения: %s, был %d", v, morning)
	}
	h.store.mu.Lock()
	h.store.failGetSetting = false
	h.store.mu.Unlock()
	h.run(2, activeSample)
	rep := (remoteHost{h.svc}).Children(true)[0].Today
	if rep.FirstMs != morning || rep.SinceMs != morning || !rep.NowAt {
		t.Fatalf("после починки: %+v, ждали первый вход %d", rep, morning)
	}
}
