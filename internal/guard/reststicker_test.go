package guard

import (
	"testing"
	"time"

	"pcblock/internal/ipc"
)

// Стикер экрана перерыва (D-134, R-4 плана 0.8.8): номер выбирает служба, страж берёт его из статуса;
// пустой (старая служба) или не из набора — 112.

// Ловит: модель теряет номер из статуса или подставляет чужой; пустой или незнакомый номер даёт
// пустой стикер вместо 112.
func TestRestStickerOfModel(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"", "112"},
		{"046", "046"},
		{"080", "080"},
		{"048", "112"}, // стикер экрана блокировки, не из набора перерыва
		{"abc", "112"},
	} {
		m := NewModel()
		m.SetRestSticker(tc.in)
		m.OnWarnings(t0, restDecision(899), false, nil)
		v := m.View(t0)
		if v.Rest == nil || v.Rest.Sticker != tc.want {
			t.Errorf("номер %q: вид перерыва %+v, want стикер %q", tc.in, v.Rest, tc.want)
		}
	}
}

// Ловит: контроллер не переносит RestSticker из ответа службы в модель.
func TestControllerCarriesRestSticker(t *testing.T) {
	r := newCtRig()
	st := ipc.ChildStatusFrom("Миша", restDecision(899))
	st.RestSticker = "046"
	r.svc.status = st
	if v := r.poll(); v.Rest == nil || v.Rest.Sticker != "046" {
		t.Fatalf("вид перерыва %+v, want стикер 046", v.Rest)
	}
	st.RestSticker = "078"
	r.svc.status = st
	if v := r.poll(); v.Rest == nil || v.Rest.Sticker != "078" {
		t.Fatalf("следующий ответ: %+v, want стикер 078", v.Rest)
	}
	st.RestSticker = ""
	r.svc.status = st
	if v := r.poll(); v.Rest == nil || v.Rest.Sticker != "112" {
		t.Fatalf("старая служба без номера: %+v, want 112", v.Rest)
	}
}

// Ловит (FB-53, R-3, П5, PL-89): стикер перерыва не движется (нет начала показа или числа кадров), начало
// показа сбрасывается каждым ответом службы (стикер дёргается к первому кадру раз в секунду), при
// выключенных анимациях Windows идёт; новый перерыв продолжает круг прошлого, а не начинает свой.
func TestRestStickerFrames(t *testing.T) {
	m := NewModel()
	m.SetRestSticker("041")
	m.OnWarnings(t0, restDecision(899), false, nil)
	v := m.View(at(time.Second))
	want := stickerFrames("041")
	if want < 2 || v.Rest == nil || !v.Rest.Started.Equal(t0) || v.Rest.Frames != want || v.Rest.Still {
		t.Fatalf("стикер перерыва: %+v, ждали начало %v и %d кадров", v.Rest, t0, want)
	}
	if !RestAnimating(v) {
		t.Fatal("стикер перерыва не движется")
	}
	if got := RestStickerFrame(v.Rest, at(time.Second)); got != StickerFPS%want {
		t.Fatalf("кадр через 1 с %d, ждали %d", got, StickerFPS%want)
	}
	m.OnWarnings(at(time.Second), restDecision(898), false, nil) // следующий ответ службы
	if v := m.View(at(2 * time.Second)); !v.Rest.Started.Equal(t0) {
		t.Fatalf("ответ службы сбросил начало показа: %v", v.Rest.Started)
	}
	m.SetAnimations(false)
	if v := m.View(at(2 * time.Second)); !v.Rest.Still || RestAnimating(v) || RestStickerFrame(v.Rest, at(3*time.Second)) != want-1 {
		t.Fatalf("анимации выключены, а стикер идёт: %+v", v.Rest)
	}
	m.SetAnimations(true)
	m.OnWarnings(at(3*time.Second), runningDecision(600), false, nil) // перерыв кончился
	m.OnWarnings(at(10*time.Second), restDecision(899), false, nil)   // следующий
	if v := m.View(at(11 * time.Second)); !v.Rest.Started.Equal(at(10 * time.Second)) {
		t.Fatalf("новый перерыв не начал свой круг: начало %v", v.Rest.Started)
	}
	if RestAnimating(locked(timeUpDecision()).View(t0)) || RestStickerFrame(nil, t0) != 0 {
		t.Fatal("у экрана «время вышло» стикер перерыва движется")
	}
}

// Ловит (П5): смена стикера перерыва (следующий по кругу) не перестраивает окно — на экране остаётся
// прошлый стикер; смена кадра или секунды таймера перестраивает.
func TestLayoutKeyRestSticker(t *testing.T) {
	m := NewModel()
	m.SetRestSticker("041")
	m.OnWarnings(t0, restDecision(899), false, nil)
	a := m.View(at(time.Second))
	b := m.View(at(1500 * time.Millisecond))
	if LayoutKey(a, "") != LayoutKey(b, "") {
		t.Fatal("кадр стикера перерыва перестраивает окно")
	}
	m.SetRestSticker("054")
	if c := m.View(at(time.Second)); LayoutKey(a, "") == LayoutKey(c, "") {
		t.Fatal("новый стикер перерыва не перестраивает окно")
	}
	m.SetAnimations(false)
	if d := m.View(at(time.Second)); LayoutKey(a, "") == LayoutKey(d, "") {
		t.Fatal("выключенные анимации не перестраивают стикер перерыва")
	}
}

// Ловит (П5, S79): GuardState не называет стикер, который экран блокировки или перерыва нарисовал
// (приёмка не отличит стикер набора от пустого места) или называет его после снятия экрана.
func TestPushStateCarriesLockSticker(t *testing.T) {
	r := newCtRig()
	r.svc.test = true
	r.svc.status = ctTimeUpStatus()
	r.ctl.PollOnce()
	r.ctl.SetLockSticker("048")
	r.ctl.PushState()
	if got := lastPushed(t, r).LockSticker; got != "048" {
		t.Fatalf("стикер экрана %q, ждали 048", got)
	}
	r.clk.Advance(time.Second)
	r.svc.status = ctRunningStatus(600)
	r.ctl.PollOnce()
	r.ctl.PushState()
	if got := lastPushed(t, r).LockSticker; got != "" {
		t.Fatalf("экран снят, а стикер %q", got)
	}
}
