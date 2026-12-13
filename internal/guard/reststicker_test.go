package guard

import (
	"testing"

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
